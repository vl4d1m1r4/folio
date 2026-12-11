package commerce

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"time"
)

// MaxSkew is how far a webhook's X-Folio-Timestamp may be from now.
const MaxSkew = 300 * time.Second

var (
	ErrBadTimestamp = errors.New("commerce: bad or stale webhook timestamp")
	ErrBadSignature = errors.New("commerce: bad webhook signature")
)

// Sign returns the X-Folio-Signature value for a webhook: lowercase hex
// HMAC-SHA256(secret, timestamp + "." + body). Duplicated from commerce's
// outbox.Sign and pinned by the same test vector.
func Sign(secret string, timestamp int64, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(strconv.FormatInt(timestamp, 10)))
	m.Write([]byte("."))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

// Verify checks a webhook's X-Folio-Timestamp (unix seconds, at most MaxSkew
// from now) and X-Folio-Signature, comparing the signature in constant time.
func Verify(secret, timestamp, signature string, body []byte, now time.Time) error {
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return ErrBadTimestamp
	}
	if d := now.Unix() - ts; d > int64(MaxSkew/time.Second) || d < -int64(MaxSkew/time.Second) {
		return ErrBadTimestamp
	}
	if !hmac.Equal([]byte(Sign(secret, ts, body)), []byte(signature)) {
		return ErrBadSignature
	}
	return nil
}
