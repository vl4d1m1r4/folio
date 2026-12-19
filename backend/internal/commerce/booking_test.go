package commerce_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"testing"

	"folio/internal/commerce"
	"folio/internal/commerce/commercetest"
)

// bookingRoutes are the eight commerce routes the booking client may call
// (commerce/internal/api/admin_booking.go).
var bookingRoutes = []struct {
	method string
	re     *regexp.Regexp
}{
	{"GET", regexp.MustCompile(`^/internal/admin/booking/calendars$`)},
	{"POST", regexp.MustCompile(`^/internal/admin/booking/calendars$`)},
	{"PUT", regexp.MustCompile(`^/internal/admin/booking/calendars/[0-9]+$`)},
	{"DELETE", regexp.MustCompile(`^/internal/admin/booking/calendars/[0-9]+$`)},
	{"GET", regexp.MustCompile(`^/internal/admin/booking/calendars/[0-9]+/rules$`)},
	{"PUT", regexp.MustCompile(`^/internal/admin/booking/calendars/[0-9]+/rules$`)},
	{"GET", regexp.MustCompile(`^/internal/admin/booking/settings$`)},
	{"PUT", regexp.MustCompile(`^/internal/admin/booking/settings$`)},
}

func TestBookingClientPathsAllowlisted(t *testing.T) {
	f := commercetest.New(t, secret)
	c := f.Client()
	ctx := context.Background()

	cal, err := c.CreateCalendar(ctx, "Ana", "Europe/Skopje")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := c.ListCalendars(ctx); err != nil {
		t.Fatalf("list: %v", err)
	}
	if _, _, err := c.UpdateCalendar(ctx, cal.ID, "Ana M", "Europe/Skopje"); err != nil {
		t.Fatalf("update: %v", err)
	}
	if _, _, err := c.PutRules(ctx, cal.ID, json.RawMessage(`[{"type":"weekdays","available":true}]`)); err != nil {
		t.Fatalf("put rules: %v", err)
	}
	if _, err := c.GetRules(ctx, cal.ID); err != nil {
		t.Fatalf("get rules: %v", err)
	}
	if _, err := c.GetBookingSettings(ctx); err != nil {
		t.Fatalf("get settings: %v", err)
	}
	if _, err := c.PutBookingSettings(ctx, json.RawMessage(`{"hold_minutes":20}`)); err != nil {
		t.Fatalf("put settings: %v", err)
	}
	if err := c.DeleteCalendar(ctx, cal.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}

	calls := f.Calls()
	if len(calls) != 8 {
		t.Fatalf("calls = %d, want 8: %+v", len(calls), calls)
	}
	seen := map[int]bool{}
	for _, call := range calls {
		if call.Auth != "Bearer "+secret {
			t.Errorf("%s %s: Authorization = %q", call.Method, call.Path, call.Auth)
		}
		matched := false
		for i, r := range bookingRoutes {
			if call.Method == r.method && r.re.MatchString(call.Path) {
				matched, seen[i] = true, true
			}
		}
		if !matched {
			t.Errorf("%s %s is not one of the eight booking routes", call.Method, call.Path)
		}
	}
	if len(seen) != 8 {
		t.Errorf("routes used = %d, want all 8", len(seen))
	}
}

func TestBookingClientRefusesOtherPaths(t *testing.T) {
	f := commercetest.New(t, secret)
	c := f.Client()
	ctx := context.Background()
	if err := c.DeleteCalendar(ctx, 0); err == nil {
		t.Fatal("calendar 0 accepted")
	}
	if _, err := c.GetRules(ctx, -1); err == nil {
		t.Fatal("calendar -1 accepted")
	}
	if n := len(f.Calls()); n != 0 {
		t.Fatalf("calls = %+v, want none", f.Calls())
	}
}

func TestBookingClientAPIError(t *testing.T) {
	f := commercetest.New(t, secret)
	f.Fail(http.MethodPut, commercetest.RouteRules, http.StatusUnprocessableEntity,
		`{"error":"rule 1: invalid from_time","code":"invalid_rule","index":1,"field":"from_time"}`)
	_, _, err := f.Client().PutRules(context.Background(), 1, json.RawMessage(`[]`))
	var ae *commerce.APIError
	if !errors.As(err, &ae) {
		t.Fatalf("err = %v (%T), want *APIError", err, err)
	}
	if ae.Status != 422 || ae.Code != "invalid_rule" || ae.Message != "rule 1: invalid from_time" {
		t.Fatalf("APIError = %+v", ae)
	}
}

func TestBookingClientUnauthorized(t *testing.T) {
	f := commercetest.New(t, secret)
	c := f.Client()
	c.Secret = "wrong"
	_, err := c.ListCalendars(context.Background())
	var ae *commerce.APIError
	if !errors.As(err, &ae) || ae.Status != http.StatusUnauthorized {
		t.Fatalf("err = %v, want 401 APIError", err)
	}
}

func TestCalendarListDecodes(t *testing.T) {
	f := commercetest.New(t, secret)
	c := f.Client()
	ctx := context.Background()
	cal, err := c.CreateCalendar(ctx, "Ana", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	f.SetLiveAppointments(cal.ID, 3)
	cals, err := c.ListCalendars(ctx)
	if err != nil || len(cals) != 1 {
		t.Fatalf("list = %+v, %v", cals, err)
	}
	if cals[0] != (commerce.Calendar{ID: cal.ID, Name: "Ana", TimeZone: "UTC", LiveAppointments: 3}) {
		t.Fatalf("calendar = %+v", cals[0])
	}
}

func TestBookingClientUnreachable(t *testing.T) {
	f := commercetest.New(t, secret)
	c := f.Client()
	f.Close()
	_, err := c.GetBookingSettings(context.Background())
	var ue *commerce.UnreachableError
	if !errors.As(err, &ue) {
		t.Fatalf("err = %v, want UnreachableError", err)
	}
}
