// Package changes holds the shared vocabulary of change sets: entity types,
// references and state hashing.
package changes

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// EntityType names a kind of entity a change set can snapshot.
type EntityType string

const (
	Page            EntityType = "page"
	Article         EntityType = "article"
	Setting         EntityType = "setting"
	Product         EntityType = "product"
	Category        EntityType = "category"
	Staff           EntityType = "staff"
	Media           EntityType = "media"
	Calendar        EntityType = "calendar"
	CalendarRules   EntityType = "calendar_rules"
	BookingSettings EntityType = "booking_settings"
)

// Ref points at one entity.
type Ref struct {
	Type EntityType
	Key  string
}

// Hash returns "absent" for a missing entity, otherwise the hex SHA-256 of
// the state's canonical JSON (decoded and re-marshalled, so object keys are
// sorted and whitespace dropped). State that is not JSON is hashed as is.
func Hash(state []byte, exists bool) string {
	if !exists {
		return "absent"
	}
	b := state
	dec := json.NewDecoder(bytes.NewReader(state))
	dec.UseNumber() // keep number literals exact
	var v any
	if err := dec.Decode(&v); err == nil && !dec.More() {
		if canon, err := json.Marshal(v); err == nil {
			b = canon
		}
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// NewSetID returns a fresh change-set ID, "cs_<16 hex>".
func NewSetID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("changes: crypto/rand: " + err.Error())
	}
	return "cs_" + hex.EncodeToString(b[:])
}
