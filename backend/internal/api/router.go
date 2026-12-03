package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/paylix/backend/internal/auth"
	"github.com/paylix/backend/internal/blockchain"
	"github.com/paylix/backend/internal/fraud"
	"github.com/paylix/backend/internal/voucher"
	"github.com/paylix/backend/internal/wallet"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
)

func jsonUnmarshalString(s string, v interface{}) error { return json.Unmarshal([]byte(s), v) }

// NewRouter wires all HTTP routes and middleware.
// blockchainSvc may be nil — when nil, on-chain redemption is skipped (local dev / test).
func NewRouter(
	authSvc       *auth.Service,
	voucherSvc    *voucher.Service,
	walletSvc     *wallet.Service,
	fraudSvc      *fraud.Service,
	blockchainSvc *blockchain.Service,
	jwtSecret     []byte,
) http.Handler {
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(corsMiddleware())
	r.Use(requestLogger())

	// ── Public routes ─────────────────────────────────────────────────────────
	public := r.Group("/api/v1")
	{
		public.POST("/auth/send-otp", sendOtpHandler(authSvc))
		public.POST("/auth/register", registerHandler(authSvc, blockchainSvc))
		public.POST("/auth/login",    loginHandler(authSvc))
		public.GET("/health",         healthHandler())
	}

	// ── Authenticated routes ──────────────────────────────────────────────────
	protected := r.Group("/api/v1")
	protected.Use(jwtMiddleware(authSvc))
	{
		protected.POST("/auth/logout", logoutHandler(authSvc))

		// Wallet
		protected.GET("/wallet/balance", getBalanceHandler(walletSvc))
		protected.GET("/wallet/history", getHistoryHandler(walletSvc))
		protected.POST("/wallet/sync",   syncHandler(walletSvc))

		// Vouchers
		protected.POST("/voucher/issue",         issueVoucherHandler(voucherSvc, fraudSvc))
		protected.POST("/voucher/credit-pending", creditPendingHandler(voucherSvc, fraudSvc, blockchainSvc))
		protected.POST("/voucher/cancel",         cancelVoucherHandler(voucherSvc))
		protected.POST("/voucher/settle",         settleHandler(voucherSvc))

		// Offline sync: phones POST a batch of device-signed vouchers they
		// accumulated while offline. Either sender or receiver can upload.
		protected.POST("/sync/upload-vouchers",   syncUploadHandler(voucherSvc, blockchainSvc))

		// Device
		protected.POST("/device/attest", attestDeviceHandler(fraudSvc))
	}

	return r
}

// ── Auth handlers ─────────────────────────────────────────────────────────────

func sendOtpHandler(svc *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Phone string `json:"phone" binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if err := svc.SendOTP(c.Request.Context(), req.Phone); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "OTP sent"})
	}
}

func registerHandler(svc *auth.Service, blockchainSvc *blockchain.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Name          string `json:"name"           binding:"required"`
			Phone         string `json:"phone"          binding:"required"`
			Email         string `json:"email"          binding:"required"`
			WalletAddress string `json:"wallet_address" binding:"required"`
			PubKey        string `json:"pub_key"        binding:"required"`
			DeviceID      string `json:"device_id"      binding:"required"`
			OTP           string `json:"otp"            binding:"required,len=6"`
			Platform      string `json:"platform"       binding:"required,oneof=ios android"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		userID, err := svc.Register(
			c.Request.Context(),
			req.Name, req.Phone, req.Email,
			req.WalletAddress, req.PubKey, req.DeviceID, req.OTP, req.Platform,
		)
		if err != nil {
			status := http.StatusConflict
			if err == auth.ErrInvalidOTP {
				status = http.StatusUnauthorized
			}
			c.JSON(status, gin.H{"error": err.Error()})
			return
		}

		// Mint a JWT here so the client doesn't need to call /auth/login with
		// the same OTP (which would fail — verifyOTP is destructive).
		token, err := svc.IssueJWT(userID, req.WalletAddress, req.DeviceID)
		if err != nil {
			log.Error().Err(err).Str("user_id", userID).Msg("auth: failed to issue JWT after register")
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not issue session token"})
			return
		}

		// Fire vault.register() on-chain so the user gets their INITIAL_GRANT.
		// Async: we don't block signup on the relayer tx.
		if blockchainSvc != nil {
			wallet := req.WalletAddress
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				txHash, err := blockchainSvc.RegisterUser(ctx, wallet)
				switch {
				case errors.Is(err, blockchain.ErrAlreadyRegistered):
					log.Info().Str("wallet", wallet).Msg("blockchain: vault already has this user — skipping register")
				case err != nil:
					log.Error().Err(err).Str("wallet", wallet).Msg("blockchain: vault.register failed")
				default:
					log.Info().Str("tx", txHash).Str("wallet", wallet).Msg("blockchain: register tx submitted")
				}
			}()
		}

		c.JSON(http.StatusCreated, gin.H{
			"user_id":             userID,
			"token":               token,
			"initial_balance_lcu": 10000,
		})
	}
}

