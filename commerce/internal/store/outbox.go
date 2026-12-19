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
	// PreviousStatus is the status before a change; null for order.created.
	PreviousStatus *string `json:"previous_status"`
	// Reason says why a change happened when the system made it ("unpaid":
	// cancelled for non-payment); empty otherwise.
	Reason string `json:"reason,omitempty"`
	Order  Order  `json:"order"`
	// Appointment is the appointment an appointment.* event is about (its
	// order is Order); nil on order events.
	Appointment *OrderAppointment `json:"appointment,omitempty"`
}

// EnqueueEvent writes an outbox row for the order inside tx, due at once.
// The payload carries the admin order as it is at enqueue time; an empty
// previousStatus is sent as null.
func EnqueueEvent(ctx context.Context, tx *sql.Tx, typ string, order Order, previousStatus string, at time.Time) error {
	return enqueueEventReason(ctx, tx, typ, order, previousStatus, "", at)
}

// enqueueEventReason is EnqueueEvent with the event's Reason.
func enqueueEventReason(ctx context.Context, tx *sql.Tx, typ string, order Order, previousStatus, reason string,
	at time.Time) error {
	ev := Event{Type: typ, Reason: reason, Order: order}
	if previousStatus != "" {
		ev.PreviousStatus = &previousStatus
	}
	return enqueue(ctx, tx, ev, at)
}

// enqueueAppointmentEvent writes an appointment.* outbox row for an
// appointment of the order.
func enqueueAppointmentEvent(ctx context.Context, tx *sql.Tx, typ string, order Order, a OrderAppointment, at time.Time) error {
	return enqueue(ctx, tx, Event{Type: typ, Order: order, Appointment: &a}, at)
}

// enqueue gives ev its id and time and writes it to the outbox, due at once.
func enqueue(ctx context.Context, tx *sql.Tx, ev Event, at time.Time) error {
	id, err := newUUID()
	if err != nil {
		return err
	}
	ts := at.UTC().Format(time.RFC3339)
	typ := ev.Type
	ev.ID, ev.CreatedAt = id, ts
	payload, err := json.Marshal(ev)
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

// MaxDeliveryAttempts is how many failed deliveries an outbox row gets before
// the worker gives up on it.
const MaxDeliveryAttempts = 20

// OutboxRow is an undelivered event.
type OutboxRow struct {
	ID       string
	Payload  []byte
	Attempts int
}

// DueEvents returns up to limit undelivered rows due at or before at that
// have attempts left, oldest first.
func (s *Store) DueEvents(ctx context.Context, at time.Time, limit int) ([]OutboxRow, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, payload, attempts FROM outbox
		WHERE delivered_at IS NULL AND attempts < ? AND next_attempt_at <= ?
		ORDER BY created_at, rowid LIMIT ?`, MaxDeliveryAttempts, at.UTC().Format(time.RFC3339), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OutboxRow
	for rows.Next() {
		var r OutboxRow
		var payload string
		if err := rows.Scan(&r.ID, &payload, &r.Attempts); err != nil {
			return nil, err
		}
		r.Payload = []byte(payload)
		out = append(out, r)
	}
	return out, rows.Err()
}

// MarkDelivered records a successful delivery.
func (s *Store) MarkDelivered(ctx context.Context, id string, at time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE outbox SET delivered_at = ?, last_error = '' WHERE id = ?`,
		at.UTC().Format(time.RFC3339), id)
	return err
}

// MarkFailed records a failed delivery: the new attempt count, when to try
// next and why it failed.
func (s *Store) MarkFailed(ctx context.Context, id string, attempts int, next time.Time, reason string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE outbox SET attempts = ?, next_attempt_at = ?, last_error = ? WHERE id = ?`,
		attempts, next.UTC().Format(time.RFC3339), reason, id)
	return err
}
