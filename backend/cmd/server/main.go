package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/paylix/backend/internal/api"
	"github.com/paylix/backend/internal/auth"
	"github.com/paylix/backend/internal/blockchain"
	"github.com/paylix/backend/internal/db"
	"github.com/paylix/backend/internal/fraud"
	"github.com/paylix/backend/internal/listener"
	"github.com/paylix/backend/internal/voucher"
	"github.com/paylix/backend/internal/wallet"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

func main() {
	// ── Logger ──────────────────────────────────────────────────────────────
	zerolog.TimeFieldFormat = zerolog.TimeFormatUnix
	if os.Getenv("ENV") != "production" {
		log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stderr})
	}

	// ── Database & Cache ────────────────────────────────────────────────────
	pgPool, err := db.NewPostgres(os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal().Err(err).Msg("failed to connect to PostgreSQL")
	}
	defer pgPool.Close()

	rdb, err := db.NewRedis(os.Getenv("REDIS_URL"))
	if err != nil {
		log.Fatal().Err(err).Msg("failed to connect to Redis")
	}
	defer rdb.Close()

	// ── Run migrations ───────────────────────────────────────────────────────
	if err := db.RunMigrations(pgPool); err != nil {
		log.Fatal().Err(err).Msg("migration failed")
	}

	// ── Services ─────────────────────────────────────────────────────────────
	jwtSecret  := []byte(mustEnv("JWT_SECRET"))
	signerKey  := mustEnv("BACKEND_SIGNER_PRIVATE_KEY") // hex ECDSA private key
	authSvc    := auth.NewService(pgPool, rdb, jwtSecret)
	voucherSvc := voucher.NewService(pgPool, rdb, signerKey)
	walletSvc  := wallet.NewService(pgPool)
	fraudSvc   := fraud.NewService(pgPool, rdb)

	// ── Background context shared by listener + retry worker ─────────────────
	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()

	// ── Blockchain relayer (submits redeemVoucher + register txs on behalf of users) ────
	var blockchainSvc *blockchain.Service
	redeemerAddr := os.Getenv("VOUCHER_REDEEMER_ADDRESS")
	vaultAddr := os.Getenv("PAYMENT_VAULT_ADDRESS")
	switch {
	case redeemerAddr == "":
		log.Warn().Msg("VOUCHER_REDEEMER_ADDRESS not set — on-chain redemption disabled")
	case vaultAddr == "":
		log.Warn().Msg("PAYMENT_VAULT_ADDRESS not set — on-chain redemption disabled")
	default:
		relayerKey := os.Getenv("DEPLOYER_PRIVATE_KEY") // deployer wallet pays gas
		rpcURL := envOr("POLYGON_AMOY_RPC", "https://rpc-amoy.polygon.technology")
		svc, err := blockchain.New(rpcURL, redeemerAddr, vaultAddr, relayerKey, 80002)
		if err != nil {
			log.Error().Err(err).Msg("blockchain relayer init failed — on-chain redemption disabled")
		} else {
			blockchainSvc = svc
		}
	}

	// ── Blockchain event listener ─────────────────────────────────────────────
	// Listens for VoucherRedeemed events on Polygon Amoy and auto-settles them.
	if redeemerAddr != "" {
		rpcURL := envOr("POLYGON_AMOY_RPC", "https://rpc-amoy.polygon.technology")

		var startBlock uint64
		if sb := os.Getenv("LISTENER_START_BLOCK"); sb != "" {
			if n, err := strconv.ParseUint(sb, 10, 64); err == nil {
				startBlock = n
			}
		}

		l := listener.New(rpcURL, redeemerAddr, startBlock, voucherSvc, pgPool, rdb)
		go l.Start(bgCtx)
		log.Info().Str("contract", redeemerAddr).Msg("blockchain listener goroutine launched")
	} else {
		log.Warn().Msg("VOUCHER_REDEEMER_ADDRESS not set — blockchain listener disabled")
	}

	// ── Voucher retry worker ──────────────────────────────────────────────────
	// Re-submits redeemVoucher for any voucher stuck in pending_credit past the
	// grace period (e.g. because the original async submission failed).
	if blockchainSvc != nil {
		go voucher.NewRetryWorker(pgPool, rdb, blockchainSvc).Start(bgCtx)
		log.Info().Msg("voucher retry worker goroutine launched")
	}

	// ── Voucher expiry worker ─────────────────────────────────────────────────
	// Auto-cancels vouchers stuck in 'issued' past their 24h expiry so a sender
	// whose receiver never scans gets their funds back without manual cleanup.
	go voucher.NewExpiryWorker(pgPool, rdb, voucherSvc).Start(bgCtx)
	log.Info().Msg("voucher expiry worker goroutine launched")

	// ── Router ────────────────────────────────────────────────────────────────
	if os.Getenv("ENV") == "production" {
		gin.SetMode(gin.ReleaseMode)
	}
	router := api.NewRouter(authSvc, voucherSvc, walletSvc, fraudSvc, blockchainSvc, jwtSecret)

	srv := &http.Server{
		Addr:         ":" + envOr("PORT", "8080"),
		Handler:      router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// ── Graceful shutdown ─────────────────────────────────────────────────────
	go func() {
		log.Info().Str("addr", srv.Addr).Msg("Paylix backend starting")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal().Err(err).Msg("server error")
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Error().Err(err).Msg("shutdown error")
	}
	log.Info().Msg("Paylix backend stopped")
}

func mustEnv(key string) string {
	v := os.Getenv(key)
	if v == "" {
		log.Fatal().Str("key", key).Msg("required environment variable not set")
	}
	return v
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
