package voucher

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
)

// SyncedVoucher is the wire shape of a voucher uploaded by a mobile device
// at sync time. Mirrors the offline payment QR JSON keys produced by the
// Android app (id, s, r, a, n, e, sig, k).
type SyncedVoucher struct {
	ID        string `json:"id"`
	Sender    string `json:"s"`
	Receiver  string `json:"r"`
	Amount    uint64 `json:"a"`
	Nonce     uint64 `json:"n"`
	Expiry    int64  `json:"e"`
	Signature string `json:"sig"`
	PubKey    string `json:"k"`
}

// SyncResult is the per-voucher outcome the backend returns to the uploader.
// "settled" means the voucher was accepted and the DB now reflects it; the
// on-chain redeem will fire async (and the listener will move pending → main).
type SyncResult struct {
	ID            string `json:"id"`
	Status        string `json:"status"`
	Detail        string `json:"detail,omitempty"`
	ChainPayload  string `json:"-"` // re-signed QR JSON, used by the handler to fire chain submit
}

// SyncUpload processes a batch of device-signed vouchers — sender or receiver
// can upload, whoever reaches the backend first triggers settlement.
// Validation per voucher: device-sig verifies, pubkey binds to sender wallet,
// stored pubkey matches, sender/receiver exist, nonce unused, balance available.
func (s *Service) SyncUpload(ctx context.Context, batch []SyncedVoucher) []SyncResult {
	results := make([]SyncResult, 0, len(batch))
	for _, v := range batch {
		results = append(results, s.syncOne(ctx, v))
	}
	return results
}