func loginHandler(svc *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Phone    string `json:"phone"     binding:"required"`
			OTP      string `json:"otp"       binding:"required,len=6"`
			DeviceID string `json:"device_id" binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		token, err := svc.Login(c.Request.Context(), req.Phone, req.OTP, req.DeviceID)
		if err != nil {
			status := http.StatusUnauthorized
			if err == auth.ErrUserNotFound {
				status = http.StatusNotFound
			}
			c.JSON(status, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"token": token})
	}
}

func logoutHandler(svc *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		token := bearerToken(c)
		_ = svc.Logout(c.Request.Context(), token)
		c.JSON(http.StatusOK, gin.H{"message": "logged out"})
	}
}

// ── Wallet handlers ───────────────────────────────────────────────────────────

func getBalanceHandler(svc *wallet.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := c.GetString("user_id")
		bal, err := svc.GetBalance(c.Request.Context(), userID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"main_lcu":    float64(bal.Main) / 100,
			"pending_lcu": float64(bal.Pending) / 100,
		})
	}
}

func getHistoryHandler(svc *wallet.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := c.GetString("user_id")
		records, err := svc.GetHistory(c.Request.Context(), userID, 20, 0)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"transactions": records})
	}
}

func syncHandler(svc *wallet.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := c.GetString("user_id")
		if err := svc.SyncOfflineQuota(c.Request.Context(), userID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "offline quota reset", "quota": 5})
	}
}

// ── Voucher handlers ──────────────────────────────────────────────────────────

func issueVoucherHandler(svc *voucher.Service, fraudSvc *fraud.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := c.GetString("user_id")
		wallet := c.GetString("wallet_address")

		// Either receiver_phone or receiver_wallet must be supplied.
		// Phone is the user-friendly path; wallet remains for advanced/QR scan flows.
		var req struct {
			ReceiverWallet string `json:"receiver_wallet"`
			ReceiverPhone  string `json:"receiver_phone"`
			Amount         uint64 `json:"amount" binding:"required,min=1"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		receiverWallet := req.ReceiverWallet
		if receiverWallet == "" {
			if req.ReceiverPhone == "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": "receiver_phone or receiver_wallet is required"})
				return
			}
			w, err := svc.WalletByPhone(c.Request.Context(), req.ReceiverPhone)
			if err != nil {
				c.JSON(http.StatusNotFound, gin.H{"error": "no Paylix user with that phone number"})
				return
			}
			receiverWallet = w
		}

		// Fraud pre-check
		// (balance fetched inside voucher.Issue — pass 0 for now; service does the DB check)
		risk, err := fraudSvc.AssessVoucherIssue(c.Request.Context(), userID, wallet, req.Amount, 0)
		if err == nil && risk.Level == "high" {
			c.JSON(http.StatusForbidden, gin.H{"error": risk.Reason})
			return
		}

		v, err := svc.Issue(c.Request.Context(), userID, wallet, receiverWallet, req.Amount)
		if err != nil {
			status := http.StatusInternalServerError
			if err == voucher.ErrQuotaExceeded || err == voucher.ErrInsufficientFunds {
				status = http.StatusUnprocessableEntity
			}
			if err == voucher.ErrDeviceCompromised {
				status = http.StatusForbidden
			}
			c.JSON(status, gin.H{"error": err.Error()})
			return
		}

		c.JSON(http.StatusCreated, v)
	}
}

