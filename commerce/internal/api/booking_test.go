package api_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

// seedBooking creates calendars 1 and 2 with the Wednesday shift and stores
// the booking vector product 7 (30-min, base 120000, fee 30000 on 1, 0 on 2).
func seedBooking(t *testing.T, e *echo.Echo) {
	t.Helper()
	shift := map[string]any{"type": "weekday_time", "weekday": 3, "from_time": "17:00", "to_time": "20:00",
		"available": true, "title": "Private shift title"}
	for i := int64(1); i <= 2; i++ {
		if c := createCalendar(t, e); c.ID != i {
			t.Fatalf("calendar id %d, want %d", c.ID, i)
		}
		path := fmt.Sprintf("/internal/admin/booking/calendars/%d/rules", i)
		if rec := internal(t, e, http.MethodPut, path, map[string]any{"rules": []any{shift}}); rec.Code != 200 {
			t.Fatalf("rules: %d %s", rec.Code, rec.Body)
		}
	}
	if rec := internal(t, e, http.MethodPut, "/internal/catalog/products/7", bookingVector); rec.Code != http.StatusNoContent {
		t.Fatalf("product: %d %s", rec.Code, rec.Body)
	}
}

func publicGet(e *echo.Echo, target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

type daysResp struct {
	Month string   `json:"month"`
	TZ    string   `json:"tz"`
	Days  []string `json:"days"`
}

type timesResp struct {
	Date  string `json:"date"`
	TZ    string `json:"tz"`
	Slots []struct {
		Start      string `json:"start_utc"`
		LocalStart string `json:"local_start"`
		Daypart    string `json:"daypart"`
	} `json:"slots"`
	Price struct {
		Base  int64 `json:"base_minor"`
		Fee   int64 `json:"fee_minor"`
		Total int64 `json:"total_minor"`
	} `json:"price"`
	Currency string `json:"currency"`
}

func TestBookingDays_Month(t *testing.T) {
	e, _ := bookingApp(t)
	seedBooking(t, e)
	rec := publicGet(e, "/shop/api/booking/days?product=7&calendar=1&month=2026-12&tz=Europe/Skopje")
	if rec.Code != 200 {
		t.Fatalf("days: %d %s", rec.Code, rec.Body)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q", cc)
	}
	r := decode[daysResp](t, rec.Body.Bytes())
	want := []string{"2026-12-02", "2026-12-09", "2026-12-16", "2026-12-23", "2026-12-30"}
	if r.Month != "2026-12" || r.TZ != "Europe/Skopje" || !reflect.DeepEqual(r.Days, want) {
		t.Fatalf("days: %s", rec.Body)
	}

	// No tz: the display zone setting, echoed.
	rec = publicGet(e, "/shop/api/booking/days?product=7&calendar=1&month=2026-12")
	if r := decode[daysResp](t, rec.Body.Bytes()); rec.Code != 200 || r.TZ != "Europe/Skopje" || len(r.Days) != 5 {
		t.Fatalf("no tz: %d %s", rec.Code, rec.Body)
	}

	// A zone far east (UTC+14) shows the evening shift on the next local date.
	rec = publicGet(e, "/shop/api/booking/days?product=7&calendar=1&month=2026-12&tz=Pacific/Kiritimati")
	if r := decode[daysResp](t, rec.Body.Bytes()); rec.Code != 200 || len(r.Days) != 5 || r.Days[0] != "2026-12-03" {
		t.Fatalf("kiritimati: %d %s", rec.Code, rec.Body)
	}

	// Last month is empty, never null.
	rec = publicGet(e, "/shop/api/booking/days?product=7&calendar=1&month=2026-11&tz=Europe/Skopje")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"days":[]`) {
		t.Fatalf("november: %d %s", rec.Code, rec.Body)
	}

	for _, q := range []string{"month=2026-13", "month=", "month=2026-1"} {
		rec := publicGet(e, "/shop/api/booking/days?product=7&calendar=1&"+q)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d %s", q, rec.Code, rec.Body)
		}
	}
}

func TestBookingTimes_PriceBreakdown(t *testing.T) {
	e, _ := bookingApp(t)
	seedBooking(t, e)
	for cal, want := range map[int][3]int64{1: {120000, 30000, 150000}, 2: {120000, 0, 120000}} {
		rec := publicGet(e, fmt.Sprintf("/shop/api/booking/times?product=7&calendar=%d&date=2026-12-16&tz=Europe/Skopje", cal))
		if rec.Code != 200 {
			t.Fatalf("times: %d %s", rec.Code, rec.Body)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("Cache-Control = %q", cc)
		}
		r := decode[timesResp](t, rec.Body.Bytes())
		if got := [3]int64{r.Price.Base, r.Price.Fee, r.Price.Total}; got != want || r.Currency != "MKD" {
			t.Fatalf("cal %d price: %s", cal, rec.Body)
		}
		if r.Date != "2026-12-16" || r.TZ != "Europe/Skopje" || len(r.Slots) != 6 ||
			r.Slots[0].LocalStart != "17:00" || r.Slots[0].Start != "2026-12-16T16:00:00Z" || r.Slots[0].Daypart != "evening" {
			t.Fatalf("cal %d slots: %s", cal, rec.Body)
		}
	}

	// A day without open time: empty slots, still priced.
	rec := publicGet(e, "/shop/api/booking/times?product=7&calendar=1&date=2026-12-17")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"slots":[]`) {
		t.Fatalf("thursday: %d %s", rec.Code, rec.Body)
	}
	if rec := publicGet(e, "/shop/api/booking/times?product=7&calendar=1&date=2026-12-32"); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad date: %d %s", rec.Code, rec.Body)
	}
}

