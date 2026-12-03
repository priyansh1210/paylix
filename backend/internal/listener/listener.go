package listener

import (
	"context"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"

	"github.com/paylix/backend/internal/voucher"
)

const (
	pollInterval   = 5 * time.Second
	maxBlockRange  = uint64(100) // public Amoy RPC caps eth_getLogs at ~100 blocks per call
	redisLastBlock = "listener:last_block"
)

// ABI for the single event we care about.
const voucherRedeemedABI = `[{
	"anonymous": false,
	"inputs": [
		{"indexed": true,  "name": "voucherId", "type": "bytes32"},
		{"indexed": true,  "name": "sender",    "type": "address"},
		{"indexed": true,  "name": "receiver",  "type": "address"},
		{"indexed": false, "name": "amount",    "type": "uint256"},
		{"indexed": false, "name": "nonce",     "type": "uint256"}
	],
	"name": "VoucherRedeemed",
	"type": "event"
}]`

// Listener polls Polygon Amoy for VoucherRedeemed events and auto-settles them.
type Listener struct {
	rpcURL       string
	contractAddr common.Address
	startBlock   uint64 // used only when Redis has no saved position
	voucherSvc   *voucher.Service
	db           *pgxpool.Pool
	rdb          *redis.Client
}

// New creates a Listener.
//   - rpcURL        — HTTP(S) or WS(S) Polygon Amoy endpoint
//   - contractAddr  — VoucherRedeemer contract address (hex)
//   - startBlock    — block to start from on first run (0 = use latest)
func New(
	rpcURL, contractAddr string,
	startBlock uint64,
	voucherSvc *voucher.Service,
	db *pgxpool.Pool,
	rdb *redis.Client,
) *Listener {
	return &Listener{
		rpcURL:       rpcURL,
		contractAddr: common.HexToAddress(contractAddr),
		startBlock:   startBlock,
		voucherSvc:   voucherSvc,
		db:           db,
		rdb:          rdb,
	}
}

// Start runs the polling loop until ctx is cancelled.
func (l *Listener) Start(ctx context.Context) {
	log.Info().
		Str("contract", l.contractAddr.Hex()).
		Str("rpc", l.rpcURL).
		Msg("blockchain listener starting")

	parsedABI, err := abi.JSON(strings.NewReader(voucherRedeemedABI))
	if err != nil {
		log.Fatal().Err(err).Msg("listener: failed to parse event ABI")
	}

	fromBlock := l.resolveStartBlock(ctx)

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Info().Msg("blockchain listener stopped")
			return
		case <-ticker.C:
			fromBlock = l.poll(ctx, parsedABI, fromBlock)
		}
	}
}

// poll fetches logs from [fromBlock, latest] (capped to maxBlockRange) and
// processes each VoucherRedeemed event. Returns the next fromBlock.
func (l *Listener) poll(ctx context.Context, parsedABI abi.ABI, fromBlock uint64) uint64 {
	client, err := ethclient.DialContext(ctx, l.rpcURL)
	if err != nil {
		log.Error().Err(err).Msg("listener: dial failed — will retry")
		return fromBlock
	}
	defer client.Close()

	latest, err := client.BlockNumber(ctx)
	if err != nil {
		log.Error().Err(err).Msg("listener: get latest block failed — will retry")
		return fromBlock
	}

	if latest < fromBlock {
		return fromBlock // nothing new yet
	}

	toBlock := latest
	if toBlock-fromBlock > maxBlockRange {
		toBlock = fromBlock + maxBlockRange
	}

	eventID := parsedABI.Events["VoucherRedeemed"].ID
	query := ethereum.FilterQuery{
		FromBlock: new(big.Int).SetUint64(fromBlock),
		ToBlock:   new(big.Int).SetUint64(toBlock),
		Addresses: []common.Address{l.contractAddr},
		Topics:    [][]common.Hash{{eventID}},
	}

	logs, err := client.FilterLogs(ctx, query)
	if err != nil {
		log.Error().Err(err).
			Uint64("from", fromBlock).
			Uint64("to", toBlock).
			Msg("listener: filter logs failed — will retry")
		return fromBlock
	}

	if len(logs) > 0 {
		log.Info().
			Int("count", len(logs)).
			Uint64("from", fromBlock).
			Uint64("to", toBlock).
			Msg("listener: processing VoucherRedeemed events")
	}

	for _, vLog := range logs {
		l.handleLog(ctx, parsedABI, vLog)
	}

	// Advance even if no events — we've confirmed these blocks are clean.
	next := toBlock + 1
	l.saveLastBlock(ctx, next)
	return next
}

