package services

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"folio/internal/changes"
	"folio/internal/commerce"
	"folio/internal/commerce/commercetest"
	"folio/internal/db"
	"folio/internal/models"
)

const bookingSecret = "booking-test-secret-0123456789abcdef"

func newBookingCore(t *testing.T) (*Core, *models.Repository, *commercetest.Fake) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	repo := models.NewRepository(database)
	f := commercetest.New(t, bookingSecret)
	c := NewCore(CoreConfig{Repo: repo, Booking: f.Client()})
	return c, repo, f
}

// agentSet opens change set id and returns an agent context writing into it.
func agentSet(t *testing.T, repo *models.Repository, id string) context.Context {
	t.Helper()
	openSet(t, repo, id)
	return agentCtx(id)
}

func entityOf(t *testing.T, repo *models.Repository, setID string, ref changes.Ref) models.ChangeEntity {
	t.Helper()
	ents, err := repo.ListChangeEntities(context.Background(), setID)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.Type == string(ref.Type) && e.Key == ref.Key {
			return e
		}
	}
	t.Fatalf("%s:%s not in set %s: %+v", ref.Type, ref.Key, setID, ents)
	return models.ChangeEntity{}
}

func wantServiceError(t *testing.T, err error, status int, code string) *Error {
	t.Helper()
	se, ok := AsError(err)
	if !ok {
		t.Fatalf("err = %v (%T), want *Error %d %s", err, err, status, code)
	}
	if se.Status != status || se.Code != code {
		t.Fatalf("err = %d %s %q, want %d %s", se.Status, se.Code, se.Message, status, code)
	}
	return se
}

func TestBookingDisabled(t *testing.T) {
	c, _ := newTestCore(t) // no Booking client
	ctx := agentCtx("")
	var errs []error
	_, err := c.ListCalendars(ctx)
	errs = append(errs, err)
	_, _, err = c.CreateCalendar(ctx, "Ana", "UTC")
	errs = append(errs, err)
	_, _, _, err = c.UpdateCalendar(ctx, 1, "Ana", "UTC")
	errs = append(errs, err)
	_, err = c.GetRules(ctx, 1)
	errs = append(errs, err)
	_, _, _, err = c.SetRules(ctx, 1, json.RawMessage(`[]`))
	errs = append(errs, err)
	_, err = c.GetBookingSettings(ctx)
	errs = append(errs, err)
	_, _, err = c.SetBookingSettings(ctx, json.RawMessage(`{}`))
	errs = append(errs, err)
	for i, err := range errs {
		se := wantServiceError(t, err, http.StatusServiceUnavailable, "commerce_disabled")
		if !strings.Contains(se.Message, "COMMERCE_ENABLED=true") {
			t.Errorf("call %d: message = %q", i, se.Message)
		}
	}
	// The remote entity kinds fail the same way (undo with commerce off).
	for _, typ := range []changes.EntityType{changes.Calendar, changes.CalendarRules, changes.BookingSettings} {
		_, _, err := c.entities[typ].state(context.Background(), c.repo, "1")
		wantServiceError(t, err, http.StatusServiceUnavailable, "commerce_disabled")
	}
}

func TestBookingUnreachable(t *testing.T) {
	c, _, f := newBookingCore(t)
	f.Close()
	_, err := c.ListCalendars(context.Background())
	wantServiceError(t, err, http.StatusServiceUnavailable, "commerce_unreachable")
}

func TestCreateCalendarRecordsAbsentBefore(t *testing.T) {
	c, repo, f := newBookingCore(t)
	ctx := agentSet(t, repo, "cs_1")
	cal, res, err := c.CreateCalendar(ctx, "Ana", "Europe/Skopje")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if res.ChangeSetID != "cs_1" || cal.ID == 0 || cal.Name != "Ana" {
		t.Fatalf("cal = %+v, res = %+v", cal, res)
	}
	ref := calendarRef(cal.ID)
	e := entityOf(t, repo, "cs_1", ref)
	if e.BeforeExists || e.Before != nil {
		t.Fatalf("before = %q exists=%v, want absent", e.Before, e.BeforeExists)
	}
	want := changes.Hash([]byte(`{"name":"Ana","time_zone":"Europe/Skopje"}`), true)
	if e.AfterHash != want {
		t.Fatalf("after hash = %q, want %q", e.AfterHash, want)
	}
	// Only the create itself reached commerce, plus the after-state read.
	for _, call := range f.Calls() {
		if call.Method != http.MethodPost && call.Method != http.MethodGet {
			t.Errorf("unexpected call %s %s", call.Method, call.Path)
		}
	}
}

