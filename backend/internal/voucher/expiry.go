package voucher

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
)

// ExpiryWorker auto-cancels vouchers that are still in 'issued' status past
// their expiry (default 24h after issuance). Without this, a sender whose
// receiver never scans loses the locked funds forever.
//
// The sweep is nonce-top-down per sender: only the highest-nonce voucher per
// sender is eligible to cancel in a given pass. After cancelling it, the next
// pass may pick up the new highest-nonce voucher if it's also stale. That
// preserves the strict on-chain nonce sequence (cancelling a hole would brick
// every later voucher's on-chain redemption).
type ExpiryWorker struct {
	db  *pgxpool.Pool
	rdb *redis.Client
	svc *Service
}

const (
	expiryTick      = 1 * time.Minute
	expiryBatchLog  = 20
)

func NewExpiryWorker(db *pgxpool.Pool, rdb *redis.Client, svc *Service) *ExpiryWorker {
	return &ExpiryWorker{db: db, rdb: rdb, svc: svc}
}

// Start runs the expiry sweep until ctx is cancelled.
func (w *ExpiryWorker) Start(ctx context.Context) {
	log.Info().Dur("tick", expiryTick).Msg("voucher expiry worker starting")
	t := time.NewTicker(expiryTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			log.Info().Msg("voucher expiry worker stopped")
			return
		case <-t.C:
			w.sweep(ctx)
		}
	}
}

// sweep iterates until no more top-of-nonce expired vouchers remain. Bounded
// in practice by the number of expired vouchers; each pass cancels at most
// one per sender, so worst case is O(senders × max_quota=5).
func (w *ExpiryWorker) sweep(ctx context.Context) {
	for pass := 0; pass < 50; pass++ {
		rows, err := w.db.Query(ctx, `
			SELECT v.id, v.sender_id
			FROM   vouchers v
			WHERE  v.status = 'issued'
			AND    v.expiry < NOW()
			AND NOT EXISTS (
				SELECT 1 FROM vouchers v2
				WHERE  v2.sender_id = v.sender_id
				AND    v2.nonce     > v.nonce
			)
			LIMIT 100`)
		if err != nil {
			log.Error().Err(err).Msg("expiry: scan query failed")
			return
		}

		type doomed struct{ id, senderID string }
		var batch []doomed
		for rows.Next() {
			var id, sid string
			if err := rows.Scan(&id, &sid); err != nil {
				continue
			}
			batch = append(batch, doomed{id, sid})
		}
		rows.Close()

		if len(batch) == 0 {
			return
		}

		for _, d := range batch {
			if err := w.svc.Cancel(ctx, d.senderID, d.id); err != nil {
				log.Warn().Err(err).Str("voucher_id", d.id).Msg("expiry: cancel rejected")
				continue
			}
			log.Info().Str("voucher_id", d.id).Msg("expiry: voucher auto-cancelled (past 24h expiry)")
		}
	}
}
