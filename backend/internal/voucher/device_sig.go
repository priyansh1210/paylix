// Package voucher's device_sig.go mirrors the Android VoucherSigner so the
// backend can verify offline-signed vouchers uploaded by either side at sync.
package voucher

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// canonicalVoucherBytes builds the 80-byte canonical representation that
// Android's VoucherSigner.canonicalBytes produces. Layout:
//
//	[16] UUID raw bytes
//	[20] sender wallet (last 20 of address)
//	[20] receiver wallet
//	[ 8] amount   (uint64 big-endian)
//	[ 8] nonce    (uint64 big-endian)
//	[ 8] expiry   (int64 unix seconds, big-endian)
func canonicalVoucherBytes(id, sender, receiver string, amount, nonce uint64, expiry int64) ([]byte, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return nil, fmt.Errorf("voucher: bad uuid: %w", err)
	}
	senderAddr, err := addrBytes(sender)
	if err != nil {
		return nil, fmt.Errorf("voucher: bad sender addr: %w", err)
	}
	receiverAddr, err := addrBytes(receiver)
	if err != nil {
		return nil, fmt.Errorf("voucher: bad receiver addr: %w", err)
	}
	buf := make([]byte, 0, 80)
	buf = append(buf, u[:]...)
	buf = append(buf, senderAddr...)
	buf = append(buf, receiverAddr...)
	buf = binary.BigEndian.AppendUint64(buf, amount)
	buf = binary.BigEndian.AppendUint64(buf, nonce)
	buf = binary.BigEndian.AppendUint64(buf, uint64(expiry))
	return buf, nil
}

// verifyDeviceSig reproduces the Android-side SHA256withECDSA verification.
// pubKeyHex is the device's X.509 SubjectPublicKeyInfo (what KeystoreManager
// returns); sigHex is the DER-encoded ECDSA signature.
func verifyDeviceSig(canonical []byte, pubKeyHex, sigHex string) (bool, error) {
	pubBytes, err := hex.DecodeString(strings.TrimPrefix(pubKeyHex, "0x"))
	if err != nil {
		return false, fmt.Errorf("voucher: bad pubkey hex: %w", err)
	}
	sigBytes, err := hex.DecodeString(strings.TrimPrefix(sigHex, "0x"))
	if err != nil {
		return false, fmt.Errorf("voucher: bad signature hex: %w", err)
	}

	pub, err := x509.ParsePKIXPublicKey(pubBytes)
	if err != nil {
		return false, fmt.Errorf("voucher: parse pubkey: %w", err)
	}
	ecPub, ok := pub.(*ecdsa.PublicKey)
	if !ok {
		return false, fmt.Errorf("voucher: pubkey is not ECDSA")
	}

	hashed := sha256.Sum256(canonical)
	return ecdsa.VerifyASN1(ecPub, hashed[:], sigBytes), nil
}

// addrBytes parses a "0x..." 40-hex-char wallet address into 20 raw bytes.
func addrBytes(addr string) ([]byte, error) {
	s := strings.TrimPrefix(strings.TrimPrefix(addr, "0x"), "0X")
	if len(s) != 40 {
		return nil, fmt.Errorf("expected 40 hex chars, got %d", len(s))
	}
	return hex.DecodeString(s)
}
