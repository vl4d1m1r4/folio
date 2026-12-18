package api_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

type appointmentJSON struct {
	ID            int64   `json:"id"`
	Status        string  `json:"status"`
	Source        string  `json:"source"`
	CustomerName  string  `json:"customer_name"`
	CustomerEmail string  `json:"customer_email"`
	CustomerPhone string  `json:"customer_phone"`
	Note          string  `json:"note"`
	Start         string  `json:"start_utc"`
	End           string  `json:"end_utc"`
	PaymentState  string  `json:"payment_state"`
	OrderID       *int64  `json:"order_id"`
	ProductTitle  string  `json:"product_title"`
	BaseMinor     int64   `json:"base_minor"`
	FeeMinor      int64   `json:"fee_minor"`
	PayBy         *string `json:"pay_by"`
	Guest         bool    `json:"guest"`
	Qty           int     `json:"qty"`
}

const appointmentsPath = "/internal/admin/booking/appointments"

func newAppointment(start string) map[string]any {
	return map[string]any{"product_id": 7, "calendar_id": 1, "start_utc": start,
		"customer_name": "Phone Customer", "customer_email": "phone@example.com", "customer_phone": "070",
		"note": "first visit"}
}

func createAppointment(t *testing.T, e *echo.Echo, start string) appointmentJSON {
	t.Helper()
	rec := internal(t, e, http.MethodPost, appointmentsPath, newAppointment(start))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	return decode[appointmentJSON](t, rec.Body.Bytes())
}

func wantCode(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status || !strings.Contains(rec.Body.String(), `"code":"`+code+`"`) {
		t.Fatalf("got %d %s, want %d %s", rec.Code, rec.Body, status, code)
	}
}

func TestAdminAppointments_ListAndMove409(t *testing.T) {
	e, _, _ := clockedBookingApp(t)
	a1 := createAppointment(t, e, "2026-12-16T16:00:00Z")
	a2 := createAppointment(t, e, "2026-12-16T17:00:00Z")

	rec := internal(t, e, http.MethodGet, appointmentsPath+"?calendar_id=1&from=2026-12-16&to=2026-12-16&sort=start_desc&limit=1", nil)
	if rec.Code != 200 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	list := decode[struct {
		Items []appointmentJSON `json:"items"`
		Total int               `json:"total"`
		Page  int               `json:"page"`
		Limit int               `json:"limit"`
	}](t, rec.Body.Bytes())
	if list.Total != 2 || list.Page != 1 || list.Limit != 1 || len(list.Items) != 1 || list.Items[0].ID != a2.ID ||
		list.Items[0].CustomerName != "Phone Customer" || !list.Items[0].Guest || list.Items[0].Qty != 1 ||
		list.Items[0].ProductTitle != "Кратко советување" {
		t.Fatalf("list = %s", rec.Body)
	}
	// Customer contact details stay in the detail view.
	if strings.Contains(rec.Body.String(), "phone@example.com") {
		t.Fatalf("list leaks email: %s", rec.Body)
	}
	for _, q := range []string{"?status=bogus", "?sort=name", "?from=16.12.2026", "?product_id=x"} {
		rec := internal(t, e, http.MethodGet, appointmentsPath+q, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", q, rec.Code, rec.Body)
		}
	}

	move := fmt.Sprintf("%s/%d/move", appointmentsPath, a1.ID)
	rec = internal(t, e, http.MethodPost, move, map[string]string{"start_utc": "2026-12-16T17:00:00Z"})
	wantCode(t, rec, http.StatusConflict, "slot_taken")
	rec = internal(t, e, http.MethodPost, move, map[string]string{"start_utc": "2026-12-16T16:10:00Z"})
	wantCode(t, rec, http.StatusUnprocessableEntity, "not_bookable")
	rec = internal(t, e, http.MethodPost, move, map[string]string{"start_utc": "soon"})
	wantCode(t, rec, http.StatusUnprocessableEntity, "invalid_field")

	rec = internal(t, e, http.MethodPost, move, map[string]string{"start_utc": "2026-12-16T18:00:00Z"})
	if rec.Code != 200 {
		t.Fatalf("move: %d %s", rec.Code, rec.Body)
	}
	if m := decode[appointmentJSON](t, rec.Body.Bytes()); m.Start != "2026-12-16T18:00:00Z" || m.End != "2026-12-16T18:30:00Z" {
		t.Fatalf("moved = %s", rec.Body)
	}

	base := fmt.Sprintf("%s/%d", appointmentsPath, a1.ID)
	rec = internal(t, e, http.MethodPut, base+"/note", map[string]string{"note": "  rescheduled  "})
	if rec.Code != 200 || decode[appointmentJSON](t, rec.Body.Bytes()).Note != "rescheduled" {
		t.Fatalf("note: %d %s", rec.Code, rec.Body)
	}
	rec = internal(t, e, http.MethodPost, base+"/review/clear", nil)
	if rec.Code != 200 {
		t.Fatalf("review: %d %s", rec.Code, rec.Body)
	}
	rec = internal(t, e, http.MethodPost, base+"/complete", nil)
	if rec.Code != 200 || decode[appointmentJSON](t, rec.Body.Bytes()).Status != "completed" {
		t.Fatalf("complete: %d %s", rec.Code, rec.Body)
	}
	rec = internal(t, e, http.MethodPost, base+"/cancel", map[string]string{"note": "x"})
	wantCode(t, rec, http.StatusConflict, "invalid_transition")
	rec = internal(t, e, http.MethodPost, fmt.Sprintf("%s/%d/cancel", appointmentsPath, a2.ID), map[string]string{"note": "no-show"})
	if rec.Code != 200 || decode[appointmentJSON](t, rec.Body.Bytes()).Status != "cancelled" {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body)
	}
	rec = internal(t, e, http.MethodPost, appointmentsPath+"/999/complete", nil)
	wantCode(t, rec, http.StatusNotFound, "not_found")
}

