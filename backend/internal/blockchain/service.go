// Package blockchain contains the backend relayer that submits redeemVoucher
// transactions to the VoucherRedeemer contract on Polygon Amoy.
//
// Architecture:
//   After the backend credits a receiver's pending balance (DB), it asynchronously
//   calls RedeemVoucher here. This submits the on-chain tx, which fires the
//   VoucherRedeemed event. The event listener (internal/listener) picks it up and
//   moves the DB balance from pending → main. Users only ever see LCU — the
//   blockchain is completely invisible infrastructure.
package blockchain

import (
	"context"
	"crypto/ecdsa"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/rs/zerolog/log"

	"github.com/paylix/backend/internal/voucher"
)

// ErrAlreadyRegistered is returned by RegisterUser when the on-chain vault
// already has the user — used by callers to log skip vs failure correctly.
var ErrAlreadyRegistered = errors.New("blockchain: user already registered on-chain")

// redeemerABIJSON covers the VoucherRedeemer methods we call: redeemVoucher (write)
// + isRedeemed (view, used by the retry worker to skip already-settled vouchers).
const redeemerABIJSON = `[
	{
		"inputs": [{
			"components": [
				{"name":"id",        "type":"bytes32"},
				{"name":"sender",    "type":"address"},
				{"name":"receiver",  "type":"address"},
				{"name":"amount",    "type":"uint256"},
				{"name":"nonce",     "type":"uint256"},
				{"name":"expiry",    "type":"uint256"},
				{"name":"signature", "type":"bytes"}
			],
			"name":"v",
			"type":"tuple"
		}],
		"name":"redeemVoucher",
		"outputs":[],
		"stateMutability":"nonpayable",
		"type":"function"
	},
	{
		"inputs": [{"name":"voucherId", "type":"bytes32"}],
		"name":"isRedeemed",
		"outputs":[{"name":"","type":"bool"}],
		"stateMutability":"view",
		"type":"function"
	}
]`

// vaultABIJSON covers the PaymentVault methods we call: register (write) +
// isRegistered (view, used by RegisterUser to skip duplicates).
const vaultABIJSON = `[
	{
		"inputs":[{"name":"user","type":"address"}],
		"name":"register",
		"outputs":[],
		"stateMutability":"nonpayable",
		"type":"function"
	},
	{
		"inputs":[{"name":"user","type":"address"}],
		"name":"isRegistered",
		"outputs":[{"name":"","type":"bool"}],
		"stateMutability":"view",
		"type":"function"
	}
]`

// voucherArg mirrors the Solidity Voucher struct for ABI encoding.
// Field names use go-ethereum's ToCamelCase convention (abi name → Title-cased).
type voucherArg struct {
	Id        [32]byte
	Sender    common.Address
	Receiver  common.Address
	Amount    *big.Int
	Nonce     *big.Int
	Expiry    *big.Int
	Signature []byte
}

// minGasPrice is the Polygon Amoy minimum (30 gwei with headroom).
var minGasPrice = new(big.Int).SetUint64(30_000_000_000)

// Service submits redeemVoucher transactions to the VoucherRedeemer contract
// and register transactions to the PaymentVault contract.
type Service struct {
	rpcURL       string
	contractAddr common.Address
	vaultAddr    common.Address
	relayerKey   *ecdsa.PrivateKey
	relayerAddr  common.Address
	chainID      *big.Int
	redeemerABI  abi.ABI
	vaultABI     abi.ABI

	// txMu serializes nonce fetch + broadcast so concurrent callers
	// (register, redeem) don't collide on the same pending nonce.
	txMu sync.Mutex
}

