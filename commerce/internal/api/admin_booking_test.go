package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"folio-commerce/internal/api"
	"folio-commerce/internal/db"
	"folio-commerce/internal/store"

	"github.com/labstack/echo/v4"
)

// bookingApp is a test app whose clock is the booking fixture clock.
func bookingApp(t *testing.T) (*echo.Echo, *store.Store) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	st := store.New(d)
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	return api.New(st, api.Config{Secret: secret, Now: func() time.Time { return now }}), st
}

func decode[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return v
}

type calendarJSON struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	TimeZone         string `json:"time_zone"`
	LiveAppointments int    `json:"live_appointments"`
}

func createCalendar(t *testing.T, e *echo.Echo) calendarJSON {
	t.Helper()
	rec := internal(t, e, http.MethodPost, "/internal/admin/booking/calendars",
		map[string]string{"name": "Therapist A", "time_zone": "Europe/Skopje"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	return decode[calendarJSON](t, rec.Body.Bytes())
}

func TestAdminCalendars_CRUD(t *testing.T) {
	e, _ := bookingApp(t)
	c := createCalendar(t, e)
	if c.ID == 0 || c.Name != "Therapist A" || c.TimeZone != "Europe/Skopje" {
		t.Fatalf("created %+v", c)
	}

	for _, body := range []map[string]string{
		{"name": "", "time_zone": "UTC"},
		{"name": "X", "time_zone": "Mars/Base"},
	} {
		rec := internal(t, e, http.MethodPost, "/internal/admin/booking/calendars", body)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%v: %d %s", body, rec.Code, rec.Body)
		}
	}

	path := fmt.Sprintf("/internal/admin/booking/calendars/%d", c.ID)
	rec := internal(t, e, http.MethodPut, path, map[string]string{"name": "Room 1", "time_zone": "UTC"})
	if rec.Code != 200 {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	if u := decode[calendarJSON](t, rec.Body.Bytes()); u.Name != "Room 1" || u.TimeZone != "UTC" || u.ID != c.ID {
		t.Fatalf("updated %+v", u)
	}
	if f, ok := decode[map[string]any](t, rec.Body.Bytes())["flagged"].([]any); !ok || len(f) != 0 {
		t.Fatalf("update flagged: %s", rec.Body)
	}
	if rec := internal(t, e, http.MethodPut, "/internal/admin/booking/calendars/999",
		map[string]string{"name": "X", "time_zone": "UTC"}); rec.Code != 404 {
		t.Fatalf("update missing: %d", rec.Code)
	}

	rec = internal(t, e, http.MethodGet, "/internal/admin/booking/calendars", nil)
	list := decode[[]calendarJSON](t, rec.Body.Bytes())
	if rec.Code != 200 || len(list) != 1 || list[0].Name != "Room 1" || list[0].LiveAppointments != 0 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}

	if rec := internal(t, e, http.MethodDelete, path, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := internal(t, e, http.MethodDelete, path, nil); rec.Code != 404 {
		t.Fatalf("delete again: %d", rec.Code)
	}
}

func TestAdminCalendars_DeleteInUse(t *testing.T) {
	e, st := bookingApp(t)
	c := createCalendar(t, e)
	if _, err := st.DB.Exec(`INSERT INTO appointments (calendar_id, product_id, variant_id, start_utc, end_utc,
		block_end_utc, calendar_tz, duration_min, status, created_at, updated_at)
		VALUES (?, 1, 10, '2026-12-16T16:30:00Z', '2026-12-16T17:20:00Z', '2026-12-16T17:20:00Z',
		'Europe/Skopje', 50, 'pending', '2026-12-01T09:00:00Z', '2026-12-01T09:00:00Z')`, c.ID); err != nil {
		t.Fatal(err)
	}
	rec := internal(t, e, http.MethodDelete, fmt.Sprintf("/internal/admin/booking/calendars/%d", c.ID), nil)
	if rec.Code != http.StatusConflict || decode[map[string]any](t, rec.Body.Bytes())["code"] != "calendar_in_use" {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
}

type rulesResp struct {
	Rules []struct {
		ID        int64  `json:"id"`
		Position  int    `json:"position"`
		Type      string `json:"type"`
		Priority  int    `json:"priority"`
		Available bool   `json:"available"`
		Weekday   int    `json:"weekday"`
		FromDate  string `json:"from_date"`
	} `json:"rules"`
	Flagged []int64 `json:"flagged"`
}

func TestAdminRules_PutReturnsFlagged(t *testing.T) {
	e, st := bookingApp(t)
	c := createCalendar(t, e)
	path := fmt.Sprintf("/internal/admin/booking/calendars/%d/rules", c.ID)
	shift := map[string]any{"type": "weekday_time", "weekday": 3, "from_time": "17:00", "to_time": "20:00", "available": true}
	rec := internal(t, e, http.MethodPut, path, map[string]any{"rules": []any{shift}})
	if rec.Code != 200 {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	r := decode[rulesResp](t, rec.Body.Bytes())
	// No priority in the body: the default 10.
	if len(r.Rules) != 1 || r.Rules[0].Priority != 10 || r.Rules[0].Weekday != 3 || r.Flagged == nil || len(r.Flagged) != 0 {
		t.Fatalf("put: %s", rec.Body)
	}

	res, err := st.DB.Exec(`INSERT INTO appointments (calendar_id, product_id, variant_id, start_utc, end_utc,
		block_end_utc, calendar_tz, duration_min, status, created_at, updated_at)
		VALUES (?, 1, 10, '2026-12-16T16:30:00Z', '2026-12-16T17:20:00Z', '2026-12-16T17:20:00Z',
		'Europe/Skopje', 50, 'confirmed', '2026-12-01T09:00:00Z', '2026-12-01T09:00:00Z')`, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	apt, _ := res.LastInsertId()

	closure := map[string]any{"type": "date_range", "from_date": "2026-12-16", "to_date": "2026-12-16",
		"priority": 0, "available": false}
	rec = internal(t, e, http.MethodPut, path, map[string]any{"rules": []any{shift, closure}})
	if rec.Code != 200 {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	r = decode[rulesResp](t, rec.Body.Bytes())
	// An explicit 0 priority is kept.
	if len(r.Rules) != 2 || r.Rules[1].Priority != 0 || r.Rules[1].Position != 1 || len(r.Flagged) != 1 || r.Flagged[0] != apt {
		t.Fatalf("put: %s", rec.Body)
	}

	rec = internal(t, e, http.MethodGet, path, nil)
	if g := decode[rulesResp](t, rec.Body.Bytes()); rec.Code != 200 || len(g.Rules) != 2 || g.Rules[1].FromDate != "2026-12-16" {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	if rec := internal(t, e, http.MethodGet, "/internal/admin/booking/calendars/999/rules", nil); rec.Code != 404 {
		t.Fatalf("get missing: %d", rec.Code)
	}
}

func TestAdminRules_InvalidRule422(t *testing.T) {
	e, _ := bookingApp(t)
	c := createCalendar(t, e)
	path := fmt.Sprintf("/internal/admin/booking/calendars/%d/rules", c.ID)
	rec := internal(t, e, http.MethodPut, path, map[string]any{"rules": []any{
		map[string]any{"type": "weekday_time", "weekday": 3, "from_time": "17:00", "to_time": "20:00", "available": true},
		map[string]any{"type": "weekday_time", "weekday": 3, "from_time": "17:00", "to_time": "16:00", "available": true},
	}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	body := decode[map[string]any](t, rec.Body.Bytes())
	if body["code"] != "invalid_rule" || body["index"] != float64(1) || body["field"] != "to_time" || body["error"] == "" {
		t.Fatalf("body %s", rec.Body)
	}
}

func TestAdminBookingSettings_RoundTrip(t *testing.T) {
	e, _ := bookingApp(t)
	rec := internal(t, e, http.MethodGet, "/internal/admin/booking/settings", nil)
	want := `{"hold_minutes":10,"unpaid_limit_hours":48,"min_notice_minutes":0,"max_advance_days":90,` +
		`"afternoon_from":"12:00","evening_from":"17:00","display_time_zone":"Europe/Skopje"}`
	if rec.Code != 200 || jsonCompact(t, rec.Body.Bytes()) != want {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}

	// A missing key keeps its current value.
	rec = internal(t, e, http.MethodPut, "/internal/admin/booking/settings",
		map[string]any{"hold_minutes": 15, "evening_from": "18:00", "display_time_zone": "UTC"})
	if rec.Code != 200 {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	want = `{"hold_minutes":15,"unpaid_limit_hours":48,"min_notice_minutes":0,"max_advance_days":90,` +
		`"afternoon_from":"12:00","evening_from":"18:00","display_time_zone":"UTC"}`
	if got := jsonCompact(t, rec.Body.Bytes()); got != want {
		t.Fatalf("put: %s", got)
	}
	rec = internal(t, e, http.MethodGet, "/internal/admin/booking/settings", nil)
	if got := jsonCompact(t, rec.Body.Bytes()); got != want {
		t.Fatalf("get after put: %s", got)
	}

	rec = internal(t, e, http.MethodPut, "/internal/admin/booking/settings", map[string]any{"evening_from": "11:00"})
	body := decode[map[string]any](t, rec.Body.Bytes())
	if rec.Code != http.StatusUnprocessableEntity || body["code"] != "invalid_field" || body["field"] != "evening_from" {
		t.Fatalf("invalid: %d %s", rec.Code, rec.Body)
	}
}

func jsonCompact(t *testing.T, b []byte) string {
	t.Helper()
	var v json.RawMessage
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestAdminCalendars_ZoneChangeReturnsFlagged(t *testing.T) {
	e, st := bookingApp(t)
	c := createCalendar(t, e)
	shift := map[string]any{"type": "weekday_time", "weekday": 3, "from_time": "17:00", "to_time": "20:00", "available": true}
	if rec := internal(t, e, http.MethodPut, fmt.Sprintf("/internal/admin/booking/calendars/%d/rules", c.ID),
		map[string]any{"rules": []any{shift}}); rec.Code != 200 {
		t.Fatalf("rules: %d %s", rec.Code, rec.Body)
	}
	// 17:30 Skopje on Wednesday 2026-12-16 is 16:30 UTC: outside the shift once the zone is UTC.
	res, err := st.DB.Exec(`INSERT INTO appointments (calendar_id, product_id, variant_id, start_utc, end_utc,
		block_end_utc, calendar_tz, duration_min, status, created_at, updated_at)
		VALUES (?, 1, 10, '2026-12-16T16:30:00Z', '2026-12-16T17:20:00Z', '2026-12-16T17:20:00Z',
		'Europe/Skopje', 50, 'confirmed', '2026-12-01T09:00:00Z', '2026-12-01T09:00:00Z')`, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	apt, _ := res.LastInsertId()
	rec := internal(t, e, http.MethodPut, fmt.Sprintf("/internal/admin/booking/calendars/%d", c.ID),
		map[string]string{"name": "Therapist A", "time_zone": "UTC"})
	body := decode[map[string]any](t, rec.Body.Bytes())
	f, _ := body["flagged"].([]any)
	if rec.Code != 200 || body["time_zone"] != "UTC" || len(f) != 1 || f[0] != float64(apt) {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
}
