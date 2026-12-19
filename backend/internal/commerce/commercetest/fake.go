// Package commercetest is an in-memory fake of commerce's eight
// /internal/admin/booking/* routes for tests. It records every request
// (including ones to other paths, which it answers 404) and can be told to
// fail a route.
package commercetest

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"folio/internal/commerce"
)

// Route patterns, as passed to Fail.
const (
	RouteCalendars       = "/internal/admin/booking/calendars"
	RouteCalendar        = "/internal/admin/booking/calendars/{id}"
	RouteRules           = "/internal/admin/booking/calendars/{id}/rules"
	RouteBookingSettings = "/internal/admin/booking/settings"
)

// Call is one recorded request.
type Call struct {
	Method string
	Path   string
	Auth   string
	Body   []byte
}

type failure struct {
	status int
	body   string
}

// Fake is a running fake commerce booking API.
type Fake struct {
	Secret string
	server *httptest.Server

	mu        sync.Mutex
	calls     []Call
	calendars map[int64]*commerce.Calendar
	rules     map[int64][]map[string]any
	settings  map[string]any
	nextID    int64
	nextRule  int64
	failures  map[string][]failure // "METHOD pattern" → queued failures
	// flagged is what calendar and rules updates answer as the appointments
	// they left outside open time (see SetFlagged).
	flagged []int64
}

// New starts a fake that accepts secret as its bearer token; it is closed
// when the test ends.
func New(t testing.TB, secret string) *Fake {
	t.Helper()
	f := &Fake{
		Secret:    secret,
		calendars: map[int64]*commerce.Calendar{},
		rules:     map[int64][]map[string]any{},
		settings: map[string]any{
			"hold_minutes": 10, "unpaid_limit_hours": 48, "min_notice_minutes": 0,
			"max_advance_days": 90, "afternoon_from": "12:00", "evening_from": "17:00",
			"display_time_zone": "Europe/Skopje",
		},
		failures: map[string][]failure{},
	}
	mux := http.NewServeMux()
	f.handle(mux, http.MethodGet, RouteCalendars, f.listCalendars)
	f.handle(mux, http.MethodPost, RouteCalendars, f.createCalendar)
	f.handle(mux, http.MethodPut, RouteCalendar, f.updateCalendar)
	f.handle(mux, http.MethodDelete, RouteCalendar, f.deleteCalendar)
	f.handle(mux, http.MethodGet, RouteRules, f.getRules)
	f.handle(mux, http.MethodPut, RouteRules, f.putRules)
	f.handle(mux, http.MethodGet, RouteBookingSettings, f.getSettings)
	f.handle(mux, http.MethodPut, RouteBookingSettings, f.putSettings)
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		f.mu.Lock()
		f.calls = append(f.calls, Call{Method: r.Method, Path: r.URL.Path, Auth: r.Header.Get("Authorization"), Body: body})
		f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+f.Secret {
			writeError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(f.Close)
	return f
}

// Close stops the server; later client calls are unreachable.
func (f *Fake) Close() { f.server.Close() }

// URL is the fake's base URL.
func (f *Fake) URL() *url.URL {
	u, _ := url.Parse(f.server.URL)
	return u
}

// Client returns a commerce client pointed at the fake with its secret.
func (f *Fake) Client() *commerce.Client {
	c := commerce.NewClient(f.URL(), f.Secret)
	c.HTTP.Timeout = 2 * time.Second
	return c
}

// Calls returns a copy of the recorded requests, oldest first.
func (f *Fake) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Call(nil), f.calls...)
}

// Fail makes the next request to method+route (a Route* constant) answer
// status with body instead. Calls queue: each one fails one request.
func (f *Fake) Fail(method, route string, status int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := method + " " + route
	f.failures[k] = append(f.failures[k], failure{status, body})
}

// Calendar returns a copy of a calendar, or nil when it doesn't exist.
func (f *Fake) Calendar(id int64) *commerce.Calendar {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.calendars[id]
	if !ok {
		return nil
	}
	cp := *c
	return &cp
}

// SetLiveAppointments sets a calendar's live appointment count; a calendar
// with appointments can't be deleted (409 calendar_in_use).
func (f *Fake) SetLiveAppointments(id int64, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.calendars[id]; ok {
		c.LiveAppointments = n
	}
}

// SetFlagged makes every later calendar or rules update answer ids as the
// appointments it left outside open time (commerce's "flagged").
func (f *Fake) SetFlagged(ids ...int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.flagged = append([]int64(nil), ids...)
}

func (f *Fake) flaggedIDs() []int64 {
	if f.flagged == nil {
		return []int64{}
	}
	return append([]int64(nil), f.flagged...)
}

// Rules returns a calendar's stored rules as JSON (with ids and positions).
func (f *Fake) Rules(id int64) json.RawMessage {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, _ := json.Marshal(f.rulesOf(id))
	return b
}

