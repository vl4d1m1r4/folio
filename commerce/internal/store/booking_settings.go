package store

import (
	"context"
	"fmt"
	"strconv"

	"folio-commerce/internal/booking"
)

// BookingSettings are the shop-wide appointment settings, stored as
// booking_* keys in the settings table.
type BookingSettings struct {
	HoldMinutes      int    `json:"hold_minutes"`
	UnpaidLimitHours int    `json:"unpaid_limit_hours"`
	MinNoticeMinutes int    `json:"min_notice_minutes"`
	MaxAdvanceDays   int    `json:"max_advance_days"`
	AfternoonFrom    string `json:"afternoon_from"` // "HH:MM"
	EveningFrom      string `json:"evening_from"`   // "HH:MM", later than AfternoonFrom
	DisplayTimeZone  string `json:"display_time_zone"`
}

// FieldError names the invalid field of a settings write.
type FieldError struct{ Field string }

func (e *FieldError) Error() string { return "invalid " + e.Field }

var defaultBookingSettings = BookingSettings{
	HoldMinutes: 10, UnpaidLimitHours: 48, MinNoticeMinutes: 0, MaxAdvanceDays: 90,
	AfternoonFrom: "12:00", EveningFrom: "17:00", DisplayTimeZone: "Europe/Skopje",
}

// Bounds of the numeric booking settings, inclusive.
const (
	maxHoldMinutes      = 24 * 60
	maxUnpaidLimitHours = 365 * 24
	maxMinNoticeMinutes = 365 * 24 * 60
	maxAdvanceDays      = 3650
)

// Dayparts converts the daypart boundaries to minutes after midnight. Values
// are validated on write; an unreadable one counts as 0.
func (b BookingSettings) Dayparts() booking.Dayparts {
	a, _ := parseHHMM(b.AfternoonFrom)
	e, _ := parseHHMM(b.EveningFrom)
	return booking.Dayparts{AfternoonFrom: a, EveningFrom: e}
}

// parseHHMM parses a canonical "HH:MM" (00:00–23:59) into minutes.
func parseHHMM(s string) (int, bool) {
	if len(s) != 5 || s[2] != ':' {
		return 0, false
	}
	h, err1 := strconv.Atoi(s[:2])
	m, err2 := strconv.Atoi(s[3:])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 || fmt.Sprintf("%02d:%02d", h, m) != s {
		return 0, false
	}
	return h*60 + m, true
}

// validate returns the first invalid field, or "".
func (b BookingSettings) validate() string {
	switch {
	case b.HoldMinutes < 1 || b.HoldMinutes > maxHoldMinutes:
		return "hold_minutes"
	case b.UnpaidLimitHours < 1 || b.UnpaidLimitHours > maxUnpaidLimitHours:
		return "unpaid_limit_hours"
	case b.MinNoticeMinutes < 0 || b.MinNoticeMinutes > maxMinNoticeMinutes:
		return "min_notice_minutes"
	case b.MaxAdvanceDays < 1 || b.MaxAdvanceDays > maxAdvanceDays:
		return "max_advance_days"
	}
	a, ok := parseHHMM(b.AfternoonFrom)
	if !ok {
		return "afternoon_from"
	}
	if e, ok := parseHHMM(b.EveningFrom); !ok || e <= a {
		return "evening_from"
	}
	if _, err := loadZone(b.DisplayTimeZone); err != nil {
		return "display_time_zone"
	}
	return ""
}

// BookingSettings reads the booking settings; a missing or unreadable key
// falls back to its default.
func (s *Store) BookingSettings(ctx context.Context) (BookingSettings, error) {
	return readBookingSettings(ctx, s.DB)
}

func readBookingSettings(ctx context.Context, q rowsQueryer) (BookingSettings, error) {
	out := defaultBookingSettings
	rows, err := q.QueryContext(ctx, `SELECT key, value FROM settings WHERE key LIKE 'booking\_%' ESCAPE '\'`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return out, err
		}
		n, nErr := strconv.Atoi(v)
		switch k {
		case "booking_hold_minutes":
			if nErr == nil {
				out.HoldMinutes = n
			}
		case "booking_unpaid_limit_hours":
			if nErr == nil {
				out.UnpaidLimitHours = n
			}
		case "booking_min_notice_minutes":
			if nErr == nil {
				out.MinNoticeMinutes = n
			}
		case "booking_max_advance_days":
			if nErr == nil {
				out.MaxAdvanceDays = n
			}
		case "booking_afternoon_from":
			if _, ok := parseHHMM(v); ok {
				out.AfternoonFrom = v
			}
		case "booking_evening_from":
			if _, ok := parseHHMM(v); ok {
				out.EveningFrom = v
			}
		case "booking_display_time_zone":
			if _, err := loadZone(v); err == nil {
				out.DisplayTimeZone = v
			}
		}
	}
	return out, rows.Err()
}

// UpdateBookingSettings validates and writes every booking setting; an
// invalid value is a *FieldError and changes nothing.
func (s *Store) UpdateBookingSettings(ctx context.Context, b BookingSettings) (BookingSettings, error) {
	if f := b.validate(); f != "" {
		return BookingSettings{}, &FieldError{Field: f}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return BookingSettings{}, err
	}
	defer tx.Rollback()
	for k, v := range map[string]string{
		"booking_hold_minutes":       strconv.Itoa(b.HoldMinutes),
		"booking_unpaid_limit_hours": strconv.Itoa(b.UnpaidLimitHours),
		"booking_min_notice_minutes": strconv.Itoa(b.MinNoticeMinutes),
		"booking_max_advance_days":   strconv.Itoa(b.MaxAdvanceDays),
		"booking_afternoon_from":     b.AfternoonFrom,
		"booking_evening_from":       b.EveningFrom,
		"booking_display_time_zone":  b.DisplayTimeZone,
	} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
			return BookingSettings{}, err
		}
	}
	out, err := readBookingSettings(ctx, tx)
	if err != nil {
		return BookingSettings{}, err
	}
	return out, tx.Commit()
}
