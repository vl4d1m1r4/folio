package commerce

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
)

// The booking client reaches commerce only through the eight routes of
// commerce/internal/api/admin_booking.go. bookingRoutes is the allowlist every
// booking call is checked against, so no booking method can reach orders,
// appointments or anything else, whatever path it builds.
var bookingRoutes = []struct {
	method string
	path   *regexp.Regexp
}{
	{http.MethodGet, regexp.MustCompile(`^/internal/admin/booking/calendars$`)},
	{http.MethodPost, regexp.MustCompile(`^/internal/admin/booking/calendars$`)},
	{http.MethodPut, regexp.MustCompile(`^/internal/admin/booking/calendars/[1-9][0-9]*$`)},
	{http.MethodDelete, regexp.MustCompile(`^/internal/admin/booking/calendars/[1-9][0-9]*$`)},
	{http.MethodGet, regexp.MustCompile(`^/internal/admin/booking/calendars/[1-9][0-9]*/rules$`)},
	{http.MethodPut, regexp.MustCompile(`^/internal/admin/booking/calendars/[1-9][0-9]*/rules$`)},
	{http.MethodGet, regexp.MustCompile(`^/internal/admin/booking/settings$`)},
	{http.MethodPut, regexp.MustCompile(`^/internal/admin/booking/settings$`)},
}

func bookingAllowed(method, path string) bool {
	for _, r := range bookingRoutes {
		if r.method == method && r.path.MatchString(path) {
			return true
		}
	}
	return false
}

// booking sends one allowlisted booking request.
func (c *Client) booking(ctx context.Context, method, path string, body, out any) error {
	if !bookingAllowed(method, path) {
		return fmt.Errorf("commerce: %s %s is not an allowed booking route", method, path)
	}
	return c.doJSON(ctx, method, path, body, out)
}

const calendarsPath = "/internal/admin/booking/calendars"

func calendarPath(id int64) string { return calendarsPath + "/" + strconv.FormatInt(id, 10) }

// Calendar is a commerce booking calendar. LiveAppointments counts its
// appointments that are not cancelled.
type Calendar struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	TimeZone         string `json:"time_zone"`
	LiveAppointments int    `json:"live_appointments"`
}

type calendarBody struct {
	Name     string `json:"name"`
	TimeZone string `json:"time_zone"`
}

// ListCalendars returns every calendar.
func (c *Client) ListCalendars(ctx context.Context) ([]Calendar, error) {
	var out []Calendar
	if err := c.booking(ctx, http.MethodGet, calendarsPath, nil, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []Calendar{}
	}
	return out, nil
}

// CreateCalendar creates a calendar.
func (c *Client) CreateCalendar(ctx context.Context, name, tz string) (Calendar, error) {
	var out Calendar
	err := c.booking(ctx, http.MethodPost, calendarsPath, calendarBody{name, tz}, &out)
	return out, err
}

// UpdateCalendar renames a calendar or changes its zone. flagged lists the
// appointments a zone change left outside open time.
func (c *Client) UpdateCalendar(ctx context.Context, id int64, name, tz string) (Calendar, []int64, error) {
	var out struct {
		Calendar
		Flagged []int64 `json:"flagged"`
	}
	if err := c.booking(ctx, http.MethodPut, calendarPath(id), calendarBody{name, tz}, &out); err != nil {
		return Calendar{}, nil, err
	}
	return out.Calendar, nonNilIDs(out.Flagged), nil
}

// DeleteCalendar deletes a calendar; commerce answers 409 calendar_in_use
// while appointments reference it.
func (c *Client) DeleteCalendar(ctx context.Context, id int64) error {
	return c.booking(ctx, http.MethodDelete, calendarPath(id), nil, nil)
}

type rulesBody struct {
	Rules   json.RawMessage `json:"rules"`
	Flagged []int64         `json:"flagged,omitempty"`
}

// GetRules returns a calendar's rules array.
func (c *Client) GetRules(ctx context.Context, id int64) (json.RawMessage, error) {
	var out rulesBody
	if err := c.booking(ctx, http.MethodGet, calendarPath(id)+"/rules", nil, &out); err != nil {
		return nil, err
	}
	return nonNilArray(out.Rules), nil
}

// PutRules replaces a calendar's rules (list order is the order) and returns
// the saved rules and the appointments now outside open time.
func (c *Client) PutRules(ctx context.Context, id int64, rules json.RawMessage) (json.RawMessage, []int64, error) {
	var out rulesBody
	if err := c.booking(ctx, http.MethodPut, calendarPath(id)+"/rules", rulesBody{Rules: nonNilArray(rules)}, &out); err != nil {
		return nil, nil, err
	}
	return nonNilArray(out.Rules), nonNilIDs(out.Flagged), nil
}

const bookingSettingsPath = "/internal/admin/booking/settings"

// GetBookingSettings returns the booking settings object.
func (c *Client) GetBookingSettings(ctx context.Context) (json.RawMessage, error) {
	var out json.RawMessage
	err := c.booking(ctx, http.MethodGet, bookingSettingsPath, nil, &out)
	return out, err
}

// PutBookingSettings saves booking settings (a missing key keeps its value)
// and returns the stored object.
func (c *Client) PutBookingSettings(ctx context.Context, v json.RawMessage) (json.RawMessage, error) {
	var out json.RawMessage
	err := c.booking(ctx, http.MethodPut, bookingSettingsPath, v, &out)
	return out, err
}

func nonNilArray(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage(`[]`)
	}
	return raw
}

func nonNilIDs(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}