func creditPendingHandler(svc *voucher.Service, fraudSvc *fraud.Service, blockchainSvc *blockchain.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		receiverID := c.GetString("user_id")

		var qr voucher.QRVoucher
		if err := c.ShouldBindJSON(&qr); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		// Fraud check
		risk, _ := fraudSvc.CheckRedemptionAnomaly(c.Request.Context(), qr.ID, receiverID)
		if risk != nil && risk.Level == "high" {
			c.JSON(http.StatusForbidden, gin.H{"error": risk.Reason})
			return
		}

		if err := svc.CreditPending(c.Request.Context(), receiverID, &qr); err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}

		// Fire on-chain redemption asynchronously — the blockchain event listener
		// will detect the VoucherRedeemed event and settle pending → main in the DB.
		if blockchainSvc != nil {
			qrCopy := qr // capture for goroutine
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				txHash, err := blockchainSvc.RedeemVoucher(ctx, &qrCopy)
				if err != nil {
					log.Error().Err(err).Str("voucher_id", qrCopy.ID).Msg("blockchain: redeemVoucher failed")
				} else {
					log.Info().Str("tx", txHash).Str("voucher_id", qrCopy.ID).Msg("blockchain: tx submitted")
				}
			}()
		}

		c.JSON(http.StatusOK, gin.H{"message": "pending balance credited", "voucher_id": qr.ID})
	}
}

func cancelVoucherHandler(svc *voucher.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := c.GetString("user_id")
		var req struct {
			VoucherID string `json:"voucher_id" binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if err := svc.Cancel(c.Request.Context(), userID, req.VoucherID); err != nil {
			status := http.StatusUnprocessableEntity
			switch err {
			case voucher.ErrNotFound:
				status = http.StatusNotFound
			case voucher.ErrNotOwner:
				status = http.StatusForbidden
			}
			c.JSON(status, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "voucher cancelled", "voucher_id": req.VoucherID})
	}
}

func syncUploadHandler(voucherSvc *voucher.Service, blockchainSvc *blockchain.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Vouchers []voucher.SyncedVoucher `json:"vouchers" binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		results := voucherSvc.SyncUpload(c.Request.Context(), req.Vouchers)

		// Fire chain-submit for each newly-settled voucher. The retry worker
		// catches failures here, so this is best-effort.
		if blockchainSvc != nil {
			for _, r := range results {
				if r.Status != "settled" || r.ChainPayload == "" {
					continue
				}
				payload := r.ChainPayload
				voucherID := r.ID
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
					defer cancel()
					var qr voucher.QRVoucher
					if err := jsonUnmarshalString(payload, &qr); err != nil {
						log.Error().Err(err).Str("voucher_id", voucherID).Msg("sync: re-parse chain payload failed")
						return
					}
					txHash, err := blockchainSvc.RedeemVoucher(ctx, &qr)
					if err != nil {
						log.Error().Err(err).Str("voucher_id", voucherID).Msg("sync: chain redeem submit failed (retry worker will retry)")
						return
					}
					log.Info().Str("tx", txHash).Str("voucher_id", voucherID).Msg("sync: chain redeem submitted")
				}()
			}
		}

		c.JSON(http.StatusOK, gin.H{"results": results})
	}
}

func settleHandler(svc *voucher.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			VoucherID string `json:"voucher_id" binding:"required"`
			TxHash    string `json:"tx_hash"    binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if err := svc.Settle(c.Request.Context(), req.VoucherID, req.TxHash); err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "settled", "voucher_id": req.VoucherID})
	}
}

// ── Device attestation ────────────────────────────────────────────────────────

func attestDeviceHandler(fraudSvc *fraud.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := c.GetString("user_id")
		var req struct {
			AttestationOK bool   `json:"attestation_ok"`
			Reason        string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if !req.AttestationOK {
			_ = fraudSvc.FlagDevice(c.Request.Context(), userID, req.Reason)
			c.JSON(http.StatusForbidden, gin.H{"error": "device integrity failed — offline mode disabled"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"offline_mode": true})
	}
}

// ── Health ────────────────────────────────────────────────────────────────────

func healthHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "paylix-backend"})
	}
}

// ── Middleware ─────────────────────────────────────────────────────────────────

func jwtMiddleware(svc *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		token := bearerToken(c)
		if token == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing token"})
			return
		}
		if svc.IsBlacklisted(c.Request.Context(), token) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "token revoked"})
			return
		}
		claims, err := svc.ParseJWT(token)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
			return
		}
		c.Set("user_id",       claims.UserID)
		c.Set("wallet_address", claims.WalletAddress)
		c.Set("device_id",     claims.DeviceID)
		c.Next()
	}
}

func corsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET,POST,PUT,DELETE,OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Authorization,Content-Type")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func requestLogger() gin.HandlerFunc {
	return gin.LoggerWithConfig(gin.LoggerConfig{
		SkipPaths: []string{"/api/v1/health"},
	})
}

func bearerToken(c *gin.Context) string {
	header := c.GetHeader("Authorization")
	if strings.HasPrefix(header, "Bearer ") {
		return header[7:]
	}
	return ""
}