// New creates a blockchain Service.
//   - rpcURL        — Polygon Amoy HTTP(S) RPC endpoint
//   - contractAddr  — VoucherRedeemer contract address
//   - vaultAddr     — PaymentVault contract address (for user registration)
//   - relayerKeyHex — hex-encoded ECDSA private key that pays gas (the deployer key)
//   - chainID       — 80002 for Polygon Amoy, 137 for Polygon Mainnet
func New(rpcURL, contractAddr, vaultAddr, relayerKeyHex string, chainID int64) (*Service, error) {
	keyHex := strings.TrimPrefix(relayerKeyHex, "0x")
	keyBytes, err := hex.DecodeString(keyHex)
	if err != nil {
		return nil, fmt.Errorf("blockchain: invalid relayer key hex: %w", err)
	}
	key, err := crypto.ToECDSA(keyBytes)
	if err != nil {
		return nil, fmt.Errorf("blockchain: invalid relayer key: %w", err)
	}

	redeemerABI, err := abi.JSON(strings.NewReader(redeemerABIJSON))
	if err != nil {
		return nil, fmt.Errorf("blockchain: failed to parse redeemer ABI: %w", err)
	}

	vaultABI, err := abi.JSON(strings.NewReader(vaultABIJSON))
	if err != nil {
		return nil, fmt.Errorf("blockchain: failed to parse vault ABI: %w", err)
	}

	addr := crypto.PubkeyToAddress(key.PublicKey)
	log.Info().
		Str("relayer", addr.Hex()).
		Str("contract", contractAddr).
		Str("vault", vaultAddr).
		Int64("chain_id", chainID).
		Msg("blockchain relayer initialised")

	return &Service{
		rpcURL:       rpcURL,
		contractAddr: common.HexToAddress(contractAddr),
		vaultAddr:    common.HexToAddress(vaultAddr),
		relayerKey:   key,
		relayerAddr:  addr,
		chainID:      big.NewInt(chainID),
		redeemerABI:  redeemerABI,
		vaultABI:     vaultABI,
	}, nil
}

// RedeemVoucher builds, signs and broadcasts the redeemVoucher transaction.
// It returns the transaction hash on success. The caller should run this in a
// goroutine — the HTTP handler does not wait for on-chain confirmation.
func (s *Service) RedeemVoucher(ctx context.Context, qr *voucher.QRVoucher) (string, error) {
	data, err := s.buildCallData(qr)
	if err != nil {
		return "", fmt.Errorf("blockchain: build calldata: %w", err)
	}

	txHash, err := s.sendTx(ctx, s.contractAddr, data)
	if err != nil {
		return "", err
	}

	log.Info().
		Str("tx", txHash).
		Str("voucher_id", qr.ID).
		Str("sender", qr.Sender).
		Uint64("nonce", qr.Nonce).
		Msg("blockchain: redeemVoucher tx submitted")

	return txHash, nil
}

// RegisterUser submits a PaymentVault.register(user) transaction so the new
// user gets their on-chain INITIAL_GRANT. Returns ErrAlreadyRegistered if the
// vault already has the user — callers should treat that as a benign skip.
func (s *Service) RegisterUser(ctx context.Context, userWallet string) (string, error) {
	if ok, err := s.IsRegistered(ctx, userWallet); err == nil && ok {
		return "", ErrAlreadyRegistered
	}

	data, err := s.vaultABI.Pack("register", common.HexToAddress(userWallet))
	if err != nil {
		return "", fmt.Errorf("blockchain: pack register: %w", err)
	}

	txHash, err := s.sendTx(ctx, s.vaultAddr, data)
	if err != nil {
		return "", err
	}

	log.Info().
		Str("tx", txHash).
		Str("user_wallet", userWallet).
		Msg("blockchain: vault.register tx submitted")

	return txHash, nil
}

// IsRegistered reads PaymentVault.isRegistered(user). Used by RegisterUser to
// short-circuit and by other callers to verify state without burning gas.
func (s *Service) IsRegistered(ctx context.Context, userWallet string) (bool, error) {
	data, err := s.vaultABI.Pack("isRegistered", common.HexToAddress(userWallet))
	if err != nil {
		return false, fmt.Errorf("blockchain: pack isRegistered: %w", err)
	}
	out, err := s.callView(ctx, s.vaultAddr, data)
	if err != nil {
		return false, err
	}
	res, err := s.vaultABI.Unpack("isRegistered", out)
	if err != nil || len(res) == 0 {
		return false, fmt.Errorf("blockchain: unpack isRegistered: %w", err)
	}
	b, _ := res[0].(bool)
	return b, nil
}

// IsRedeemed reads VoucherRedeemer.isRedeemed(voucherId). voucherID is the
// 36-char UUID string; only the first 32 bytes are used on-chain.
func (s *Service) IsRedeemed(ctx context.Context, voucherID string) (bool, error) {
	var id [32]byte
	copy(id[:], []byte(voucherID))
	data, err := s.redeemerABI.Pack("isRedeemed", id)
	if err != nil {
		return false, fmt.Errorf("blockchain: pack isRedeemed: %w", err)
	}
	out, err := s.callView(ctx, s.contractAddr, data)
	if err != nil {
		return false, err
	}
	res, err := s.redeemerABI.Unpack("isRedeemed", out)
	if err != nil || len(res) == 0 {
		return false, fmt.Errorf("blockchain: unpack isRedeemed: %w", err)
	}
	b, _ := res[0].(bool)
	return b, nil
}

