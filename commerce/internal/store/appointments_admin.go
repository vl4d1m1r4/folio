package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Appointment statuses.
const (
	ApptHeld      = "held"
	ApptPending   = "pending"
	ApptConfirmed = "confirmed"
	ApptCompleted = "completed"
	ApptCancelled = "cancelled"
	ApptExpired   = "expired"
)

// KnownAppointmentStatus reports whether s is an appointment status.
func KnownAppointmentStatus(s string) bool {
	switch s {
	case ApptHeld, ApptPending, ApptConfirmed, ApptCompleted, ApptCancelled, ApptExpired:
		return true
	}
	return false
}

// Appointment list sort orders.
const (
	SortStartAsc  = "start_asc"
	SortStartDesc = "start_desc"
)

// AppointmentFilter selects a page of the admin appointment list. Without a
// Status, holds (held and expired) are left out: they are carts, not
// bookings.
type AppointmentFilter struct {
	From, To              string // local dates "2006-01-02" in the display zone, inclusive; empty = open
	ProductID, CalendarID int64
	Status                string
	Review                bool   // only appointments that need review
	Sort                  string // "start_asc" (default) | "start_desc"
	Page, Limit           int
}

// AppointmentRow is one appointment of the admin list. Customer contact
// details are in AppointmentDetail only.
type AppointmentRow struct {
	ID          int64  `json:"id"`
	Status      string `json:"status"`
	NeedsReview string `json:"needs_review"`
	Source      string `json:"source"`
	// CustomerName is the order's buyer, or what the admin entered.
	CustomerName string  `json:"customer_name"`
	Guest        bool    `json:"guest"` // always true until accounts exist
	OrderID      *int64  `json:"order_id"`
	OrderNumber  *int64  `json:"order_number"`
	OrderStatus  *string `json:"order_status"`
	// PaymentState is the order's: "paid", "unpaid", "review" (paid after it
	// was cancelled) or "none" (no order).
	PaymentState string `json:"payment_state"`
	Start        string `json:"start_utc"`
	End          string `json:"end_utc"`
	CalendarTZ   string `json:"calendar_tz"`
	DurationMin  int    `json:"duration_min"`
	ProductID    int64  `json:"product_id"`
	ProductTitle string `json:"product_title"`
	CalendarID   int64  `json:"calendar_id"`
	Qty          int    `json:"qty"` // 1
}

// AppointmentDetail is one appointment with the customer's contact details,
// the internal note and the price snapshot.
type AppointmentDetail struct {
	AppointmentRow
	CustomerEmail string  `json:"customer_email"`
	CustomerPhone string  `json:"customer_phone"`
	Note          string  `json:"note"`
	BaseMinor     int64   `json:"base_minor"`
	FeeMinor      int64   `json:"fee_minor"`
	PayBy         *string `json:"pay_by"`
	CreatedAt     string  `json:"created_at"`
}

// AppointmentTransitionError is an admin action the appointment's status
// does not allow.
type AppointmentTransitionError struct{ From, Action string }

func (e *AppointmentTransitionError) Error() string {
	return fmt.Sprintf("cannot %s an appointment that is %s", e.Action, e.From)
}

// NewAppointment is an appointment the admin books ("New appointment").
type NewAppointment struct {
	ProductID, CalendarID                            int64
	Start                                            time.Time
	CustomerName, CustomerEmail, CustomerPhone, Note string
	OrderID                                          *int64 // optional link to an existing order (no order line)
}

// Order-linked rows show the order's buyer; the appointment's own customer
// fields fill in what the order lacks (and are all an admin booking has).
const appointmentSelect = `SELECT a.id, a.status, a.needs_review, a.source, a.order_id, o.number, o.status,
	o.paid_at, COALESCE(o.payment_review, 0),
	COALESCE(NULLIF(o.buyer_name, ''), a.customer_name), COALESCE(NULLIF(o.email, ''), a.customer_email),
	COALESCE(NULLIF(o.phone, ''), a.customer_phone),
	a.start_utc, a.end_utc, a.calendar_tz, a.duration_min, a.product_id, a.calendar_id,
	COALESCE(ol.title, ''), COALESCE(v.titles, ''), a.note, a.base_price_minor, a.fee_minor, a.pay_by, a.created_at
	FROM appointments a
	LEFT JOIN orders o ON o.id = a.order_id
	LEFT JOIN order_lines ol ON ol.id = a.order_line_id
	LEFT JOIN catalog_variants v ON v.variant_id = a.variant_id`

