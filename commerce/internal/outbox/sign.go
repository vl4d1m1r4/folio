// Package outbox delivers queued order events to Folio as signed webhooks.
package outbox

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
)

// Sign returns the X-Folio-Signature value for a webhook: lowercase hex
// HMAC-SHA256(secret, timestamp + "." + body). Folio's verifier is pinned by
// the same test vector.
func Sign(secret string, timestamp int64, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(strconv.FormatInt(timestamp, 10)))
	m.Write([]byte("."))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}
