package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"folio-commerce/internal/booking"
)

var (
	// ErrInvalidTimeZone means a time zone that is not a loadable IANA name.
	ErrInvalidTimeZone = errors.New("invalid time zone")
	// ErrCalendarInUse means the calendar still has appointments.
	ErrCalendarInUse = errors.New("calendar has appointments")
)

// Calendar is a bookable schedule; its rules are wall-clock values in TimeZone.
type Calendar struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	TimeZone         string `json:"time_zone"`
	LiveAppointments int    `json:"live_appointments"`
}

// Appointment statuses.
const (
	AptHeld      = "held"
	AptPending   = "pending"
	AptConfirmed = "confirmed"
	AptCompleted = "completed"
	AptCancelled = "cancelled"
	AptExpired   = "expired"
)

// liveStatuses is the SQL list of statuses that still hold time.
const liveStatuses = `('held', 'pending', 'confirmed')`

// ReviewScheduleChanged marks an appointment a rule change left outside open time.
const ReviewScheduleChanged = "schedule_changed"

// maxRuleTitle caps a rule's private title, in characters.
const maxRuleTitle = 200

// RuleError is an invalid rule: its index in the submitted list and the field.
type RuleError struct {
	Index int
	Field string
}

func (e *RuleError) Error() string {
	return fmt.Sprintf("rule %d: invalid %s", e.Index, e.Field)
}

// loadZone loads an IANA zone, refusing "" and "Local" (which time.LoadLocation
// accepts as UTC and the host zone).
func loadZone(tz string) (*time.Location, error) {
	if tz == "" || tz == "Local" {
		return nil, ErrInvalidTimeZone
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, ErrInvalidTimeZone
	}
	return loc, nil
}

const calendarCols = `c.id, c.name, c.time_zone,
	(SELECT COUNT(*) FROM appointments a WHERE a.calendar_id = c.id AND a.status IN ` + liveStatuses + `)`

func scanCalendar(sc interface{ Scan(...any) error }) (Calendar, error) {
	var c Calendar
	err := sc.Scan(&c.ID, &c.Name, &c.TimeZone, &c.LiveAppointments)
	return c, err
}

// ListCalendars returns every calendar by id, each with its count of live
// (held, pending or confirmed) appointments.
func (s *Store) ListCalendars(ctx context.Context) ([]Calendar, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+calendarCols+` FROM calendars c ORDER BY c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Calendar{}
	for rows.Next() {
		c, err := scanCalendar(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) calendar(ctx context.Context, q queryer, id int64) (Calendar, error) {
	c, err := scanCalendar(q.QueryRowContext(ctx, `SELECT `+calendarCols+` FROM calendars c WHERE c.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Calendar{}, ErrNotFound
	}
	return c, err
}

// CreateCalendar inserts a calendar, or returns ErrInvalidTimeZone.
func (s *Store) CreateCalendar(ctx context.Context, name, tz string) (Calendar, error) {
	if _, err := loadZone(tz); err != nil {
		return Calendar{}, err
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO calendars (name, time_zone, created_at) VALUES (?, ?, ?)`,
		name, tz, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return Calendar{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Calendar{}, err
	}
	return s.calendar(ctx, s.DB, id)
}

// UpdateCalendar renames the calendar and sets its zone, or returns
// ErrNotFound or ErrInvalidTimeZone. A zone change moves every rule's wall
// clock, so the calendar's live appointments starting after at are rechecked
// and flagged like after a rule change; their ids are returned (never nil).
func (s *Store) UpdateCalendar(ctx context.Context, id int64, name, tz string, at time.Time) (Calendar, []int64, error) {
	loc, err := loadZone(tz)
	if err != nil {
		return Calendar{}, nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Calendar{}, nil, err
	}
	defer tx.Rollback()
	var old string
	err = tx.QueryRowContext(ctx, `SELECT time_zone FROM calendars WHERE id = ?`, id).Scan(&old)
	if errors.Is(err, sql.ErrNoRows) {
		return Calendar{}, nil, ErrNotFound
	}
	if err != nil {
		return Calendar{}, nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE calendars SET name = ?, time_zone = ? WHERE id = ?`, name, tz, id); err != nil {
		return Calendar{}, nil, err
	}
	flagged := []int64{}
	if old != tz {
		rules, err := readRules(ctx, tx, id)
		if err != nil {
			return Calendar{}, nil, err
		}
		if flagged, err = flagUnfit(ctx, tx, id, rules, loc, at); err != nil {
			return Calendar{}, nil, err
		}
	}
	c, err := s.calendar(ctx, tx, id)
	if err != nil {
		return Calendar{}, nil, err
	}
	return c, flagged, tx.Commit()
}