func scanAppointment(rows interface{ Scan(...any) error }) (AppointmentDetail, error) {
	var d AppointmentDetail
	var paidAt sql.NullString
	var review bool
	var lineTitle, titles string
	err := rows.Scan(&d.ID, &d.Status, &d.NeedsReview, &d.Source, &d.OrderID, &d.OrderNumber, &d.OrderStatus,
		&paidAt, &review, &d.CustomerName, &d.CustomerEmail, &d.CustomerPhone,
		&d.Start, &d.End, &d.CalendarTZ, &d.DurationMin, &d.ProductID, &d.CalendarID,
		&lineTitle, &titles, &d.Note, &d.BaseMinor, &d.FeeMinor, &d.PayBy, &d.CreatedAt)
	if err != nil {
		return d, err
	}
	d.Guest, d.Qty = true, 1
	switch {
	case d.OrderID == nil:
		d.PaymentState = "none"
	case review:
		d.PaymentState = "review"
	case paidAt.Valid:
		d.PaymentState = "paid"
	default:
		d.PaymentState = "unpaid"
	}
	d.ProductTitle = lineTitle
	if d.ProductTitle == "" && titles != "" {
		var m map[string]string
		if json.Unmarshal([]byte(titles), &m) == nil {
			d.ProductTitle = PickTitle(m, "en")
		}
	}
	return d, nil
}