// handleLog decodes one VoucherRedeemed log and settles the corresponding voucher.
func (l *Listener) handleLog(ctx context.Context, parsedABI abi.ABI, vLog types.Log) {
	if len(vLog.Topics) < 4 {
		log.Warn().Str("tx", vLog.TxHash.Hex()).Msg("listener: log has fewer than 4 topics — skipping")
		return
	}

	// Indexed topics:
	//   [0] event signature
	//   [1] voucherId (bytes32)
	//   [2] sender    (address, left-padded to 32 bytes)
	//   [3] receiver  (address, left-padded to 32 bytes)
	senderAddr := common.HexToAddress(vLog.Topics[2].Hex()).Hex()
	txHash := vLog.TxHash.Hex()

	// Decode non-indexed data: amount (uint256), nonce (uint256)
	event := parsedABI.Events["VoucherRedeemed"]
	dataMap := make(map[string]interface{})
	if err := event.Inputs.NonIndexed().UnpackIntoMap(dataMap, vLog.Data); err != nil {
		log.Error().Err(err).Str("tx", txHash).Msg("listener: failed to decode log data")
		return
	}

	amount := dataMap["amount"].(*big.Int)
	nonce := dataMap["nonce"].(*big.Int).Uint64()

	log.Info().
		Str("tx", txHash).
		Str("sender", senderAddr).
		Uint64("nonce", nonce).
		Str("amount_lcu_base", amount.String()).
		Msg("listener: VoucherRedeemed event detected")

	// Look up the voucher UUID in Postgres by (sender_wallet, nonce).
	// We cannot recover the full UUID from the on-chain bytes32 (UUID is 36 bytes;
	// bytes32 fits only the first 32), so we use the unique (sender, nonce) pair.
	voucherID, err := l.findVoucherID(ctx, senderAddr, nonce)
	if err != nil {
		log.Error().Err(err).
			Str("sender", senderAddr).
			Uint64("nonce", nonce).
			Msg("listener: voucher not found in DB — may already be settled or not yet credited")
		return
	}

	if err := l.voucherSvc.Settle(ctx, voucherID, txHash); err != nil {
		// ErrNotFound means it was already settled (e.g. by the HTTP endpoint).
		// Log as warn rather than error — not a bug.
		log.Warn().Err(err).
			Str("voucher_id", voucherID).
			Str("tx", txHash).
			Msg("listener: settle returned error (possibly already settled)")
		return
	}

	log.Info().
		Str("voucher_id", voucherID).
		Str("tx", txHash).
		Msg("listener: voucher settled — pending → main balance")
}

// findVoucherID returns the UUID string of the pending_credit voucher for the
// given sender wallet address and nonce.
func (l *Listener) findVoucherID(ctx context.Context, senderWallet string, nonce uint64) (string, error) {
	var id string
	err := l.db.QueryRow(ctx, `
		SELECT v.id
		FROM   vouchers v
		JOIN   users    u ON u.id = v.sender_id
		WHERE  LOWER(u.wallet_address) = LOWER($1)
		AND    v.nonce  = $2
		AND    v.status = 'pending_credit'
		LIMIT  1`,
		senderWallet, nonce,
	).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("findVoucherID sender=%s nonce=%d: %w", senderWallet, nonce, err)
	}
	return id, nil
}

// ── Block-position persistence ─────────────────────────────────────────────────

// resolveStartBlock determines where to begin scanning:
//  1. Redis saved position  (resuming after restart)
//  2. l.startBlock env var  (explicit deployment block)
//  3. Latest chain block    (safe default — only new events)
func (l *Listener) resolveStartBlock(ctx context.Context) uint64 {
	// 1. Redis
	if val, err := l.rdb.Get(ctx, redisLastBlock).Result(); err == nil {
		if b, err := strconv.ParseUint(val, 10, 64); err == nil {
			log.Info().Uint64("block", b).Msg("listener: resuming from Redis-saved block")
			return b
		}
	}

	// 2. Explicit start block
	if l.startBlock > 0 {
		log.Info().Uint64("block", l.startBlock).Msg("listener: starting from configured start block")
		return l.startBlock
	}

	// 3. Latest block on chain (don't reprocess history)
	client, err := ethclient.DialContext(ctx, l.rpcURL)
	if err != nil {
		log.Warn().Err(err).Msg("listener: could not get latest block — defaulting to 0")
		return 0
	}
	defer client.Close()

	latest, err := client.BlockNumber(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("listener: could not get latest block — defaulting to 0")
		return 0
	}
	log.Info().Uint64("block", latest).Msg("listener: no start block configured — starting from latest")
	return latest
}

func (l *Listener) saveLastBlock(ctx context.Context, block uint64) {
	if err := l.rdb.Set(ctx, redisLastBlock, block, 0).Err(); err != nil {
		log.Warn().Err(err).Uint64("block", block).Msg("listener: failed to save last block to Redis")
	}
}
