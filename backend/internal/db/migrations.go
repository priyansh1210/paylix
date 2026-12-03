package db

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// RunMigrations applies all DDL migrations in order.
// In production, replace with golang-migrate or Atlas.
func RunMigrations(pool *pgxpool.Pool) error {
	migrations := []string{
		createUsersTable,
		createVouchersTable,
		createTransactionsTable,
		createDevicesTable,
		createAuditLogTable,
	}
	for _, sql := range migrations {
		if _, err := pool.Exec(context.Background(), sql); err != nil {
			return err
		}
	}
	return nil
}

const createUsersTable = `
CREATE TABLE IF NOT EXISTS users (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name            TEXT NOT NULL,
    phone           TEXT UNIQUE NOT NULL,
    email           TEXT,
    wallet_address  VARCHAR(66) UNIQUE NOT NULL,
    pub_key         TEXT NOT NULL DEFAULT '',         -- hex-encoded device public key (for offline voucher verification)
    device_id       TEXT NOT NULL,
    main_balance    BIGINT NOT NULL DEFAULT 1000000,  -- 10,000 LCU in base units
    pending_balance BIGINT NOT NULL DEFAULT 0,
    offline_quota   INT  NOT NULL DEFAULT 3,          -- max offline txns before sync
    offline_used    INT  NOT NULL DEFAULT 0,
    is_compromised  BOOLEAN NOT NULL DEFAULT FALSE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
-- Idempotent ALTER for existing databases (no-op if column already exists)
ALTER TABLE users ADD COLUMN IF NOT EXISTS pub_key TEXT NOT NULL DEFAULT '';`

const createVouchersTable = `
CREATE TABLE IF NOT EXISTS vouchers (
    id              UUID PRIMARY KEY,
    sender_id       UUID NOT NULL REFERENCES users(id),
    receiver_id     UUID NOT NULL REFERENCES users(id),
    amount          BIGINT NOT NULL,
    nonce           BIGINT NOT NULL,
    expiry          TIMESTAMPTZ NOT NULL,
    signature       TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'issued',
    -- status: issued | pending_credit | redeemed | expired | rejected
    qr_payload      TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    redeemed_at     TIMESTAMPTZ,
    CONSTRAINT vouchers_nonce_unique UNIQUE (sender_id, nonce)
);`

const createTransactionsTable = `
CREATE TABLE IF NOT EXISTS transactions (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    voucher_id   UUID REFERENCES vouchers(id),
    from_user    UUID NOT NULL REFERENCES users(id),
    to_user      UUID NOT NULL REFERENCES users(id),
    amount       BIGINT NOT NULL,
    tx_hash      TEXT,          -- blockchain tx hash after redemption
    type         TEXT NOT NULL, -- offline_payment | redemption | deposit | withdrawal
    status       TEXT NOT NULL DEFAULT 'pending',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);`

const createDevicesTable = `
CREATE TABLE IF NOT EXISTS devices (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        UUID NOT NULL REFERENCES users(id),
    device_id      TEXT NOT NULL,
    platform       TEXT NOT NULL,  -- ios | android
    attestation_ok BOOLEAN NOT NULL DEFAULT TRUE,
    last_seen      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT devices_unique UNIQUE (user_id, device_id)
);`

const createAuditLogTable = `
CREATE TABLE IF NOT EXISTS audit_log (
    id         BIGSERIAL PRIMARY KEY,
    actor_id   UUID REFERENCES users(id),
    action     TEXT NOT NULL,
    resource   TEXT,
    metadata   JSONB,
    ip_address TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);`
