// Package totp wraps RFC 6238 TOTP verification and recovery-code helpers.
package totp

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"image/png"
	"math/big"
	"strings"
	"time"
	"unicode"

	"github.com/pquerna/otp"
	ptotp "github.com/pquerna/otp/totp"
)

const (
	period       = 30
	recoveryN    = 10
	recoveryLen  = 10
	recoveryAbc  = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	qrSize       = 256
	totpCodeSize = 6
)

// NewSecret generates a TOTP secret, its otpauth URL and a QR code PNG.
func NewSecret(issuer, account string) (secret, otpauthURL string, qrPNG []byte, err error) {
	key, err := ptotp.Generate(ptotp.GenerateOpts{
		Issuer:      issuer,
		AccountName: account,
		Period:      period,
		Digits:      otp.DigitsSix,
		Algorithm:   otp.AlgorithmSHA1,
	})
	if err != nil {
		return "", "", nil, err
	}
	img, err := key.Image(qrSize, qrSize)
	if err != nil {
		return "", "", nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", "", nil, err
	}
	return key.Secret(), key.URL(), buf.Bytes(), nil
}

// stripSpace removes every whitespace rune, so "123 456" reads as "123456".
func stripSpace(code string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, code)
}

// LooksLikeTOTP reports whether code is 6 digits once all whitespace is removed.
func LooksLikeTOTP(code string) bool {
	code = stripSpace(code)
	if len(code) != totpCodeSize {
		return false
	}
	for _, r := range code {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Verify checks code against steps now-1..now+1 and returns the matching step.
// Whitespace anywhere in code is ignored.
func Verify(secret, code string, now time.Time) (int64, bool) {
	code = stripSpace(code)
	if !LooksLikeTOTP(code) {
		return 0, false
	}
	cur := now.Unix() / period
	for step := cur - 1; step <= cur+1; step++ {
		if step < 0 {
			continue
		}
		want, err := ptotp.GenerateCodeCustom(secret, time.Unix(step*period, 0), ptotp.ValidateOpts{
			Period:    period,
			Digits:    otp.DigitsSix,
			Algorithm: otp.AlgorithmSHA1,
		})
		if err == nil && want == code {
			return step, true
		}
	}
	return 0, false
}

// NewRecoveryCodes returns display codes (XXXXX-XXXXX) and their hashes.
func NewRecoveryCodes() (display []string, hashes []string, err error) {
	max := big.NewInt(int64(len(recoveryAbc)))
	for i := 0; i < recoveryN; i++ {
		b := make([]byte, recoveryLen)
		for j := range b {
			n, err := rand.Int(rand.Reader, max)
			if err != nil {
				return nil, nil, err
			}
			b[j] = recoveryAbc[n.Int64()]
		}
		code := string(b[:5]) + "-" + string(b[5:])
		display = append(display, code)
		hashes = append(hashes, HashRecoveryCode(code))
	}
	return display, hashes, nil
}

// HashRecoveryCode normalizes (strips spaces/dashes, uppercases) and returns hex SHA-256.
func HashRecoveryCode(code string) string {
	code = strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(code))
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}