// callView runs a read-only eth_call against `to` with `data`.
func (s *Service) callView(ctx context.Context, to common.Address, data []byte) ([]byte, error) {
	client, err := ethclient.DialContext(ctx, s.rpcURL)
	if err != nil {
		return nil, fmt.Errorf("blockchain: dial rpc: %w", err)
	}
	defer client.Close()

	return client.CallContract(ctx, ethereum.CallMsg{To: &to, Data: data}, nil)
}

// sendTx is the shared dial → nonce → gas → sign → broadcast pipeline used by
// both RedeemVoucher and RegisterUser. Serialized via txMu so concurrent
// callers can't collide on the same pending nonce.
func (s *Service) sendTx(ctx context.Context, to common.Address, data []byte) (string, error) {
	s.txMu.Lock()
	defer s.txMu.Unlock()

	client, err := ethclient.DialContext(ctx, s.rpcURL)
	if err != nil {
		return "", fmt.Errorf("blockchain: dial rpc: %w", err)
	}
	defer client.Close()

	nonce, err := client.PendingNonceAt(ctx, s.relayerAddr)
	if err != nil {
		return "", fmt.Errorf("blockchain: get nonce: %w", err)
	}

	gasPrice, err := client.SuggestGasPrice(ctx)
	if err != nil {
		gasPrice = new(big.Int).Set(minGasPrice)
	} else {
		gasPrice.Mul(gasPrice, big.NewInt(12))
		gasPrice.Div(gasPrice, big.NewInt(10))
		if gasPrice.Cmp(minGasPrice) < 0 {
			gasPrice.Set(minGasPrice)
		}
	}

	gasLimit := uint64(300_000)
	if est, err := client.EstimateGas(ctx, ethereum.CallMsg{
		From: s.relayerAddr,
		To:   &to,
		Data: data,
	}); err == nil {
		gasLimit = est + 50_000
	}

	tx := types.NewTransaction(nonce, to, big.NewInt(0), gasLimit, gasPrice, data)
	signer := types.NewEIP155Signer(s.chainID)
	signedTx, err := types.SignTx(tx, signer, s.relayerKey)
	if err != nil {
		return "", fmt.Errorf("blockchain: sign tx: %w", err)
	}

	if err := client.SendTransaction(ctx, signedTx); err != nil {
		return "", fmt.Errorf("blockchain: send tx: %w", err)
	}

	return signedTx.Hash().Hex(), nil
}

// buildCallData ABI-encodes the redeemVoucher(Voucher) call.
func (s *Service) buildCallData(qr *voucher.QRVoucher) ([]byte, error) {
	// bytes32 id = first 32 bytes of the UUID string (mirrors voucherDigest in Go)
	var id [32]byte
	copy(id[:], []byte(qr.ID))

	// Decode hex signature
	sigHex := strings.TrimPrefix(qr.Signature, "0x")
	sig, err := hex.DecodeString(sigHex)
	if err != nil {
		return nil, fmt.Errorf("decode signature: %w", err)
	}

	arg := voucherArg{
		Id:        id,
		Sender:    common.HexToAddress(qr.Sender),
		Receiver:  common.HexToAddress(qr.Receiver),
		Amount:    new(big.Int).SetUint64(qr.Amount),
		Nonce:     new(big.Int).SetUint64(qr.Nonce),
		Expiry:    big.NewInt(qr.Expiry),
		Signature: sig,
	}

	return s.redeemerABI.Pack("redeemVoucher", arg)
}

// WaitMined waits for a transaction to be included in a block (optional helper,
// used when you need confirmation before proceeding).
func (s *Service) WaitMined(ctx context.Context, txHash string) error {
	client, err := ethclient.DialContext(ctx, s.rpcURL)
	if err != nil {
		return err
	}
	defer client.Close()

	hash := common.HexToHash(txHash)
	for {
		receipt, err := client.TransactionReceipt(ctx, hash)
		if err == nil {
			if receipt.Status == types.ReceiptStatusFailed {
				return fmt.Errorf("tx %s reverted on-chain", txHash)
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}