func TestBookingTimes_NotBookable(t *testing.T) {
	e, _ := bookingApp(t)
	seedBooking(t, e)
	for _, q := range []string{
		"product=7&calendar=3", "product=8&calendar=1", "product=x&calendar=1", "product=7",
	} {
		for _, path := range []string{"/shop/api/booking/times?date=2026-12-16&", "/shop/api/booking/days?month=2026-12&"} {
			rec := publicGet(e, path+q)
			if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"code":"not_bookable"`) {
				t.Fatalf("%s%s: %d %s", path, q, rec.Code, rec.Body)
			}
		}
	}
}

func TestBookingTimes_InvalidTZ(t *testing.T) {
	e, _ := bookingApp(t)
	seedBooking(t, e)
	for _, tz := range []string{"Mars/Base", "Local"} {
		for _, path := range []string{
			"/shop/api/booking/times?product=7&calendar=1&date=2026-12-16&tz=",
			"/shop/api/booking/days?product=7&calendar=1&month=2026-12&tz=",
		} {
			rec := publicGet(e, path+tz)
			if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"code":"invalid_time_zone"`) {
				t.Fatalf("%s%s: %d %s", path, tz, rec.Code, rec.Body)
			}
		}
	}
}

func TestBookingTimes_NoPrivateData(t *testing.T) {
	e, st := bookingApp(t)
	seedBooking(t, e)
	if _, err := st.DB.Exec(`INSERT INTO appointments (calendar_id, product_id, variant_id, start_utc, end_utc,
		block_end_utc, calendar_tz, duration_min, status, customer_name, customer_email, customer_phone, note,
		created_at, updated_at)
		VALUES (1, 7, 70, '2026-12-16T16:30:00Z', '2026-12-16T17:00:00Z', '2026-12-16T17:00:00Z',
		'Europe/Skopje', 30, 'confirmed', 'Ana Buyer', 'ana@example.com', '+38970000000', 'Secret note',
		'2026-12-01T09:00:00Z', '2026-12-01T09:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"/shop/api/booking/times?product=7&calendar=1&date=2026-12-16",
		"/shop/api/booking/days?product=7&calendar=1&month=2026-12",
	} {
		rec := publicGet(e, path)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		body := rec.Body.String()
		for _, bad := range []string{"title", "customer_", "note", "Private shift", "Ana", "ana@", "Secret"} {
			if strings.Contains(body, bad) {
				t.Fatalf("%s leaks %q: %s", path, bad, body)
			}
		}
	}
	// The confirmed appointment removed its own start.
	rec := publicGet(e, "/shop/api/booking/times?product=7&calendar=1&date=2026-12-16")
	if r := decode[timesResp](t, rec.Body.Bytes()); len(r.Slots) != 5 {
		t.Fatalf("slots: %s", rec.Body)
	}
}

type holdResp struct {
	LineID        int64  `json:"line_id"`
	AppointmentID int64  `json:"appointment_id"`
	Start         string `json:"start_utc"`
	End           string `json:"end_utc"`
	ExpiresAt     string `json:"expires_at"`
	Price         struct {
		Base  int64 `json:"base_minor"`
		Fee   int64 `json:"fee_minor"`
		Total int64 `json:"total_minor"`
	} `json:"price"`
	Cart cartResp `json:"cart"`
}

func holdBody(start, key string) map[string]any {
	return map[string]any{"product": 7, "calendar": 1, "start_utc": start, "tz": "Europe/Skopje", "client_key": key}
}

func TestHoldEndpoint_CreatesHoldAndCookie(t *testing.T) {
	e, _ := bookingApp(t)
	seedBooking(t, e)
	// The client's price fields are ignored.
	body := holdBody("2026-12-16T16:30:00Z", "first-attempt")
	body["price_minor"] = 1
	rec := shop(t, e, http.MethodPost, "/shop/api/booking/hold", body, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("hold: %d %s", rec.Code, rec.Body)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q", cc)
	}
	ck := cartCookie(rec)
	if ck == nil || ck.Path != "/shop" || !ck.HttpOnly {
		t.Fatalf("cookie = %+v", ck)
	}
	r := decode[holdResp](t, rec.Body.Bytes())
	if r.LineID == 0 || r.AppointmentID == 0 || r.Start != "2026-12-16T16:30:00Z" || r.End != "2026-12-16T17:00:00Z" ||
		r.ExpiresAt != "2026-12-01T09:10:00Z" || r.Price.Base != 120000 || r.Price.Fee != 30000 || r.Price.Total != 150000 {
		t.Fatalf("hold = %s", rec.Body)
	}
	if len(r.Cart.Items) != 1 || r.Cart.Items[0].LineID != r.LineID || r.Cart.Subtotal != 150000 {
		t.Fatalf("cart = %+v", r.Cart)
	}

	// A retry of the same attempt (same cookie and key) is the same hold.
	rec = shop(t, e, http.MethodPost, "/shop/api/booking/hold", holdBody("2026-12-16T16:30:00Z", "first-attempt"), ck)
	r2 := decode[holdResp](t, rec.Body.Bytes())
	if rec.Code != http.StatusCreated || r2.LineID != r.LineID || r2.AppointmentID != r.AppointmentID || len(r2.Cart.Items) != 1 {
		t.Fatalf("retry: %d %s", rec.Code, rec.Body)
	}
	if c2 := cartCookie(rec); c2 == nil || c2.Value != ck.Value {
		t.Fatalf("retry cookie = %+v", c2)
	}

	// Removing the line releases the time.
	rec = shop(t, e, http.MethodDelete, fmt.Sprintf("/shop/api/cart/lines/%d", r.LineID), nil, ck)
	if rec.Code != 200 || len(decodeCart(t, rec).Items) != 0 {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	rec = publicGet(e, "/shop/api/booking/times?product=7&calendar=1&date=2026-12-16&tz=Europe/Skopje")
	if !strings.Contains(rec.Body.String(), `"start_utc":"2026-12-16T16:30:00Z"`) {
		t.Fatalf("time not released: %s", rec.Body)
	}
	// Removing it again still answers with the cart.
	if rec := shop(t, e, http.MethodDelete, fmt.Sprintf("/shop/api/cart/lines/%d", r.LineID), nil, ck); rec.Code != 200 {
		t.Fatalf("second remove: %d %s", rec.Code, rec.Body)
	}
}

func TestHoldEndpoint_SlotTakenReturnsFreshSlots(t *testing.T) {
	e, _ := bookingApp(t)
	seedBooking(t, e)
	if rec := shop(t, e, http.MethodPost, "/shop/api/booking/hold", holdBody("2026-12-16T16:30:00Z", "buyer-one-key"), nil); rec.Code != 201 {
		t.Fatalf("first: %d %s", rec.Code, rec.Body)
	}
	rec := shop(t, e, http.MethodPost, "/shop/api/booking/hold", holdBody("2026-12-16T16:30:00Z", "buyer-two-key"), nil)
	if rec.Code != http.StatusConflict || cartCookie(rec) != nil {
		t.Fatalf("second: %d %s", rec.Code, rec.Body)
	}
	r := decode[struct {
		Code  string `json:"code"`
		Date  string `json:"date"`
		Slots []struct {
			LocalStart string `json:"local_start"`
		} `json:"slots"`
	}](t, rec.Body.Bytes())
	var got []string
	for _, s := range r.Slots {
		got = append(got, s.LocalStart)
	}
	want := []string{"17:00", "18:00", "18:30", "19:00", "19:30"}
	if r.Code != "slot_taken" || r.Date != "2026-12-16" || !reflect.DeepEqual(got, want) {
		t.Fatalf("409 = %s", rec.Body)
	}
}

func TestHoldEndpoint_Errors(t *testing.T) {
	e, _ := bookingApp(t)
	seedBooking(t, e)
	cases := []struct {
		name string
		body map[string]any
		code int
		err  string
	}{
		{"off grid", holdBody("2026-12-16T16:10:00Z", "off-grid-key"), 404, "not_bookable"},
		{"unknown product", map[string]any{"product": 9, "calendar": 1, "start_utc": "2026-12-16T16:00:00Z", "client_key": "unknown-prod"}, 404, "not_bookable"},
		{"short key", holdBody("2026-12-16T16:00:00Z", "short"), 422, "invalid_field"},
		{"bad start", holdBody("tomorrow", "bad-start-key"), 422, "invalid_field"},
		{"bad tz", map[string]any{"product": 7, "calendar": 1, "start_utc": "2026-12-16T16:00:00Z", "tz": "Mars/Base", "client_key": "bad-zone-key"}, 422, "invalid_time_zone"},
	}
	for _, tc := range cases {
		rec := shop(t, e, http.MethodPost, "/shop/api/booking/hold", tc.body, nil)
		if rec.Code != tc.code || !strings.Contains(rec.Body.String(), `"code":"`+tc.err+`"`) {
			t.Fatalf("%s: %d %s", tc.name, rec.Code, rec.Body)
		}
	}
	// A missing tz is the display zone.
	body := holdBody("2026-12-16T16:00:00Z", "no-zone-key")
	delete(body, "tz")
	if rec := shop(t, e, http.MethodPost, "/shop/api/booking/hold", body, nil); rec.Code != 201 {
		t.Fatalf("no tz: %d %s", rec.Code, rec.Body)
	}
}
