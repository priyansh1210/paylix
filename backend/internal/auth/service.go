package auth

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
)

var (
	ErrInvalidOTP        = errors.New("auth: invalid or expired OTP")
	ErrDeviceCompromised = errors.New("auth: device integrity check failed")
	ErrUserNotFound      = errors.New("auth: user not found")
	ErrPhoneExists       = errors.New("auth: phone number already registered")
)

const otpTTL = 5 * time.Minute

// Claims extends standard JWT claims with Paylix-specific fields.
type Claims struct {
	UserID        string `json:"uid"`
	WalletAddress string `json:"wallet"`
	DeviceID      string `json:"did"`
	jwt.RegisteredClaims
}

type Service struct {
	db        *pgxpool.Pool
	rdb       *redis.Client
	jwtSecret []byte
}

func NewService(db *pgxpool.Pool, rdb *redis.Client, jwtSecret []byte) *Service {
	return &Service{db: db, rdb: rdb, jwtSecret: jwtSecret}
}

// ── OTP ───────────────────────────────────────────────────────────────────────

// SendOTP generates a 6-digit OTP for the given phone number and stores it in
// Redis with a 5-minute TTL. In production, integrate an SMS provider here.
func (s *Service) SendOTP(ctx context.Context, phone string) error {
	otp := fmt.Sprintf("%06d", rand.Intn(1_000_000))
	key := otpKey(phone)
	if err := s.rdb.Set(ctx, key, otp, otpTTL).Err(); err != nil {
		return fmt.Errorf("auth: store otp: %w", err)
	}

	// TODO: replace with real SMS provider (e.g. Twilio, AWS SNS)
	log.Info().Str("phone", phone).Str("otp", otp).Msg("OTP generated (send via SMS in prod)")
	return nil
}

// verifyOTP checks the OTP for a phone number. On success it deletes the key so
// the OTP cannot be reused.
func (s *Service) verifyOTP(ctx context.Context, phone, otp string) error {
	key := otpKey(phone)
	stored, err := s.rdb.Get(ctx, key).Result()
	if err != nil {
		return ErrInvalidOTP
	}
	if stored != otp {
		return ErrInvalidOTP
	}
	s.rdb.Del(ctx, key)
	return nil
}

func otpKey(phone string) string { return "otp:" + phone }

// ── Register ──────────────────────────────────────────────────────────────────

// Register verifies the OTP, then creates a new user with the device-derived
// wallet address and the corresponding device pub_key (used later for offline
// voucher signature verification at sync time).
func (s *Service) Register(ctx context.Context, name, phone, email, walletAddress, pubKey, deviceID, otp, platform string) (string, error) {
	if err := s.verifyOTP(ctx, phone, otp); err != nil {
		return "", err
	}

	userID := uuid.New().String()
	_, err := s.db.Exec(ctx, `
		INSERT INTO users (id, name, phone, email, wallet_address, pub_key, device_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		userID, name, phone, email, walletAddress, pubKey, deviceID,
	)
	if err != nil {
		return "", fmt.Errorf("auth: insert user: %w", err)
	}

	_, err = s.db.Exec(ctx, `
		INSERT INTO devices (user_id, device_id, platform)
		VALUES ($1, $2, $3)
		ON CONFLICT (user_id, device_id) DO NOTHING`,
		userID, deviceID, platform,
	)
	if err != nil {
		return "", fmt.Errorf("auth: insert device: %w", err)
	}

	return userID, nil
}

// ── Login ─────────────────────────────────────────────────────────────────────

// Login verifies the OTP for the phone number and returns a signed JWT.
func (s *Service) Login(ctx context.Context, phone, otp, deviceID string) (string, error) {
	if err := s.verifyOTP(ctx, phone, otp); err != nil {
		return "", err
	}

	var userID, wallet string
	var compromised bool
	err := s.db.QueryRow(ctx, `
		SELECT id, wallet_address, is_compromised
		FROM users WHERE phone = $1`, phone,
	).Scan(&userID, &wallet, &compromised)
	if err != nil {
		return "", ErrUserNotFound
	}

	if compromised {
		return "", ErrDeviceCompromised
	}

	_, _ = s.db.Exec(ctx, `
		UPDATE devices SET last_seen = NOW()
		WHERE user_id = $1 AND device_id = $2`, userID, deviceID)

	return s.issueJWT(userID, wallet, deviceID)
}

// ── Logout ────────────────────────────────────────────────────────────────────

// Logout invalidates the token via Redis blacklist.
func (s *Service) Logout(ctx context.Context, tokenString string) error {
	claims, err := s.ParseJWT(tokenString)
	if err != nil {
		return err
	}
	ttl := time.Until(claims.ExpiresAt.Time)
	if ttl > 0 {
		s.rdb.Set(ctx, "jwt:blacklist:"+tokenString, "1", ttl)
	}
	return nil
}

// ── JWT ───────────────────────────────────────────────────────────────────────

// ParseJWT validates and parses a JWT string.
func (s *Service) ParseJWT(tokenString string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("auth: unexpected signing method")
		}
		return s.jwtSecret, nil
	})
	if err != nil || !token.Valid {
		return nil, ErrInvalidOTP
	}
	claims, ok := token.Claims.(*Claims)
	if !ok {
		return nil, ErrInvalidOTP
	}
	return claims, nil
}

// IsBlacklisted checks if a JWT has been logged out.
func (s *Service) IsBlacklisted(ctx context.Context, tokenString string) bool {
	result := s.rdb.Exists(ctx, "jwt:blacklist:"+tokenString)
	return result.Val() > 0
}

// IssueJWT mints a JWT for an already-authenticated user. Exported so the
// register handler can return a token directly without forcing the client to
// burn its single-use OTP on a follow-up /auth/login call.
func (s *Service) IssueJWT(userID, wallet, deviceID string) (string, error) {
	return s.issueJWT(userID, wallet, deviceID)
}

func (s *Service) issueJWT(userID, wallet, deviceID string) (string, error) {
	claims := Claims{
		UserID:        userID,
		WalletAddress: wallet,
		DeviceID:      deviceID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Issuer:    "paylix",
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(s.jwtSecret)
}
