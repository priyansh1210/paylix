package wallet

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Balance struct {
	Main    uint64 `json:"main_balance"`
	Pending uint64 `json:"pending_balance"`
	// LCU display: divide by 100 for 2-decimal representation
}

type TransactionRecord struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Amount    uint64 `json:"amount"`
	Counterparty string `json:"counterparty"`
	TxHash    string `json:"tx_hash,omitempty"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
}

type Service struct {
	db *pgxpool.Pool
}

func NewService(db *pgxpool.Pool) *Service {
	return &Service{db: db}
}

// GetBalance returns current main and pending LCU balances for a user.
func (s *Service) GetBalance(ctx context.Context, userID string) (*Balance, error) {
	var b Balance
	err := s.db.QueryRow(ctx, `
		SELECT main_balance, pending_balance FROM users WHERE id = $1`, userID).
		Scan(&b.Main, &b.Pending)
	if err != nil {
		return nil, fmt.Errorf("wallet: get balance: %w", err)
	}
	return &b, nil
}

// GetHistory returns paginated transaction history for a user.
func (s *Service) GetHistory(ctx context.Context, userID string, limit, offset int) ([]TransactionRecord, error) {
	rows, err := s.db.Query(ctx, `
		SELECT
			t.id,
			t.type,
			t.amount,
			CASE WHEN t.from_user = $1 THEN u2.wallet_address ELSE u1.wallet_address END AS counterparty,
			COALESCE(t.tx_hash, '') AS tx_hash,
			t.status,
			t.created_at::TEXT
		FROM transactions t
		JOIN users u1 ON u1.id = t.from_user
		JOIN users u2 ON u2.id = t.to_user
		WHERE t.from_user = $1 OR t.to_user = $1
		ORDER BY t.created_at DESC
		LIMIT $2 OFFSET $3`,
		userID, limit, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("wallet: query history: %w", err)
	}
	defer rows.Close()

	// Start as empty slice (not nil) so JSON encodes as [] rather than null —
	// clients with strict decoders (kotlinx.serialization) reject null for a
	// non-nullable List, and the whole wallet refresh would silently abort.
	records := make([]TransactionRecord, 0)
	for rows.Next() {
		var r TransactionRecord
		if err := rows.Scan(&r.ID, &r.Type, &r.Amount, &r.Counterparty, &r.TxHash, &r.Status, &r.CreatedAt); err != nil {
			return nil, err
		}
		records = append(records, r)
	}
	return records, nil
}

// SyncOfflineQuota resets the sender's offline_used counter after a successful sync.
func (s *Service) SyncOfflineQuota(ctx context.Context, userID string) error {
	_, err := s.db.Exec(ctx, `UPDATE users SET offline_used = 0 WHERE id = $1`, userID)
	return err
}