func loadAppointment(ctx context.Context, q rowsQueryer, id int64) (AppointmentDetail, error) {
	d, err := scanAppointment(q.QueryRowContext(ctx, appointmentSelect+` WHERE a.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotFound
	}
	return d, err
}

// GetAppointment returns one appointment, or ErrNotFound.
func (s *Store) GetAppointment(ctx context.Context, id int64) (AppointmentDetail, error) {
	return loadAppointment(ctx, s.DB, id)
}

// ListAppointments returns a page of the appointments that match f and how
// many match in all. An invalid date, status or sort is a *FieldError.
func (s *Store) ListAppointments(ctx context.Context, f AppointmentFilter) ([]AppointmentRow, int, error) {
	var where []string
	var args []any
	if f.From != "" || f.To != "" {
		bs, err := readBookingSettings(ctx, s.DB)
		if err != nil {
			return nil, 0, err
		}
		loc, err := loadZone(bs.DisplayTimeZone)
		if err != nil {
			loc = time.UTC
		}
		for _, b := range []struct {
			field, value string
			days         int
			op           string
		}{{"from", f.From, 0, ">="}, {"to", f.To, 1, "<"}} {
			if b.value == "" {
				continue
			}
			d, err := time.ParseInLocation("2006-01-02", b.value, loc)
			if err != nil || d.Format("2006-01-02") != b.value {
				return nil, 0, &FieldError{Field: b.field}
			}
			where = append(where, "a.start_utc "+b.op+" ?")
			args = append(args, utcString(d.AddDate(0, 0, b.days)))
		}
	}
	if f.ProductID != 0 {
		where, args = append(where, "a.product_id = ?"), append(args, f.ProductID)
	}
	if f.CalendarID != 0 {
		where, args = append(where, "a.calendar_id = ?"), append(args, f.CalendarID)
	}
	switch {
	case f.Status == "":
		where = append(where, "a.status NOT IN ('held', 'expired')")
	case KnownAppointmentStatus(f.Status):
		where, args = append(where, "a.status = ?"), append(args, f.Status)
	default:
		return nil, 0, &FieldError{Field: "status"}
	}
	if f.Review {
		where = append(where, "a.needs_review != ''")
	}
	order := "a.start_utc, a.id"
	switch f.Sort {
	case "", SortStartAsc:
	case SortStartDesc:
		order = "a.start_utc DESC, a.id DESC"
	default:
		return nil, 0, &FieldError{Field: "sort"}
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM appointments a`+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	page, limit := max(f.Page, 1), f.Limit
	if limit < 1 {
		limit = 20
	}
	rows, err := s.DB.QueryContext(ctx, appointmentSelect+cond+" ORDER BY "+order+" LIMIT ? OFFSET ?",
		append(args, limit, (page-1)*limit)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []AppointmentRow{}
	for rows.Next() {
		d, err := scanAppointment(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, d.AppointmentRow)
	}
	return out, total, rows.Err()
}

// appointmentCore is what the admin actions need of an appointment.
type appointmentCore struct {
	id, productID, calendarID int64
	orderID                   *int64
	status, note              string
	durationMin               int
}

// appointmentAction runs one admin action on appointment id in a write
// transaction: it checks the status is one of allowed (nil: any), runs fn,
// enqueues event (when not "") if the appointment has an order with a buyer
// email, and returns the appointment as it is then.
func (s *Store) appointmentAction(ctx context.Context, id int64, action string, allowed []string, event string,
	at time.Time, fn func(tx *sql.Tx, a appointmentCore, ts string) error) (AppointmentDetail, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return AppointmentDetail{}, err
	}
	defer tx.Rollback()
	var a appointmentCore
	err = tx.QueryRowContext(ctx, `SELECT id, product_id, calendar_id, order_id, status, note, duration_min
		FROM appointments WHERE id = ?`, id).
		Scan(&a.id, &a.productID, &a.calendarID, &a.orderID, &a.status, &a.note, &a.durationMin)
	if errors.Is(err, sql.ErrNoRows) {
		return AppointmentDetail{}, ErrNotFound
	}
	if err != nil {
		return AppointmentDetail{}, err
	}
	if allowed != nil && !slices.Contains(allowed, a.status) {
		return AppointmentDetail{}, &AppointmentTransitionError{From: a.status, Action: action}
	}
	if err := fn(tx, a, utcString(at)); err != nil {
		return AppointmentDetail{}, err
	}
	if event != "" && a.orderID != nil {
		o, err := loadOrder(ctx, tx, `id = ?`, *a.orderID)
		if err != nil {
			return AppointmentDetail{}, err
		}
		if o.Buyer.Email != "" {
			oa, err := orderAppointment(ctx, tx, id)
			if err != nil {
				return AppointmentDetail{}, err
			}
			if err := enqueueAppointmentEvent(ctx, tx, event, o, oa, at); err != nil {
				return AppointmentDetail{}, err
			}
		}
	}
	d, err := loadAppointment(ctx, tx, id)
	if err != nil {
		return AppointmentDetail{}, err
	}
	if err := tx.Commit(); err != nil {
		return AppointmentDetail{}, err
	}
	return d, nil
}

// orderAppointment reads an appointment in its order-line shape.
func orderAppointment(ctx context.Context, q rowsQueryer, id int64) (OrderAppointment, error) {
	var a OrderAppointment
	err := q.QueryRowContext(ctx, `SELECT id, calendar_id, start_utc, end_utc, calendar_tz, buyer_tz, duration_min,
		base_price_minor, fee_minor, status, pay_by, needs_review FROM appointments WHERE id = ?`, id).
		Scan(&a.ID, &a.CalendarID, &a.Start, &a.End, &a.CalendarTZ, &a.BuyerTZ, &a.DurationMin,
			&a.BaseMinor, &a.FeeMinor, &a.Status, &a.PayBy, &a.NeedsReview)
	return a, err
}

var movableStatuses = []string{ApptPending, ApptConfirmed}

// MoveAppointment moves a pending or confirmed appointment to start on the
// same calendar, for the same product, in one write transaction. The start
// must be one the admin availability (no min notice or max advance, never
// the past) offers for its local date in the calendar's zone, leaving the
// appointment itself out of the busy time: otherwise ErrNotBookable, or
// *SlotTakenError when another live appointment is in the way; either way
// nothing changes. The end keeps the booked duration, the blocked time gets
// the product's current buffer, pay_by is kept. "appointment.moved" is
// enqueued when the appointment has an order with a buyer email.
func (s *Store) MoveAppointment(ctx context.Context, id int64, start time.Time, at time.Time) (AppointmentDetail, error) {
	start = start.UTC()
	return s.appointmentAction(ctx, id, "move", movableStatuses, "appointment.moved", at,
		func(tx *sql.Tx, a appointmentCore, ts string) error {
			t, err := resolveBookingFor(ctx, tx, a.productID, a.calendarID, at, true)
			if err != nil {
				return err
			}
			if err := checkStart(ctx, tx, t, a.productID, a.calendarID, start, t.calLoc, at, a.id, true); err != nil {
				return err
			}
			end := start.Add(time.Duration(a.durationMin) * time.Minute)
			blockEnd := end.Add(time.Duration(t.booking.BufferAfterMin) * time.Minute)
			// The grid check used the product's current duration; the booked
			// one may be longer.
			busy, err := busyIntervals(ctx, tx, a.calendarID, start, blockEnd, at, a.id)
			if err != nil {
				return err
			}
			if len(busy) > 0 {
				return &SlotTakenError{}
			}
			_, err = tx.ExecContext(ctx, `UPDATE appointments SET start_utc = ?, end_utc = ?, block_end_utc = ?,
				updated_at = ? WHERE id = ?`, utcString(start), utcString(end), utcString(blockEnd), ts, a.id)
			return err
		})
}

// CancelAppointment cancels a pending or confirmed appointment, which frees
// its time; a non-empty note is added to the appointment's note. The order
// is never changed (refunds happen outside the platform).
// "appointment.cancelled" is enqueued when it has an order with a buyer
// email.
func (s *Store) CancelAppointment(ctx context.Context, id int64, note string, at time.Time) (AppointmentDetail, error) {
	note = strings.TrimSpace(note)
	return s.appointmentAction(ctx, id, "cancel", movableStatuses, "appointment.cancelled", at,
		func(tx *sql.Tx, a appointmentCore, ts string) error {
			n := a.note
			if note != "" {
				if n != "" {
					n += "\n"
				}
				n += note
			}
			_, err := tx.ExecContext(ctx, `UPDATE appointments SET status = 'cancelled', note = ?, updated_at = ?
				WHERE id = ?`, n, ts, a.id)
			return err
		})
}

// CompleteAppointment marks a pending or confirmed appointment completed,
// whatever its order's status or payment.
func (s *Store) CompleteAppointment(ctx context.Context, id int64, at time.Time) (AppointmentDetail, error) {
	return s.appointmentAction(ctx, id, "complete", movableStatuses, "", at,
		func(tx *sql.Tx, a appointmentCore, ts string) error {
			_, err := tx.ExecContext(ctx, `UPDATE appointments SET status = 'completed', updated_at = ? WHERE id = ?`, ts, a.id)
			return err
		})
}

// SetAppointmentNote replaces the internal note of an appointment in any
// status.
func (s *Store) SetAppointmentNote(ctx context.Context, id int64, note string, at time.Time) (AppointmentDetail, error) {
	return s.appointmentAction(ctx, id, "note", nil, "", at,
		func(tx *sql.Tx, a appointmentCore, ts string) error {
			_, err := tx.ExecContext(ctx, `UPDATE appointments SET note = ?, updated_at = ? WHERE id = ?`, note, ts, a.id)
			return err
		})
}

// ClearReview clears an appointment's needs_review flag, in any status.
func (s *Store) ClearReview(ctx context.Context, id int64, at time.Time) (AppointmentDetail, error) {
	return s.appointmentAction(ctx, id, "clear the review of", nil, "", at,
		func(tx *sql.Tx, a appointmentCore, ts string) error {
			_, err := tx.ExecContext(ctx, `UPDATE appointments SET needs_review = '', updated_at = ? WHERE id = ?`, ts, a.id)
			return err
		})
}

// CreateAppointment books a free start for the admin, in one write
// transaction, as a confirmed appointment with source "admin". The product
// must be linked to the calendar (an inactive link will do) and have a
// sellable variant, else ErrNotBookable; the start must be one the admin
// availability offers for its local date in the calendar's zone, else
// ErrNotBookable or *SlotTakenError. The price is the current catalog's.
// A blank customer name or an unknown OrderID is a *FieldError. No order
// line is written and no event is enqueued.
func (s *Store) CreateAppointment(ctx context.Context, in NewAppointment, at time.Time) (AppointmentDetail, error) {
	in.CustomerName = strings.TrimSpace(in.CustomerName)
	if in.CustomerName == "" {
		return AppointmentDetail{}, &FieldError{Field: "customer_name"}
	}
	start := in.Start.UTC()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return AppointmentDetail{}, err
	}
	defer tx.Rollback()
	if in.OrderID != nil {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM orders WHERE id = ?`, *in.OrderID).Scan(&n); err != nil {
			return AppointmentDetail{}, err
		}
		if n == 0 {
			return AppointmentDetail{}, &FieldError{Field: "order_id"}
		}
	}
	t, err := resolveBookingFor(ctx, tx, in.ProductID, in.CalendarID, at, true)
	if err != nil {
		return AppointmentDetail{}, err
	}
	if err := checkStart(ctx, tx, t, in.ProductID, in.CalendarID, start, t.calLoc, at, 0, true); err != nil {
		return AppointmentDetail{}, err
	}
	end := start.Add(time.Duration(t.booking.DurationMin) * time.Minute)
	blockEnd := end.Add(time.Duration(t.booking.BufferAfterMin) * time.Minute)
	ts := utcString(at)
	res, err := tx.ExecContext(ctx, `INSERT INTO appointments (calendar_id, product_id, variant_id,
		start_utc, end_utc, block_end_utc, calendar_tz, duration_min, base_price_minor, fee_minor,
		status, source, order_id, customer_name, customer_email, customer_phone, note, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'confirmed', 'admin', ?, ?, ?, ?, ?, ?, ?)`,
		in.CalendarID, in.ProductID, t.quote.VariantID, utcString(start), utcString(end), utcString(blockEnd),
		t.calLoc.String(), t.booking.DurationMin, t.quote.BaseMinor, t.quote.FeeMinor, in.OrderID,
		in.CustomerName, strings.TrimSpace(in.CustomerEmail), strings.TrimSpace(in.CustomerPhone), in.Note, ts, ts)
	if err != nil {
		return AppointmentDetail{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return AppointmentDetail{}, err
	}
	d, err := loadAppointment(ctx, tx, id)
	if err != nil {
		return AppointmentDetail{}, err
	}
	if err := tx.Commit(); err != nil {
		return AppointmentDetail{}, err
	}
	return d, nil
}