func (f *Fake) rulesOf(id int64) []map[string]any {
	if rs := f.rules[id]; rs != nil {
		return rs
	}
	return []map[string]any{}
}

// handle registers h for method+pattern, applying queued failures first.
func (f *Fake) handle(mux *http.ServeMux, method, pattern string, h func(w http.ResponseWriter, r *http.Request)) {
	mux.HandleFunc(method+" "+pattern, func(w http.ResponseWriter, r *http.Request) {
		k := method + " " + pattern
		f.mu.Lock()
		q := f.failures[k]
		var fl *failure
		if len(q) > 0 {
			fl = &q[0]
			f.failures[k] = q[1:]
		}
		f.mu.Unlock()
		if fl != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(fl.status)
			_, _ = io.WriteString(w, fl.body)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		h(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg, code string) {
	writeJSON(w, status, map[string]any{"error": msg, "code": code})
}

func invalidField(w http.ResponseWriter, field, msg string) {
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": msg, "code": "invalid_field", "field": field})
}

// calendarID reads {id}; ok is false once a response has been written.
func (f *Fake) calendarID(w http.ResponseWriter, r *http.Request) (*commerce.Calendar, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid calendar id", "invalid_id")
		return nil, false
	}
	c, ok := f.calendars[id]
	if !ok {
		writeError(w, http.StatusNotFound, "calendar not found", "not_found")
		return nil, false
	}
	return c, true
}

// bindCalendar mirrors commerce's checks of a calendar body.
func bindCalendar(w http.ResponseWriter, r *http.Request) (name, tz string, ok bool) {
	var b struct {
		Name     string `json:"name"`
		TimeZone string `json:"time_zone"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON", "invalid_json")
		return "", "", false
	}
	b.Name = strings.TrimSpace(b.Name)
	if b.Name == "" {
		invalidField(w, "name", "name is required")
		return "", "", false
	}
	if _, err := time.LoadLocation(b.TimeZone); err != nil || b.TimeZone == "" || b.TimeZone == "Local" {
		invalidField(w, "time_zone", "unknown time zone")
		return "", "", false
	}
	return b.Name, b.TimeZone, true
}

func (f *Fake) listCalendars(w http.ResponseWriter, _ *http.Request) {
	out := []commerce.Calendar{}
	for _, c := range f.calendars {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	writeJSON(w, http.StatusOK, out)
}

func (f *Fake) createCalendar(w http.ResponseWriter, r *http.Request) {
	name, tz, ok := bindCalendar(w, r)
	if !ok {
		return
	}
	f.nextID++
	c := &commerce.Calendar{ID: f.nextID, Name: name, TimeZone: tz}
	f.calendars[c.ID] = c
	writeJSON(w, http.StatusCreated, c)
}

func (f *Fake) updateCalendar(w http.ResponseWriter, r *http.Request) {
	c, ok := f.calendarID(w, r)
	if !ok {
		return
	}
	name, tz, ok := bindCalendar(w, r)
	if !ok {
		return
	}
	c.Name, c.TimeZone = name, tz
	writeJSON(w, http.StatusOK, struct {
		commerce.Calendar
		Flagged []int64 `json:"flagged"`
	}{*c, f.flaggedIDs()})
}

func (f *Fake) deleteCalendar(w http.ResponseWriter, r *http.Request) {
	c, ok := f.calendarID(w, r)
	if !ok {
		return
	}
	if c.LiveAppointments > 0 {
		writeError(w, http.StatusConflict, "the calendar has appointments", "calendar_in_use")
		return
	}
	delete(f.calendars, c.ID)
	delete(f.rules, c.ID)
	w.WriteHeader(http.StatusNoContent)
}

func (f *Fake) getRules(w http.ResponseWriter, r *http.Request) {
	c, ok := f.calendarID(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": f.rulesOf(c.ID)})
}

// putRules stores the rules as given, with fresh ids and list positions (no
// rule validation: use Fail for commerce's invalid_rule answers).
func (f *Fake) putRules(w http.ResponseWriter, r *http.Request) {
	c, ok := f.calendarID(w, r)
	if !ok {
		return
	}
	var body struct {
		Rules []map[string]any `json:"rules"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON", "invalid_json")
		return
	}
	rules := make([]map[string]any, len(body.Rules))
	for i, in := range body.Rules {
		f.nextRule++
		in["id"], in["position"] = f.nextRule, i
		if _, ok := in["priority"]; !ok {
			in["priority"] = 10
		}
		rules[i] = in
	}
	f.rules[c.ID] = rules
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules, "flagged": f.flaggedIDs()})
}

func (f *Fake) getSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, f.settings)
}

// putSettings overlays the known keys of the body; a missing key keeps its
// value and unknown keys are ignored, as in commerce.
func (f *Fake) putSettings(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON", "invalid_json")
		return
	}
	for k, v := range body {
		if _, ok := f.settings[k]; ok {
			f.settings[k] = v
		}
	}
	writeJSON(w, http.StatusOK, f.settings)
}
