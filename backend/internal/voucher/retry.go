package voucher

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
)

// Redeemer is the slice of blockchain.Service that RetryWorker needs.
// Defined here so retry doesn't import blockchain (which imports voucher).
type Redeemer interface {
	RedeemVoucher(ctx context.Context, qr *QRVoucher) (string, error)
	IsRedeemed(ctx context.Context, voucherID string) (bool, error)
}

// RetryWorker periodically resubmits redeemVoucher for any voucher still in
// `pending_credit` past a grace period. Handles the case where the original
// fire-and-forget goroutine in creditPendingHandler failed (OOG, RPC blip,
// backend crash before submission, etc.).
type RetryWorker struct {
	db       *pgxpool.Pool
	rdb      *redis.Client
	redeemer Redeemer
}

const (
	retryTick        = 60 * time.Second
	retryMinAgeSQL   = "2 minutes" // grace period before first retry
	retryThrottlePfx = "voucher:retry:"
	retryThrottleTTL = 5 * time.Minute
	retryBatchLimit  = 20
)

func NewRetryWorker(db *pgxpool.Pool, rdb *redis.Client, r Redeemer) *RetryWorker {
	return &RetryWorker{db: db, rdb: rdb, redeemer: r}
}

// Start runs the retry loop until ctx is cancelled.
func (w *RetryWorker) Start(ctx context.Context) {
	log.Info().Dur("tick", retryTick).Msg("voucher retry worker starting")
	t := time.NewTicker(retryTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			log.Info().Msg("voucher retry worker stopped")
			return
		case <-t.C:
			w.tick(ctx)
		}
	}
}

func (w *RetryWorker) tick(ctx context.Context) {
	rows, err := w.db.Query(ctx, `
		SELECT id, qr_payload
		FROM   vouchers
		WHERE  status = 'pending_credit'
		AND    created_at < NOW() - INTERVAL '`+retryMinAgeSQL+`'
		ORDER BY created_at
		LIMIT  $1`,
		retryBatchLimit,
	)
	if err != nil {
		log.Error().Err(err).Msg("retry: scan query failed")
		return
	}
	defer rows.Close()

	type stuck struct{ id, payload string }
	var todo []stuck
	for rows.Next() {
		var id, payload string
		if err := rows.Scan(&id, &payload); err != nil {
			continue
		}
		todo = append(todo, stuck{id, payload})
	}

	for _, v := range todo {
		w.attempt(ctx, v.id, v.payload)
	}
}

// attempt re-submits redeemVoucher for one stuck voucher if it hasn't been
// retried recently and isn't already settled on-chain.
func (w *RetryWorker) attempt(ctx context.Context, id, payload string) {
	if !w.claim(ctx, id) {
		return // recently attempted; back off
	}

	var qr QRVoucher
	if err := json.Unmarshal([]byte(payload), &qr); err != nil {
		log.Warn().Err(err).Str("voucher_id", id).Msg("retry: bad qr_payload — skipping")
		return
	}

	// If the previous redeem actually succeeded and the listener just hasn't
	// caught up, don't burn gas resubmitting.
	if done, err := w.redeemer.IsRedeemed(ctx, qr.ID); err == nil && done {
		log.Info().Str("voucher_id", id).Msg("retry: already redeemed on-chain — awaiting listener")
		return
	}

	txHash, err := w.redeemer.RedeemVoucher(ctx, &qr)
	if err != nil {
		log.Error().Err(err).Str("voucher_id", id).Msg("retry: resubmit failed")
		return
	}
	log.Info().Str("voucher_id", id).Str("tx", txHash).Msg("retry: redeemVoucher resubmitted")
}

// claim sets a throttle key so the same voucher isn't retried again for the
// TTL. Returns true if the caller successfully claimed it (key did not exist).
func (w *RetryWorker) claim(ctx context.Context, id string) bool {
	ok, err := w.rdb.SetNX(ctx, retryThrottlePfx+id, "1", retryThrottleTTL).Result()
	if err != nil {
		log.Warn().Err(err).Str("voucher_id", id).Msg("retry: throttle SETNX failed")
		return false
	}
	return ok
}
