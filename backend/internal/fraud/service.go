package fraud

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
)

const (
	// Rate-limit: max N voucher issues per window per user
	issueRateLimitMax    = 10
	issueRateLimitWindow = time.Hour

	// Anomaly: flag if single voucher > X% of total balance
	largeVoucherThreshold = 0.8 // 80%
)

type RiskLevel string

const (
	RiskLow    RiskLevel = "low"
	RiskMedium RiskLevel = "medium"
	RiskHigh   RiskLevel = "high"
)

type Assessment struct {
	Level  RiskLevel `json:"level"`
	Reason string    `json:"reason,omitempty"`
}

type Service struct {
	db  *pgxpool.Pool
	rdb *redis.Client
}

func NewService(db *pgxpool.Pool, rdb *redis.Client) *Service {
	return &Service{db: db, rdb: rdb}
}

// AssessVoucherIssue runs pre-issuance fraud checks.
// Returns a risk assessment; callers block issuance on RiskHigh.
func (s *Service) AssessVoucherIssue(ctx context.Context, userID, walletAddr string, amount, balance uint64) (*Assessment, error) {
	// 1. Rate limiting — too many vouchers in short window
	rateKey := fmt.Sprintf("fraud:rate:issue:%s", userID)
	count, err := s.rdb.Incr(ctx, rateKey).Result()
	if err == nil && count == 1 {
		s.rdb.Expire(ctx, rateKey, issueRateLimitWindow)
	}
	if count > issueRateLimitMax {
		s.flag(ctx, userID, "rate_limit_exceeded", fmt.Sprintf("issued %d vouchers in 1h", count))
		return &Assessment{Level: RiskHigh, Reason: "too many voucher requests"}, nil
	}

	// 2. Large transaction anomaly
	if balance > 0 && float64(amount)/float64(balance) > largeVoucherThreshold {
		s.flag(ctx, userID, "large_voucher", fmt.Sprintf("amount=%d balance=%d", amount, balance))
		return &Assessment{Level: RiskMedium, Reason: "unusually large offline payment"}, nil
	}

	// 3. Check if device is already flagged as compromised
	var compromised bool
	_ = s.db.QueryRow(ctx, `SELECT is_compromised FROM users WHERE id = $1`, userID).Scan(&compromised)
	if compromised {
		return &Assessment{Level: RiskHigh, Reason: "device integrity failed"}, nil
	}

	return &Assessment{Level: RiskLow}, nil
}

// FlagDevice marks a user's device as compromised, disabling offline mode.
func (s *Service) FlagDevice(ctx context.Context, userID, reason string) error {
	_, err := s.db.Exec(ctx, `UPDATE users SET is_compromised = TRUE WHERE id = $1`, userID)
	if err != nil {
		return fmt.Errorf("fraud: flag device: %w", err)
	}
	s.flag(ctx, userID, "device_compromised", reason)
	log.Warn().Str("user_id", userID).Str("reason", reason).Msg("device flagged as compromised")
	return nil
}

// CheckRedemptionAnomaly validates a voucher redemption attempt.
func (s *Service) CheckRedemptionAnomaly(ctx context.Context, voucherID, receiverID string) (*Assessment, error) {
	// Check for rapid re-submission (replay attempt before blockchain confirms)
	lockKey := fmt.Sprintf("fraud:redeem:lock:%s", voucherID)
	set, err := s.rdb.SetNX(ctx, lockKey, receiverID, 10*time.Minute).Result()
	if err != nil {
		return &Assessment{Level: RiskLow}, nil
	}
	if !set {
		s.flag(ctx, receiverID, "duplicate_redemption_attempt", "voucher "+voucherID)
		return &Assessment{Level: RiskHigh, Reason: "duplicate redemption detected"}, nil
	}
	return &Assessment{Level: RiskLow}, nil
}

// ── Internal helpers ───────────────────────────────────────────────────────────

func (s *Service) flag(ctx context.Context, userID, action, metadata string) {
	_, err := s.db.Exec(ctx, `
		INSERT INTO audit_log (actor_id, action, resource, metadata)
		VALUES ($1, $2, 'fraud_flag', jsonb_build_object('detail', $3))`,
		userID, action, metadata,
	)
	if err != nil {
		log.Error().Err(err).Msg("audit log insert failed")
	}
}
