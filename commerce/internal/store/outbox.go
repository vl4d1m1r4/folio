package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// Event is an outbox payload, delivered to Folio as the webhook body.
type Event struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	CreatedAt string `json:"created_at"`
	Order     Order  `json:"order"`
}

// EnqueueEvent writes an outbox row for the order inside tx, due at once.
// The payload carries the admin order as it is at enqueue time.
func EnqueueEvent(ctx context.Context, tx *sql.Tx, typ string, order Order, at time.Time) error {
	id, err := newUUID()
	if err != nil {
		return err
	}
	ts := at.UTC().Format(time.RFC3339)
	payload, err := json.Marshal(Event{ID: id, Type: typ, CreatedAt: ts, Order: order})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO outbox (id, type, payload, created_at, next_attempt_at)
		VALUES (?, ?, ?, ?, ?)`, id, typ, string(payload), ts, ts)
	return err
}

// newUUID returns a random (version 4) UUID.
func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