// DeleteCalendar removes the calendar and its rules, or returns ErrNotFound,
// or ErrCalendarInUse while any appointment references it: live ones hold
// time, and past ones are the record behind orders.
func (s *Store) DeleteCalendar(ctx context.Context, id int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM appointments WHERE calendar_id = ?`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		if _, err := s.calendar(ctx, tx, id); err != nil {
			return err
		}
		return ErrCalendarInUse
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM calendars WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// CalendarRules returns the calendar's rules by position, or ErrNotFound.
func (s *Store) CalendarRules(ctx context.Context, calendarID int64) ([]booking.Rule, error) {
	if _, err := s.calendar(ctx, s.DB, calendarID); err != nil {
		return nil, err
	}
	return readRules(ctx, s.DB, calendarID)
}

func readRules(ctx context.Context, q rowsQueryer, calendarID int64) ([]booking.Rule, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, position, type, title, priority, available,
		from_date, to_date, from_datetime, to_datetime, from_time, to_time,
		from_month, to_month, from_week, to_week, from_weekday, to_weekday, weekday
		FROM calendar_rules WHERE calendar_id = ? ORDER BY position, id`, calendarID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []booking.Rule{}
	for rows.Next() {
		var r booking.Rule
		var typ string
		var fd, td, fdt, tdt, ft, tt sql.NullString
		var fm, tm, fw, tw, fwd, twd, wd sql.NullInt64
		if err := rows.Scan(&r.ID, &r.Position, &typ, &r.Title, &r.Priority, &r.Available,
			&fd, &td, &fdt, &tdt, &ft, &tt, &fm, &tm, &fw, &tw, &fwd, &twd, &wd); err != nil {
			return nil, err
		}
		r.Type = booking.RuleType(typ)
		r.FromDate, r.ToDate, r.FromDateTime, r.ToDateTime, r.FromTime, r.ToTime =
			fd.String, td.String, fdt.String, tdt.String, ft.String, tt.String
		r.FromMonth, r.ToMonth, r.FromWeek, r.ToWeek = int(fm.Int64), int(tm.Int64), int(fw.Int64), int(tw.Int64)
		r.FromWeekday, r.ToWeekday, r.Weekday = int(fwd.Int64), int(twd.Int64), int(wd.Int64)
		out = append(out, r)
	}
	return out, rows.Err()
}

