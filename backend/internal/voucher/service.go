package voucher

import (
	"context"
	"crypto/ecdsa"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

const (
	maxOfflineTxns  = 5
	voucherTTL      = 24 * time.Hour
	redisNonceKey   = "voucher:nonce:%s" // sender wallet address
	redisQuotaKey   = "voucher:quota:%s" // sender user_id
)

var (
	ErrQuotaExceeded     = errors.New("voucher: offline quota exceeded (max 5 per sync)")
	ErrInsufficientFunds = errors.New("voucher: insufficient main balance")
	ErrDeviceCompromised = errors.New("voucher: device integrity failed — offline mode disabled")
	ErrNotFound          = errors.New("voucher: not found")
	ErrAlreadyRedeemed   = errors.New("voucher: already redeemed")
	ErrNotOwner          = errors.New("voucher: not your voucher")
	ErrNotCancellable    = errors.New("voucher: cannot cancel — already scanned, settled, or cancelled")
	ErrNotLatest         = errors.New("voucher: cannot cancel — a newer voucher exists from you; cancel newer ones first")
)

// Voucher is the canonical signed offline payment packet (full API response format).
type Voucher struct {
	ID        string    `json:"id"`
	Sender    string    `json:"sender"`
	Receiver  string    `json:"receiver"`
	Amount    uint64    `json:"amount"`
	Nonce     uint64    `json:"nonce"`
	Expiry    time.Time `json:"expiry"`
	Signature string    `json:"signature"`
	QRPayload string    `json:"qr_payload"`
}

// QRVoucher is the compact format encoded into QR codes and accepted by credit-pending.
// Compact keys keep the QR code small; Expiry is a Unix timestamp int64.
type QRVoucher struct {
	ID        string `json:"id"`
	Sender    string `json:"s"`
	Receiver  string `json:"r"`
	Amount    uint64 `json:"a"`
	Nonce     uint64 `json:"n"`
	Expiry    int64  `json:"e"`
	Signature string `json:"sig"`
}

// ToVoucher converts a QRVoucher into the internal Voucher representation.
func (q *QRVoucher) ToVoucher() *Voucher {
	return &Voucher{
		ID:        q.ID,
		Sender:    q.Sender,
		Receiver:  q.Receiver,
		Amount:    q.Amount,
		Nonce:     q.Nonce,
		Expiry:    time.Unix(q.Expiry, 0),
		Signature: q.Signature,
	}
}

type Service struct {
	db         *pgxpool.Pool
	rdb        *redis.Client
	signerKey  *ecdsa.PrivateKey
	signerAddr string
}

func NewService(db *pgxpool.Pool, rdb *redis.Client, signerKeyHex string) *Service {
	keyBytes, err := hex.DecodeString(signerKeyHex)
	if err != nil {
		panic(fmt.Sprintf("voucher: invalid signer key hex: %v", err))
	}
	key, err := crypto.ToECDSA(keyBytes)
	if err != nil {
		panic(fmt.Sprintf("voucher: invalid signer key: %v", err))
	}
	addr := crypto.PubkeyToAddress(key.PublicKey).Hex()
	return &Service{db: db, rdb: rdb, signerKey: key, signerAddr: addr}
}

// Issue creates and signs a new offline payment voucher.
// Called when the sender (online) requests an offline quota top-up, or when
// constructing the QR payload client-side (backend countersigns).
func (s *Service) Issue(ctx context.Context, senderID, senderWallet, receiverWallet string, amount uint64) (*Voucher, error) {
	// 1. Check device integrity
	var compromised bool
	if err := s.db.QueryRow(ctx, `SELECT is_compromised FROM users WHERE id = $1`, senderID).Scan(&compromised); err != nil {
		return nil, fmt.Errorf("voucher: fetch user: %w", err)
	}
	if compromised {
		return nil, ErrDeviceCompromised
	}

	// 2. Check offline quota (Redis for speed, DB for persistence)
	quotaKey := fmt.Sprintf(redisQuotaKey, senderID)
	quotaUsed, err := s.rdb.Get(ctx, quotaKey).Int()
	if err != nil {
		// Fall back to DB
		if err2 := s.db.QueryRow(ctx, `SELECT offline_used FROM users WHERE id = $1`, senderID).Scan(&quotaUsed); err2 != nil {
			return nil, fmt.Errorf("voucher: fetch quota: %w", err2)
		}
	}
	if quotaUsed >= maxOfflineTxns {
		return nil, ErrQuotaExceeded
	}

	// 3. Check balance
	var mainBalance uint64
	err = s.db.QueryRow(ctx, `SELECT main_balance FROM users WHERE id = $1`, senderID).Scan(&mainBalance)
	if err != nil {
		return nil, fmt.Errorf("voucher: fetch balance: %w", err)
	}
	if mainBalance < amount {
		return nil, ErrInsufficientFunds
	}

	// 4. Fetch receiver
	var receiverID string
	err = s.db.QueryRow(ctx, `SELECT id FROM users WHERE wallet_address = $1`, receiverWallet).Scan(&receiverID)
	if err != nil {
		return nil, fmt.Errorf("voucher: receiver not found")
	}

	// 5. Increment nonce atomically
	nonceKey := fmt.Sprintf(redisNonceKey, senderWallet)
	nonce, err := s.rdb.Incr(ctx, nonceKey).Uint64()
	if err != nil {
		// Fall back: fetch from DB
		var dbNonce uint64
		_ = s.db.QueryRow(ctx, `SELECT COALESCE(MAX(nonce),0) FROM vouchers WHERE sender_id = $1`, senderID).Scan(&dbNonce)
		nonce = dbNonce + 1
	}

	// 6. Build and sign voucher
	id := uuid.New()
	expiry := time.Now().Add(voucherTTL)
	sig, err := s.sign(id.String(), senderWallet, receiverWallet, amount, nonce, expiry)
	if err != nil {
		return nil, fmt.Errorf("voucher: sign: %w", err)
	}

	v := &Voucher{
		ID:        id.String(),
		Sender:    senderWallet,
		Receiver:  receiverWallet,
		Amount:    amount,
		Nonce:     nonce,
		Expiry:    expiry,
		Signature: hex.EncodeToString(sig),
	}
	v.QRPayload = v.toQRPayload()

	// 7. Persist voucher + deduct balance atomically
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, `
		INSERT INTO vouchers (id, sender_id, receiver_id, amount, nonce, expiry, signature, qr_payload, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'issued')`,
		id, senderID, receiverID, amount, nonce, expiry, hex.EncodeToString(sig), v.QRPayload,
	)
	if err != nil {
		return nil, fmt.Errorf("voucher: insert: %w", err)
	}

	_, err = tx.Exec(ctx, `
		UPDATE users SET main_balance = main_balance - $1, offline_used = offline_used + 1
		WHERE id = $2`,
		amount, senderID,
	)
	if err != nil {
		return nil, fmt.Errorf("voucher: deduct balance: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	// Update Redis quota
	s.rdb.Incr(ctx, quotaKey)

	return v, nil
}

// CreditPending is called when the receiver scans the QR and goes online.
// It validates the voucher signature and credits the receiver's pending balance.
func (s *Service) CreditPending(ctx context.Context, receiverID string, qr *QRVoucher) error {
	v := qr.ToVoucher()
	// Validate signature
	sig, err := hex.DecodeString(v.Signature)
	if err != nil {
		return errors.New("voucher: invalid signature encoding")
	}
	if !s.verifySignature(v, sig) {
		return errors.New("voucher: signature verification failed")
	}

	// Check expiry
	if time.Now().After(v.Expiry) {
		return errors.New("voucher: expired")
	}

	// Check if already redeemed
	var status string
	err = s.db.QueryRow(ctx, `SELECT status FROM vouchers WHERE id = $1`, v.ID).Scan(&status)
	if err != nil {
		return fmt.Errorf("voucher: not found in ledger")
	}
	if status != "issued" {
		return ErrAlreadyRedeemed
	}

	// Nonce anti-replay — reject any nonce already credited or settled.
	// Strict ordering (nonce == lastNonce+1) is enforced on-chain by VoucherRedeemer.sol.
	var lastCredited uint64
	_ = s.db.QueryRow(ctx, `
		SELECT COALESCE(MAX(nonce), 0) FROM vouchers
		WHERE sender_id = (SELECT id FROM users WHERE wallet_address = $1)
		AND status IN ('pending_credit', 'redeemed')`, v.Sender).Scan(&lastCredited)
	if v.Nonce <= lastCredited {
		return fmt.Errorf("voucher: nonce already credited (got %d, last credited %d)", v.Nonce, lastCredited)
	}

	// Credit receiver pending balance
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, `
		UPDATE vouchers SET status = 'pending_credit' WHERE id = $1`, v.ID)
	if err != nil {
		return fmt.Errorf("voucher: update status: %w", err)
	}

	_, err = tx.Exec(ctx, `
		UPDATE users SET pending_balance = pending_balance + $1 WHERE id = $2`,
		v.Amount, receiverID)
	if err != nil {
		return fmt.Errorf("voucher: credit pending: %w", err)
	}

	return tx.Commit(ctx)
}

// Settle moves pending → main balance after the blockchain tx confirms.
// Called by the webhook from the on-chain VoucherRedeemer event.
func (s *Service) Settle(ctx context.Context, voucherID, txHash string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var receiverID string
	var amount uint64
	err = tx.QueryRow(ctx, `
		SELECT receiver_id, amount FROM vouchers WHERE id = $1 AND status = 'pending_credit'`,
		voucherID).Scan(&receiverID, &amount)
	if err != nil {
		return ErrNotFound
	}

	_, err = tx.Exec(ctx, `
		UPDATE vouchers SET status = 'redeemed', redeemed_at = NOW() WHERE id = $1`, voucherID)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		UPDATE users
		SET pending_balance = pending_balance - $1,
		    main_balance    = main_balance + $1
		WHERE id = $2`,
		amount, receiverID)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO transactions (voucher_id, from_user, to_user, amount, tx_hash, type, status)
		SELECT $1,
		       (SELECT sender_id FROM vouchers WHERE id = $1),
		       receiver_id,
		       amount,
		       $2,
		       'redemption',
		       'confirmed'
		FROM vouchers WHERE id = $1`,
		voucherID, txHash)
	if err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// Cancel refunds an unscanned voucher to the sender. Only allowed when:
//  1. The caller is the sender (verified by JWT-derived userID).
//  2. The voucher is still in 'issued' state (not yet credited or settled).
//  3. The voucher is the sender's latest nonce — cancelling a hole in the
//     sequence would brick all subsequent vouchers' on-chain redemption.
//
// Atomically marks the voucher 'cancelled', refunds main_balance, decrements
// offline_used, and rolls back the Redis nonce counter by 1.
func (s *Service) Cancel(ctx context.Context, userID, voucherID string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var senderID, senderWallet, status string
	var amount, nonce uint64
	err = tx.QueryRow(ctx, `
		SELECT v.sender_id, u.wallet_address, v.amount, v.nonce, v.status
		FROM   vouchers v
		JOIN   users u ON u.id = v.sender_id
		WHERE  v.id = $1`,
		voucherID,
	).Scan(&senderID, &senderWallet, &amount, &nonce, &status)
	if err != nil {
		return ErrNotFound
	}
	if senderID != userID {
		return ErrNotOwner
	}
	if status != "issued" {
		return ErrNotCancellable
	}

	var maxNonce uint64
	err = tx.QueryRow(ctx, `SELECT COALESCE(MAX(nonce), 0) FROM vouchers WHERE sender_id = $1`, senderID).Scan(&maxNonce)
	if err != nil {
		return err
	}
	if maxNonce != nonce {
		return ErrNotLatest
	}

	if _, err := tx.Exec(ctx, `UPDATE vouchers SET status='cancelled' WHERE id=$1`, voucherID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE users
		SET   main_balance = main_balance + $1,
		      offline_used = GREATEST(offline_used - 1, 0)
		WHERE id = $2`, amount, senderID,
	); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return err
	}

	// Roll the Redis nonce counter back so the next Issue reuses this slot.
	// Safe because we verified above that no higher-nonce voucher exists.
	s.rdb.Decr(ctx, fmt.Sprintf(redisNonceKey, senderWallet))
	s.rdb.Decr(ctx, fmt.Sprintf(redisQuotaKey, senderID))
	return nil
}

// WalletByPhone resolves a phone-number lookup to a wallet address — used by
// the issue handler so senders can type the receiver's phone instead of the
// full 0x… wallet. Returns ErrNotFound if no user has that phone.
func (s *Service) WalletByPhone(ctx context.Context, phone string) (string, error) {
	var wallet string
	err := s.db.QueryRow(ctx, `SELECT wallet_address FROM users WHERE phone = $1`, phone).Scan(&wallet)
	if err != nil {
		return "", ErrNotFound
	}
	return wallet, nil
}

// SignerAddress returns the public address corresponding to the backend signer key.
func (s *Service) SignerAddress() string {
	return s.signerAddr
}

// ── Signing helpers ────────────────────────────────────────────────────────────

func (s *Service) sign(id, sender, receiver string, amount, nonce uint64, expiry time.Time) ([]byte, error) {
	digest := voucherDigest(id, sender, receiver, amount, nonce, expiry)
	hash := accounts.TextHash(digest)
	sig, err := crypto.Sign(hash, s.signerKey)
	if err != nil {
		return nil, err
	}
	// go-ethereum produces v∈{0,1}; Ethereum (and OpenZeppelin ECDSA.recover)
	// expect v∈{27,28}. Adjust here so the on-chain redeemer can recover.
	if len(sig) == 65 && sig[64] < 27 {
		sig[64] += 27
	}
	return sig, nil
}

func (s *Service) verifySignature(v *Voucher, sig []byte) bool {
	digest := voucherDigest(v.ID, v.Sender, v.Receiver, v.Amount, v.Nonce, v.Expiry)
	hash := accounts.TextHash(digest)
	// SigToPub wants v∈{0,1}; signatures we issue use the Ethereum {27,28}
	// convention. Normalise into a local copy so we don't mutate caller data.
	if len(sig) != 65 {
		return false
	}
	norm := make([]byte, 65)
	copy(norm, sig)
	if norm[64] >= 27 {
		norm[64] -= 27
	}
	pubKey, err := crypto.SigToPub(hash, norm)
	if err != nil {
		return false
	}
	recovered := crypto.PubkeyToAddress(*pubKey).Hex()
	return recovered == s.signerAddr
}

// voucherDigest produces the same hash as the Solidity _voucherDigest() function.
// Mirrors: keccak256(abi.encodePacked(bytes32, address, address, uint256, uint256, uint256))
// — note that abi.encodePacked widens uint256 fields to 32 bytes each.
func voucherDigest(id, sender, receiver string, amount, nonce uint64, expiry time.Time) []byte {
	idBytes := [32]byte{}
	copy(idBytes[:], []byte(id))

	packed := make([]byte, 0, 32+20+20+32+32+32)
	packed = append(packed, idBytes[:]...)
	packed = append(packed, hexToAddr(sender)...)
	packed = append(packed, hexToAddr(receiver)...)
	packed = append(packed, uint64ToBytes32(amount)...)
	packed = append(packed, uint64ToBytes32(nonce)...)
	packed = append(packed, uint64ToBytes32(uint64(expiry.Unix()))...)
	return crypto.Keccak256(packed)
}

func hexToAddr(addr string) []byte {
	if len(addr) >= 2 && addr[:2] == "0x" {
		addr = addr[2:]
	}
	b, _ := hex.DecodeString(addr)
	out := make([]byte, 20)
	copy(out[20-len(b):], b)
	return out
}

// uint64ToBytes32 returns the 32-byte big-endian encoding of v — matching
// Solidity's abi.encodePacked(uint256) representation.
func uint64ToBytes32(v uint64) []byte {
	b := make([]byte, 32)
	b[24] = byte(v >> 56)
	b[25] = byte(v >> 48)
	b[26] = byte(v >> 40)
	b[27] = byte(v >> 32)
	b[28] = byte(v >> 24)
	b[29] = byte(v >> 16)
	b[30] = byte(v >> 8)
	b[31] = byte(v)
	return b
}

func (v *Voucher) toQRPayload() string {
	// Compact JSON — mobile apps will parse this from the QR image
	return fmt.Sprintf(`{"id":"%s","s":"%s","r":"%s","a":%d,"n":%d,"e":%d,"sig":"%s"}`,
		v.ID, v.Sender, v.Receiver, v.Amount, v.Nonce, v.Expiry.Unix(), v.Signature)
}