func TestUpdateCalendarRecordsBefore(t *testing.T) {
	c, repo, f := newBookingCore(t)
	cal, err := f.Client().CreateCalendar(context.Background(), "Ana", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	ctx := agentSet(t, repo, "cs_1")
	if _, _, _, err := c.UpdateCalendar(ctx, cal.ID, "Ana M", "Europe/Skopje"); err != nil {
		t.Fatalf("update 1: %v", err)
	}
	if _, _, _, err := c.UpdateCalendar(ctx, cal.ID, "Ana N", "Europe/Skopje"); err != nil {
		t.Fatalf("update 2: %v", err)
	}
	e := entityOf(t, repo, "cs_1", calendarRef(cal.ID))
	if !e.BeforeExists || changes.Hash(e.Before, true) != changes.Hash([]byte(`{"name":"Ana","time_zone":"UTC"}`), true) {
		t.Fatalf("before = %q exists=%v", e.Before, e.BeforeExists)
	}
	if e.AfterHash != changes.Hash([]byte(`{"name":"Ana N","time_zone":"Europe/Skopje"}`), true) {
		t.Fatalf("after hash = %q", e.AfterHash)
	}

	// Restore puts the before back.
	if _, err := c.entities[changes.Calendar].restore(context.Background(), repo, e.Key, e.Before, true); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := f.Calendar(cal.ID); got.Name != "Ana" || got.TimeZone != "UTC" {
		t.Fatalf("restored = %+v", got)
	}
}

func TestBookingWriteWithoutChangeSetSkipsSnapshots(t *testing.T) {
	c, _, f := newBookingCore(t)
	cal, err := f.Client().CreateCalendar(context.Background(), "Ana", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	n := len(f.Calls())
	if _, _, _, err := c.UpdateCalendar(context.Background(), cal.ID, "Ana M", "UTC"); err != nil {
		t.Fatal(err)
	}
	if got := len(f.Calls()) - n; got != 1 {
		t.Fatalf("calls = %d, want just the update", got)
	}
}

func TestCalendarStateIgnoresLiveAppointments(t *testing.T) {
	c, _, f := newBookingCore(t)
	cal, err := f.Client().CreateCalendar(context.Background(), "Ana", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	state := c.entities[changes.Calendar].state
	key := strconv.FormatInt(cal.ID, 10)
	before, ok, err := state(context.Background(), c.repo, key)
	if err != nil || !ok {
		t.Fatalf("state: %v ok=%v", err, ok)
	}
	f.SetLiveAppointments(cal.ID, 4)
	after, _, err := state(context.Background(), c.repo, key)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) || strings.Contains(string(after), "live_appointments") {
		t.Fatalf("state changed with appointments: %s → %s", before, after)
	}
	if changes.Hash(after, true) != changes.Hash([]byte(`{"name":"Ana","time_zone":"UTC"}`), true) {
		t.Fatalf("state = %s", after)
	}
	// A calendar commerce doesn't have is absent.
	if _, ok, err := state(context.Background(), c.repo, "999"); err != nil || ok {
		t.Fatalf("missing calendar: ok=%v err=%v", ok, err)
	}
}

func TestRulesStateDropsIDsAndRestores(t *testing.T) {
	c, repo, f := newBookingCore(t)
	cal, err := f.Client().CreateCalendar(context.Background(), "Ana", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	ctx := agentSet(t, repo, "cs_1")
	rules := json.RawMessage(`[{"type":"weekdays","title":"Open","available":true,"from_weekday":1,"to_weekday":5}]`)
	saved, _, res, err := c.SetRules(ctx, cal.ID, rules)
	if err != nil || res.ChangeSetID != "cs_1" {
		t.Fatalf("set rules: %v %+v", err, res)
	}
	if !strings.Contains(string(saved), `"id"`) {
		t.Fatalf("saved rules come back from commerce with ids: %s", saved)
	}
	ref := changes.Ref{Type: changes.CalendarRules, Key: strconv.FormatInt(cal.ID, 10)}
	e := entityOf(t, repo, "cs_1", ref)
	if !e.BeforeExists || string(e.Before) != `[]` {
		t.Fatalf("before = %q exists=%v", e.Before, e.BeforeExists)
	}
	state, _, err := c.entities[changes.CalendarRules].state(context.Background(), repo, ref.Key)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(state), `"id"`) || strings.Contains(string(state), `"position"`) {
		t.Fatalf("rules state keeps id/position: %s", state)
	}
	if e.AfterHash != changes.Hash(state, true) {
		t.Fatalf("after hash does not match the state")
	}
	if _, err := c.entities[changes.CalendarRules].restore(context.Background(), repo, ref.Key, e.Before, true); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := f.Rules(cal.ID); string(got) != `[]` {
		t.Fatalf("rules after restore = %s", got)
	}
}

func TestRulesErrorPassesCommerceMessage(t *testing.T) {
	c, _, f := newBookingCore(t)
	f.Fail(http.MethodPut, commercetest.RouteRules, http.StatusUnprocessableEntity,
		`{"error":"rule 1: invalid from_time","code":"invalid_rule","index":1,"field":"from_time"}`)
	_, _, _, err := c.SetRules(context.Background(), 1, json.RawMessage(`[{},{}]`))
	se := wantServiceError(t, err, http.StatusUnprocessableEntity, "invalid_rule")
	if se.Message != "rule 1: invalid from_time" {
		t.Fatalf("message = %q", se.Message)
	}
}

func TestSetRulesRejectsNonArray(t *testing.T) {
	c, _, f := newBookingCore(t)
	_, _, _, err := c.SetRules(context.Background(), 1, json.RawMessage(`{"rules":[]}`))
	wantServiceError(t, err, http.StatusUnprocessableEntity, "invalid")
	if len(f.Calls()) != 0 {
		t.Fatalf("calls = %+v", f.Calls())
	}
}

func TestCalendarIDMustBePositive(t *testing.T) {
	c, _, f := newBookingCore(t)
	_, err := c.GetRules(context.Background(), 0)
	wantServiceError(t, err, http.StatusNotFound, "not_found")
	_, _, _, err = c.UpdateCalendar(context.Background(), -2, "A", "UTC")
	wantServiceError(t, err, http.StatusNotFound, "not_found")
	if len(f.Calls()) != 0 {
		t.Fatalf("calls = %+v", f.Calls())
	}
}

func TestCalendarFieldErrorHasPath(t *testing.T) {
	c, _, _ := newBookingCore(t)
	_, _, err := c.CreateCalendar(context.Background(), "Ana", "Mars/Olympus")
	se := wantServiceError(t, err, http.StatusUnprocessableEntity, "invalid_field")
	if se.Path != "time_zone" {
		t.Fatalf("path = %q", se.Path)
	}
}

func TestSetBookingSettingsMergesPatch(t *testing.T) {
	c, repo, f := newBookingCore(t)
	orig, err := f.Client().GetBookingSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx := agentSet(t, repo, "cs_1")
	out, res, err := c.SetBookingSettings(ctx, json.RawMessage(`{"hold_minutes":25}`))
	if err != nil || res.ChangeSetID != "cs_1" {
		t.Fatalf("set: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if got["hold_minutes"] != float64(25) || got["display_time_zone"] != "Europe/Skopje" {
		t.Fatalf("settings = %s", out)
	}
	// The PUT carried only the patch: commerce keeps the keys left out.
	calls := f.Calls()
	last := calls[len(calls)-2] // the PUT, before the after-state read
	if last.Method != http.MethodPut || string(last.Body) != `{"hold_minutes":25}` {
		t.Fatalf("PUT = %s %s %s", last.Method, last.Path, last.Body)
	}
	e := entityOf(t, repo, "cs_1", changes.Ref{Type: changes.BookingSettings, Key: "-"})
	if changes.Hash(e.Before, true) != changes.Hash(orig, true) {
		t.Fatalf("before = %s, want %s", e.Before, orig)
	}
	if _, err := c.entities[changes.BookingSettings].restore(context.Background(), repo, "-", e.Before, true); err != nil {
		t.Fatal(err)
	}
	now, _ := f.Client().GetBookingSettings(context.Background())
	if changes.Hash(now, true) != changes.Hash(orig, true) {
		t.Fatalf("restored = %s", now)
	}
}

func TestSetBookingSettingsRejectsUnknownKey(t *testing.T) {
	c, _, _ := newBookingCore(t)
	_, _, err := c.SetBookingSettings(context.Background(), json.RawMessage(`{"hold_minutez":25}`))
	se := wantServiceError(t, err, http.StatusUnprocessableEntity, "invalid")
	if se.Path != "hold_minutez" {
		t.Fatalf("path = %q", se.Path)
	}
	_, _, err = c.SetBookingSettings(context.Background(), json.RawMessage(`[1]`))
	wantServiceError(t, err, http.StatusUnprocessableEntity, "invalid")
}

func TestRestoreCreatedCalendar(t *testing.T) {
	c, repo, f := newBookingCore(t)
	ctx := context.Background()
	cal, err := f.Client().CreateCalendar(ctx, "Ana", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	key := strconv.FormatInt(cal.ID, 10)
	restore := c.entities[changes.Calendar].restore

	// A staff profile on the calendar makes it a conflict.
	staffID, err := repo.CreateStaff(ctx, models.Staff{CalendarID: cal.ID, Active: true,
		Translations: []models.StaffTranslation{{LangCode: "en", Name: "Ana"}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = restore(ctx, repo, key, nil, false)
	var ce *ConflictError
	if !errors.As(err, &ce) || len(ce.Entities) != 1 || ce.Entities[0] != calendarRef(cal.ID) {
		t.Fatalf("err = %v, want ConflictError on the calendar", err)
	}
	if !strings.Contains(strings.Join(ce.Reasons, ";"), "staff") {
		t.Fatalf("reasons = %v", ce.Reasons)
	}
	if f.Calendar(cal.ID) == nil {
		t.Fatal("calendar deleted despite the conflict")
	}

	// Unreferenced, it is deleted.
	if err := repo.DeleteStaff(ctx, staffID); err != nil {
		t.Fatal(err)
	}
	if _, err := restore(ctx, repo, key, nil, false); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if f.Calendar(cal.ID) != nil {
		t.Fatal("calendar still exists")
	}
	// Already gone counts as restored.
	if _, err := restore(ctx, repo, key, nil, false); err != nil {
		t.Fatalf("restore of a gone calendar: %v", err)
	}
}

func TestConflictErrorStatus(t *testing.T) {
	err := error(&ConflictError{
		Entities: []changes.Ref{{Type: changes.Calendar, Key: "3"}, {Type: changes.Page, Key: "7"}},
		Reasons:  []string{"calendar 3 has a staff profile"},
	})
	se := wantServiceError(t, err, http.StatusConflict, "undo_conflict")
	for _, want := range []string{"calendar:3", "page:7", "calendar 3 has a staff profile"} {
		if !strings.Contains(se.Message, want) || !strings.Contains(err.Error(), want) {
			t.Errorf("message %q lacks %q", se.Message, want)
		}
	}
	var ce *ConflictError
	if !errors.As(err, &ce) {
		t.Fatal("ConflictError not found by errors.As")
	}
}

var _ BookingAPI = (*commerce.Client)(nil)

// slowBooking delays commerce calls to force interleavings: an update named
// "slow" returns late after commerce applied it, and every settings PUT waits
// before it is sent.
type slowBooking struct {
	BookingAPI
	delay time.Duration
}

func (s slowBooking) UpdateCalendar(ctx context.Context, id int64, name, tz string) (commerce.Calendar, []int64, error) {
	cal, flagged, err := s.BookingAPI.UpdateCalendar(ctx, id, name, tz)
	if name == "slow" {
		time.Sleep(s.delay)
	}
	return cal, flagged, err
}

func (s slowBooking) PutBookingSettings(ctx context.Context, v json.RawMessage) (json.RawMessage, error) {
	time.Sleep(s.delay)
	return s.BookingAPI.PutBookingSettings(ctx, v)
}

func TestConcurrentCalendarWritesKeepFirstBefore(t *testing.T) {
	c, repo, f := newBookingCore(t)
	c.booking = slowBooking{BookingAPI: f.Client(), delay: 100 * time.Millisecond}
	cal, err := f.Client().CreateCalendar(context.Background(), "Orig", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	ctx := agentSet(t, repo, "cs_1")
	var wg sync.WaitGroup
	errs := make([]error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _, _, errs[0] = c.UpdateCalendar(ctx, cal.ID, "slow", "UTC")
	}()
	go func() {
		defer wg.Done()
		// Starts while the first write sleeps after its PUT.
		time.Sleep(20 * time.Millisecond)
		_, _, _, errs[1] = c.UpdateCalendar(ctx, cal.ID, "fast", "UTC")
	}()
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	e := entityOf(t, repo, "cs_1", calendarRef(cal.ID))
	if changes.Hash(e.Before, true) != changes.Hash([]byte(`{"name":"Orig","time_zone":"UTC"}`), true) {
		t.Fatalf("before = %s, want the original", e.Before)
	}
	state, _, err := c.entities[changes.Calendar].state(context.Background(), repo, e.Key)
	if err != nil {
		t.Fatal(err)
	}
	if e.AfterHash != changes.Hash(state, true) {
		t.Fatalf("after hash is stale: current state %s", state)
	}
	// Undo's restore brings back the original.
	if _, err := c.entities[changes.Calendar].restore(context.Background(), repo, e.Key, e.Before, true); err != nil {
		t.Fatal(err)
	}
	if got := f.Calendar(cal.ID); got.Name != "Orig" {
		t.Fatalf("restored name = %q", got.Name)
	}
}

func TestConcurrentSettingsPatchesKeepBoth(t *testing.T) {
	c, _, f := newBookingCore(t)
	c.booking = slowBooking{BookingAPI: f.Client(), delay: 50 * time.Millisecond}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, patch := range []string{`{"hold_minutes":33}`, `{"max_advance_days":44}`} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, errs[i] = c.SetBookingSettings(context.Background(), json.RawMessage(patch))
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	v, err := f.Client().GetBookingSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(v, &got); err != nil {
		t.Fatal(err)
	}
	if got["hold_minutes"] != float64(33) || got["max_advance_days"] != float64(44) {
		t.Fatalf("settings = %s, want both patches", v)
	}
}