// nullStr and nullInt store unused rule fields as NULL.
func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullInt(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

// ReplaceRules replaces the calendar's whole rule list (positions = slice
// order) and flags every live appointment starting after at that no longer
// fits an open window, returning their ids. An invalid rule is a *RuleError
// and changes nothing; a missing calendar is ErrNotFound.
func (s *Store) ReplaceRules(ctx context.Context, calendarID int64, rules []booking.Rule, at time.Time) ([]int64, error) {
	for i, r := range rules {
		if f := booking.ValidateRule(r); f != "" {
			return nil, &RuleError{Index: i, Field: f}
		}
		if utf8.RuneCountInString(r.Title) > maxRuleTitle {
			return nil, &RuleError{Index: i, Field: "title"}
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var tz string
	err = tx.QueryRowContext(ctx, `SELECT time_zone FROM calendars WHERE id = ?`, calendarID).Scan(&tz)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	loc, err := loadZone(tz)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM calendar_rules WHERE calendar_id = ?`, calendarID); err != nil {
		return nil, err
	}
	saved := make([]booking.Rule, len(rules))
	for i, r := range rules {
		res, err := tx.ExecContext(ctx, `INSERT INTO calendar_rules (calendar_id, position, type, title, priority,
			available, from_date, to_date, from_datetime, to_datetime, from_time, to_time,
			from_month, to_month, from_week, to_week, from_weekday, to_weekday, weekday)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			calendarID, i, string(r.Type), r.Title, r.Priority, r.Available,
			nullStr(r.FromDate), nullStr(r.ToDate), nullStr(r.FromDateTime), nullStr(r.ToDateTime),
			nullStr(r.FromTime), nullStr(r.ToTime), nullInt(r.FromMonth), nullInt(r.ToMonth),
			nullInt(r.FromWeek), nullInt(r.ToWeek), nullInt(r.FromWeekday), nullInt(r.ToWeekday), nullInt(r.Weekday))
		if err != nil {
			return nil, err
		}
		r.Position = i
		if r.ID, err = res.LastInsertId(); err != nil {
			return nil, err
		}
		saved[i] = r
	}
	flagged, err := flagUnfit(ctx, tx, calendarID, saved, loc, at)
	if err != nil {
		return nil, err
	}
	return flagged, tx.Commit()
}

// flagUnfit marks every live appointment of the calendar that starts after at
// and no longer lies inside one open window of rules as schedule_changed
// (keeping an earlier review reason), and returns their ids. Status, time and
// the start grid are left alone: an admin-placed time stays valid.
func flagUnfit(ctx context.Context, tx *sql.Tx, calendarID int64, rules []booking.Rule, loc *time.Location, at time.Time) ([]int64, error) {
	now := at.UTC().Format(time.RFC3339)
	rows, err := tx.QueryContext(ctx, `SELECT id, start_utc, end_utc FROM appointments
		WHERE calendar_id = ? AND status IN `+liveStatuses+` AND start_utc > ? ORDER BY start_utc, id`,
		calendarID, now)
	if err != nil {
		return nil, err
	}
	type apt struct {
		id         int64
		start, end time.Time
	}
	var apts []apt
	for rows.Next() {
		var a apt
		var s, e string
		if err := rows.Scan(&a.id, &s, &e); err != nil {
			rows.Close()
			return nil, err
		}
		if a.start, err = time.Parse(time.RFC3339, s); err == nil {
			a.end, err = time.Parse(time.RFC3339, e)
		}
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("appointment %d: %w", a.id, err)
		}
		apts = append(apts, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	flagged := []int64{}
	for _, a := range apts {
		if fitsOpenWindow(rules, loc, a.start, a.end) {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE appointments SET needs_review = ?, updated_at = ?
			WHERE id = ? AND needs_review = ''`, ReviewScheduleChanged, now, a.id); err != nil {
			return nil, err
		}
		flagged = append(flagged, a.id)
	}
	return flagged, nil
}

// fitsOpenWindow reports whether [start, end) lies inside one open window.
// Windows are resolved from the local midnight a day before start to the one
// two days after end, so clipping never cuts a window that holds it.
func fitsOpenWindow(rules []booking.Rule, loc *time.Location, start, end time.Time) bool {
	ls, le := start.In(loc), end.In(loc)
	from := time.Date(ls.Year(), ls.Month(), ls.Day()-1, 0, 0, 0, 0, loc)
	to := time.Date(le.Year(), le.Month(), le.Day()+2, 0, 0, 0, 0, loc)
	for _, w := range booking.OpenWindows(rules, loc, from, to) {
		if !w.Start.After(start) && !end.After(w.End) {
			return true
		}
	}
	return false
}