func (s *Service) syncOne(ctx context.Context, v SyncedVoucher) SyncResult {
	// 1. Verify device signature against canonical bytes.
	canonical, err := canonicalVoucherBytes(v.ID, v.Sender, v.Receiver, v.Amount, v.Nonce, v.Expiry)
	if err != nil {
		return reject(v.ID, "invalid_payload", err.Error())
	}
	ok, err := verifyDeviceSig(canonical, v.PubKey, v.Signature)
	if err != nil || !ok {
		return reject(v.ID, "invalid_signature", "device signature failed verification")
	}

	// 2. PubKey must derive to the claimed sender wallet (binding check).
	if !pubKeyBindsTo(v.PubKey, v.Sender) {
		return reject(v.ID, "invalid_binding", "pub_key does not match sender wallet")
	}

	// 3. Sender + receiver must exist; sender's registered pubkey must match.
	var senderID, senderPubKey string
	var senderMain uint64
	err = s.db.QueryRow(ctx, `
		SELECT id, main_balance, pub_key
		FROM   users
		WHERE  LOWER(wallet_address) = LOWER($1)`,
		v.Sender,
	).Scan(&senderID, &senderMain, &senderPubKey)
	if err != nil {
		return reject(v.ID, "unknown_sender", "sender is not a Paylix user")
	}
	if !strings.EqualFold(strings.TrimPrefix(senderPubKey, "0x"), strings.TrimPrefix(v.PubKey, "0x")) {
		return reject(v.ID, "pubkey_mismatch", "voucher pub_key differs from sender's registered key")
	}

	var receiverID string
	err = s.db.QueryRow(ctx, `SELECT id FROM users WHERE LOWER(wallet_address) = LOWER($1)`, v.Receiver).
		Scan(&receiverID)
	if err != nil {
		return reject(v.ID, "unknown_receiver", "receiver is not a Paylix user")
	}

	// 4. Idempotency — same id replayed returns same result.
	var existingStatus string
	err = s.db.QueryRow(ctx, `SELECT status FROM vouchers WHERE id = $1`, v.ID).Scan(&existingStatus)
	if err == nil {
		return SyncResult{ID: v.ID, Status: "already_synced", Detail: "status=" + existingStatus}
	}

	// 5. Nonce uniqueness per sender — first sync wins on a double-spend.
	var conflictingVoucher string
	err = s.db.QueryRow(ctx, `
		SELECT id FROM vouchers WHERE sender_id = $1 AND nonce = $2`,
		senderID, v.Nonce,
	).Scan(&conflictingVoucher)
	if err == nil {
		return reject(v.ID, "double_spend",
			fmt.Sprintf("nonce %d already used by voucher %s", v.Nonce, conflictingVoucher))
	}

	// 6. Balance.
	if senderMain < v.Amount {
		return reject(v.ID, "insufficient_funds",
			fmt.Sprintf("sender main_balance=%d, voucher amount=%d", senderMain, v.Amount))
	}

	// 7. Re-sign the voucher with the backend's secp256k1 key using a fresh
	//    24h expiry so the on-chain redeemer (which checks block.timestamp <=
	//    expiry) still accepts it long after the device's 60s scan window.
	chainExpiry := time.Now().Add(24 * time.Hour)
	chainSig, err := s.sign(v.ID, v.Sender, v.Receiver, v.Amount, v.Nonce, chainExpiry)
	if err != nil {
		return reject(v.ID, "resign_failed", err.Error())
	}
	chainQR := QRVoucher{
		ID:        v.ID,
		Sender:    v.Sender,
		Receiver:  v.Receiver,
		Amount:    v.Amount,
		Nonce:     v.Nonce,
		Expiry:    chainExpiry.Unix(),
		Signature: hex.EncodeToString(chainSig),
	}
	chainQRJson, _ := json.Marshal(chainQR)

	// 8. Atomic: insert voucher + deduct sender main + credit receiver pending.
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return reject(v.ID, "db_error", err.Error())
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, `
		INSERT INTO vouchers
			(id, sender_id, receiver_id, amount, nonce, expiry, signature, qr_payload, status)
		VALUES ($1, $2, $3, $4, $5, to_timestamp($6), $7, $8, 'pending_credit')`,
		v.ID, senderID, receiverID, v.Amount, v.Nonce, chainExpiry.Unix(),
		hex.EncodeToString(chainSig), string(chainQRJson),
	)
	if err != nil {
		return reject(v.ID, "db_error", err.Error())
	}

	if _, err := tx.Exec(ctx, `
		UPDATE users SET main_balance = main_balance - $1 WHERE id = $2`,
		v.Amount, senderID,
	); err != nil {
		return reject(v.ID, "db_error", err.Error())
	}

	if _, err := tx.Exec(ctx, `
		UPDATE users SET pending_balance = pending_balance + $1 WHERE id = $2`,
		v.Amount, receiverID,
	); err != nil {
		return reject(v.ID, "db_error", err.Error())
	}

	if err := tx.Commit(ctx); err != nil {
		return reject(v.ID, "db_error", err.Error())
	}

	log.Info().
		Str("voucher_id", v.ID).
		Uint64("nonce", v.Nonce).
		Uint64("amount", v.Amount).
		Str("sender", v.Sender).
		Str("receiver", v.Receiver).
		Msg("sync: voucher accepted")

	return SyncResult{
		ID:           v.ID,
		Status:       "settled",
		Detail:       "credited to pending; chain redeem will follow",
		ChainPayload: string(chainQRJson),
	}
}

func reject(id, status, detail string) SyncResult {
	log.Warn().Str("voucher_id", id).Str("status", status).Msg("sync: " + detail)
	return SyncResult{ID: id, Status: status, Detail: detail}
}

// pubKeyBindsTo confirms last-20-bytes(pubKey) == address — same derivation
// KeystoreManager.walletAddress() uses on the device.
func pubKeyBindsTo(pubKeyHex, address string) bool {
	pubBytes, err := hex.DecodeString(strings.TrimPrefix(pubKeyHex, "0x"))
	if err != nil || len(pubBytes) < 20 {
		return false
	}
	tail := pubBytes[len(pubBytes)-20:]
	derived := "0x" + hex.EncodeToString(tail)
	return strings.EqualFold(derived, address)
}