func TestAdminAppointments_Create(t *testing.T) {
	e, _, _ := clockedBookingApp(t)
	a := createAppointment(t, e, "2026-12-16T16:00:00Z")
	if a.Status != "confirmed" || a.Source != "admin" || a.BaseMinor != 120000 || a.FeeMinor != 30000 ||
		a.CustomerEmail != "phone@example.com" || a.Note != "first visit" || a.PaymentState != "none" || a.OrderID != nil {
		t.Fatalf("created = %+v", a)
	}
	rec := internal(t, e, http.MethodGet, fmt.Sprintf("%s/%d", appointmentsPath, a.ID), nil)
	if rec.Code != 200 || decode[appointmentJSON](t, rec.Body.Bytes()).CustomerPhone != "070" {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	rec = internal(t, e, http.MethodGet, appointmentsPath+"/999", nil)
	wantCode(t, rec, http.StatusNotFound, "not_found")

	rec = internal(t, e, http.MethodPost, appointmentsPath, newAppointment("2026-12-16T16:00:00Z"))
	wantCode(t, rec, http.StatusConflict, "slot_taken")

	for field, mut := range map[string]func(b map[string]any){
		"customer_name":  func(b map[string]any) { b["customer_name"] = " " },
		"customer_email": func(b map[string]any) { b["customer_email"] = "not-an-email" },
		"start_utc":      func(b map[string]any) { b["start_utc"] = "" },
		"order_id":       func(b map[string]any) { b["order_id"] = 4242 },
		"note":           func(b map[string]any) { b["note"] = strings.Repeat("n", 5001) },
	} {
		b := newAppointment("2026-12-16T17:00:00Z")
		mut(b)
		rec := internal(t, e, http.MethodPost, appointmentsPath, b)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"field":"`+field+`"`) {
			t.Fatalf("%s: %d %s", field, rec.Code, rec.Body)
		}
	}
	// No email is fine.
	b := newAppointment("2026-12-16T17:00:00Z")
	delete(b, "customer_email")
	if rec := internal(t, e, http.MethodPost, appointmentsPath, b); rec.Code != http.StatusCreated {
		t.Fatalf("no email: %d %s", rec.Code, rec.Body)
	}
	b = newAppointment("2026-12-16T18:00:00Z")
	b["calendar_id"] = 9
	rec = internal(t, e, http.MethodPost, appointmentsPath, b)
	wantCode(t, rec, http.StatusUnprocessableEntity, "not_bookable")
}

func TestAdminAvailability_Exclude(t *testing.T) {
	e, _, _ := clockedBookingApp(t)
	// Admin policy: a minimum notice that hides December from buyers.
	rec := internal(t, e, http.MethodPut, "/internal/admin/booking/settings", map[string]any{"min_notice_minutes": 60 * 24 * 60})
	if rec.Code != 200 {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body)
	}
	a := createAppointment(t, e, "2026-12-16T16:00:00Z")

	type dayJSON struct {
		Date  string `json:"date"`
		Slots []struct {
			LocalStart string `json:"local_start"`
		} `json:"slots"`
	}
	starts := func(q string) []string {
		t.Helper()
		rec := internal(t, e, http.MethodGet, "/internal/admin/booking/availability?product=7&calendar=1&date=2026-12-16"+q, nil)
		if rec.Code != 200 {
			t.Fatalf("availability%s: %d %s", q, rec.Code, rec.Body)
		}
		d := decode[dayJSON](t, rec.Body.Bytes())
		if d.Date != "2026-12-16" {
			t.Fatalf("day = %s", rec.Body)
		}
		out := []string{}
		for _, s := range d.Slots {
			out = append(out, s.LocalStart)
		}
		return out
	}
	if got := strings.Join(starts(""), ","); got != "17:30,18:00,18:30,19:00,19:30" {
		t.Fatalf("without exclude: %s", got)
	}
	if got := strings.Join(starts(fmt.Sprintf("&exclude=%d", a.ID)), ","); got != "17:00,17:30,18:00,18:30,19:00,19:30" {
		t.Fatalf("with exclude: %s", got)
	}
	if got := strings.Join(starts("&tz=UTC"), ","); got != "16:30,17:00,17:30,18:00,18:30" {
		t.Fatalf("utc: %s", got)
	}
	rec = internal(t, e, http.MethodGet, "/internal/admin/booking/availability?product=7&calendar=1&date=2026-12-16&tz=Mars/Base", nil)
	wantCode(t, rec, http.StatusUnprocessableEntity, "invalid_time_zone")
	rec = internal(t, e, http.MethodGet, "/internal/admin/booking/availability?product=7&calendar=1&date=16.12.2026", nil)
	wantCode(t, rec, http.StatusUnprocessableEntity, "invalid_date")
	rec = internal(t, e, http.MethodGet, "/internal/admin/booking/availability?product=7&calendar=9&date=2026-12-16", nil)
	wantCode(t, rec, http.StatusNotFound, "not_bookable")
}
