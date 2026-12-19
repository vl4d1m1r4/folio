package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"folio-commerce/internal/store"

	"github.com/labstack/echo/v4"
)

var orderClock = time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

// placeOrder puts 1 × variant 40 (120000 + 15000 shipping) through checkout
// for the buyer and returns the order.
func placeOrder(t *testing.T, st *store.Store, name, email string) store.Order {
	t.Helper()
	ctx := context.Background()
	cart, _, err := st.AddToNewCart(ctx, 40, 1, orderClock)
	if err != nil {
		t.Fatal(err)
	}
	o, err := st.PlaceOrder(ctx, cart, store.CheckoutInput{
		Lang: "en", Buyer: store.Buyer{Name: name, Email: email, Phone: "070000000"},
		Address:       store.Address{Line1: "Ul. 1", City: "Skopje", PostalCode: "1000", Country: "MK"},
		PaymentMethod: "cod", ExpectedTotalMinor: 135000, Now: orderClock,
	})
	if err != nil {
		t.Fatal(err)
	}
	return o
}

type listResp struct {
	Items []struct {
		ID            int64  `json:"id"`
		Number        int64  `json:"number"`
		Status        string `json:"status"`
		BuyerName     string `json:"buyer_name"`
		Email         string `json:"email"`
		TotalMinor    int64  `json:"total_minor"`
		Currency      string `json:"currency"`
		PaymentMethod string `json:"payment_method"`
		CreatedAt     string `json:"created_at"`
	} `json:"items"`
	Total int `json:"total"`
	Page  int `json:"page"`
	Limit int `json:"limit"`
}

func listOrders(t *testing.T, e *echo.Echo, query string) listResp {
	t.Helper()
	rec := internal(t, e, http.MethodGet, "/internal/admin/orders"+query, nil)
	if rec.Code != 200 {
		t.Fatalf("list %s: %d %s", query, rec.Code, rec.Body.String())
	}
	var r listResp
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func numbers(r listResp) []int64 {
	out := []int64{}
	for _, it := range r.Items {
		out = append(out, it.Number)
	}
	return out
}

func sameNumbers(a []int64, b ...int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestOrders_ListFilterSearch(t *testing.T) {
	e, st := checkoutApp(t)
	placeOrder(t, st, "Ana Petrova", "ana@example.com")
	b := placeOrder(t, st, "Марко Марковски", "marko@example.com")
	placeOrder(t, st, "Bob", "bob@mail.org")
	if _, err := st.ChangeStatus(context.Background(), b.ID, store.StatusCancelled, "", orderClock); err != nil {
		t.Fatal(err)
	}

	r := listOrders(t, e, "")
	if !sameNumbers(numbers(r), 1003, 1002, 1001) || r.Total != 3 || r.Page != 1 || r.Limit != 20 {
		t.Fatalf("all: %v %+v", numbers(r), r)
	}
	it := r.Items[2]
	if it.ID == 0 || it.Status != "awaiting_fulfillment" || it.BuyerName != "Ana Petrova" || it.Email != "ana@example.com" ||
		it.TotalMinor != 135000 || it.Currency != "MKD" || it.PaymentMethod != "cod" || it.CreatedAt != "2026-12-08T12:00:00Z" {
		t.Fatalf("item %+v", it)
	}
	cases := map[string][]int64{
		"?status=cancelled":                 {1002},
		"?status=awaiting_fulfillment":      {1003, 1001},
		"?q=1002":                           {1002},
		"?q=ANA":                            {1001},
		"?q=%D0%BC%D0%B0%D1%80%D0%BA%D0%BE": {1002}, // "марко", the name is "Марко …"
		"?q=Example.COM":                    {1002, 1001},
		"?q=example.com&status=cancelled":   {1002},
		"?q=1004":                           {},
		"?q=100":                            {}, // a number matches exactly, never as a prefix
		"?q=%25":                            {}, // LIKE wildcards are literal
	}
	for q, want := range cases {
		if got := listOrders(t, e, q); !sameNumbers(numbers(got), want...) || got.Total != len(want) {
			t.Errorf("%s: got %v total %d, want %v", q, numbers(got), got.Total, want)
		}
	}
	r = listOrders(t, e, "?limit=1&page=2")
	if !sameNumbers(numbers(r), 1002) || r.Total != 3 || r.Page != 2 || r.Limit != 1 {
		t.Fatalf("page 2: %v %+v", numbers(r), r)
	}
	r = listOrders(t, e, "?q=example&limit=1&page=2")
	if !sameNumbers(numbers(r), 1001) || r.Total != 2 {
		t.Fatalf("search page 2: %v %+v", numbers(r), r)
	}
	expectError(t, internal(t, e, http.MethodGet, "/internal/admin/orders?status=lost", nil), 400, "invalid_status")
}

func TestOrderDetail(t *testing.T) {
	e, st := checkoutApp(t)
	o := placeOrder(t, st, "Ana", "ana@example.com")
	rec := internal(t, e, http.MethodGet, "/internal/admin/orders/"+strconv.FormatInt(o.ID, 10), nil)
	m := decodeBody(t, rec)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	for _, k := range []string{"id", "number", "token", "status", "lang", "currency", "payment_method", "created_at",
		"buyer", "address", "note", "shipping_zone", "lines", "subtotal_minor", "shipping_minor", "shipping_vat_minor",
		"vat_total_minor", "total_minor", "internal_note", "paid_at", "events"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing %s", k)
		}
	}
	line := m["lines"].([]any)[0].(map[string]any)
	for _, k := range []string{"vat_rate_bp", "vat_minor", "variant_id"} {
		if _, ok := line[k]; !ok {
			t.Errorf("line missing %s", k)
		}
	}
	evs := m["events"].([]any)
	ev := evs[0].(map[string]any)
	if len(evs) != 1 || ev["from_status"] != nil || ev["to_status"] != "awaiting_fulfillment" || ev["note"] != "" ||
		ev["created_at"] != "2026-12-08T12:00:00Z" {
		t.Fatalf("events %v", evs)
	}
	expectError(t, internal(t, e, http.MethodGet, "/internal/admin/orders/999", nil), 404, "not_found")
	expectError(t, internal(t, e, http.MethodGet, "/internal/admin/orders/x", nil), 400, "invalid_id")
}

func setStatus(t *testing.T, e *echo.Echo, id int64, status string) map[string]any {
	t.Helper()
	rec := internal(t, e, http.MethodPost, "/internal/admin/orders/"+strconv.FormatInt(id, 10)+"/status",
		map[string]any{"status": status, "note": "n"})
	if rec.Code != 200 {
		t.Fatalf("%s: %d %s", status, rec.Code, rec.Body.String())
	}
	return decodeBody(t, rec)
}

func TestStatusTransitions(t *testing.T) {
	e, st := checkoutApp(t)

	a := placeOrder(t, st, "Ana", "ana@example.com")
	m := setStatus(t, e, a.ID, "shipped")
	if m["status"] != "shipped" || len(m["events"].([]any)) != 2 {
		t.Fatalf("shipped: %v", m)
	}
	m = setStatus(t, e, a.ID, "completed")
	if m["status"] != "completed" || m["paid_at"] == nil {
		t.Fatalf("completed: %v", m)
	}
	m = setStatus(t, e, a.ID, "refunded")
	if m["status"] != "refunded" || len(m["events"].([]any)) != 4 {
		t.Fatalf("refunded: %v", m)
	}

	b := placeOrder(t, st, "Bob", "bob@example.com")
	if m := setStatus(t, e, b.ID, "cancelled"); m["status"] != "cancelled" {
		t.Fatalf("cancelled: %v", m)
	}

	c := placeOrder(t, st, "Cid", "cid@example.com")
	setStatus(t, e, c.ID, "shipped")
	path := "/internal/admin/orders/" + strconv.FormatInt(c.ID, 10) + "/status"
	m = expectError(t, internal(t, e, http.MethodPost, path, map[string]any{"status": "cancelled"}), 422, "invalid_transition")
	if m["error"] != "cannot change status from shipped to cancelled" {
		t.Fatalf("message %v", m["error"])
	}
	setStatus(t, e, c.ID, "completed")
	m = expectError(t, internal(t, e, http.MethodPost, path, map[string]any{"status": "shipped"}), 422, "invalid_transition")
	if m["error"] != "cannot change status from completed to shipped" {
		t.Fatalf("message %v", m["error"])
	}
	expectError(t, internal(t, e, http.MethodPost, path, map[string]any{"status": "lost"}), 422, "invalid_transition")
	expectError(t, internal(t, e, http.MethodPost, "/internal/admin/orders/999/status",
		map[string]any{"status": "shipped"}), 404, "not_found")
	expectError(t, internal(t, e, http.MethodPost, path, "{"), 400, "invalid_json")
}

func TestOrderNote(t *testing.T) {
	e, st := checkoutApp(t)
	o := placeOrder(t, st, "Ana", "ana@example.com")
	path := "/internal/admin/orders/" + strconv.FormatInt(o.ID, 10) + "/note"
	rec := internal(t, e, http.MethodPut, path, map[string]any{"internal_note": "  call first "})
	m := decodeBody(t, rec)
	if rec.Code != 200 || m["internal_note"] != "call first" || m["events"] == nil {
		t.Fatalf("%d %v", rec.Code, m)
	}
	long := make([]byte, 5001)
	for i := range long {
		long[i] = 'x'
	}
	expectError(t, internal(t, e, http.MethodPut, path, map[string]any{"internal_note": string(long)}), 422, "invalid_field")
	expectError(t, internal(t, e, http.MethodPut, "/internal/admin/orders/999/note",
		map[string]any{"internal_note": "x"}), 404, "not_found")
}

func TestSettings_RateBounds(t *testing.T) {
	e, _ := newTestApp(t)
	rec := internal(t, e, http.MethodGet, "/internal/admin/settings", nil)
	if rec.Code != 200 || rec.Body.String() != `{"shipping_vat_rate_bp":1800,"cod_enabled":true,"bank_transfer_enabled":false,"currency":"MKD"}`+"\n" {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}
	for _, bad := range []int{-1, 10001} {
		expectError(t, internal(t, e, http.MethodPut, "/internal/admin/settings",
			map[string]any{"shipping_vat_rate_bp": bad, "cod_enabled": true}), 422, "invalid_rate")
	}
	for _, ok := range []int{0, 10000} {
		rec = internal(t, e, http.MethodPut, "/internal/admin/settings",
			map[string]any{"shipping_vat_rate_bp": ok, "cod_enabled": false, "currency": "EUR"})
		m := decodeBody(t, rec)
		if rec.Code != 200 || m["shipping_vat_rate_bp"] != float64(ok) || m["cod_enabled"] != false || m["currency"] != "MKD" {
			t.Fatalf("put %d: %d %v", ok, rec.Code, m)
		}
	}
	rec = internal(t, e, http.MethodGet, "/internal/admin/settings", nil)
	if rec.Body.String() != `{"shipping_vat_rate_bp":10000,"cod_enabled":false,"bank_transfer_enabled":false,"currency":"MKD"}`+"\n" {
		t.Fatalf("after: %s", rec.Body.String())
	}
	expectError(t, internal(t, e, http.MethodPut, "/internal/admin/settings", map[string]any{"cod_enabled": true}),
		422, "invalid_rate")
	expectError(t, internal(t, e, http.MethodPut, "/internal/admin/settings", "{"), 400, "invalid_json")
}

func TestZones_Validation(t *testing.T) {
	e, _ := newTestApp(t)
	valid := func() map[string]any {
		return map[string]any{"name": "Balkans", "countries": []string{"AL", "RS"}, "rate_minor": 30000,
			"free_over_minor": nil, "sort": 1}
	}
	bad := map[string]func(map[string]any){
		"name":            func(z map[string]any) { z["name"] = "  " },
		"countries":       func(z map[string]any) { z["countries"] = []string{} },
		"rate_minor":      func(z map[string]any) { z["rate_minor"] = -1 },
		"free_over_minor": func(z map[string]any) { z["free_over_minor"] = -5 },
	}
	for field, mut := range bad {
		z := valid()
		mut(z)
		m := expectError(t, internal(t, e, http.MethodPost, "/internal/admin/zones", z), 422, "invalid_field")
		if m["field"] != field {
			t.Errorf("%s: field %v", field, m["field"])
		}
	}
	for _, cs := range [][]string{{"mk"}, {"MKD"}, {"MK", ""}, {"M1"}} {
		z := valid()
		z["countries"] = cs
		if m := expectError(t, internal(t, e, http.MethodPost, "/internal/admin/zones", z), 422, "invalid_field"); m["field"] != "countries" {
			t.Errorf("%v: field %v", cs, m["field"])
		}
	}

	rec := internal(t, e, http.MethodPost, "/internal/admin/zones", valid())
	var z store.Zone
	if rec.Code != 201 || json.Unmarshal(rec.Body.Bytes(), &z) != nil || z.ID == 0 || z.Name != "Balkans" ||
		len(z.Countries) != 2 || z.RateMinor != 30000 || z.FreeOverMinor != nil || z.Sort != 1 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	id := strconv.FormatInt(z.ID, 10)
	upd := valid()
	upd["name"], upd["free_over_minor"] = " Balkans West ", 300000
	rec = internal(t, e, http.MethodPut, "/internal/admin/zones/"+id, upd)
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &z) != nil || z.Name != "Balkans West" ||
		z.FreeOverMinor == nil || *z.FreeOverMinor != 300000 {
		t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
	}
	upd["name"] = ""
	expectError(t, internal(t, e, http.MethodPut, "/internal/admin/zones/"+id, upd), 422, "invalid_field")
	expectError(t, internal(t, e, http.MethodPut, "/internal/admin/zones/999", valid()), 404, "not_found")

	rec = internal(t, e, http.MethodGet, "/internal/admin/zones", nil)
	var zs []store.Zone
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &zs) != nil || len(zs) != 2 || zs[1].Name != "Balkans West" {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	if rec := internal(t, e, http.MethodDelete, "/internal/admin/zones/"+id, nil); rec.Code != 204 {
		t.Fatalf("delete: %d", rec.Code)
	}
	expectError(t, internal(t, e, http.MethodDelete, "/internal/admin/zones/"+id, nil), 404, "not_found")
}

// A country belongs to one zone: checkout uses the first zone listing it, so
// a second one would never apply.
func TestZones_CountryInOneZoneOnly(t *testing.T) {
	e, _ := newTestApp(t)
	// The seeded "North Macedonia" zone already has MK.
	m := expectError(t, internal(t, e, http.MethodPost, "/internal/admin/zones",
		map[string]any{"name": "Macedonia", "countries": []string{"MK"}, "rate_minor": 15000, "sort": 1}), 422, "invalid_field")
	if m["field"] != "countries" || !strings.Contains(fmt.Sprint(m["error"]), `"North Macedonia"`) {
		t.Fatalf("overlap: %v", m)
	}
	expectError(t, internal(t, e, http.MethodPost, "/internal/admin/zones",
		map[string]any{"name": "Twice", "countries": []string{"AL", "AL"}, "rate_minor": 1, "sort": 1}), 422, "invalid_field")

	rec := internal(t, e, http.MethodPost, "/internal/admin/zones",
		map[string]any{"name": "Balkans", "countries": []string{"AL", "RS"}, "rate_minor": 30000, "sort": 1})
	var z store.Zone
	if rec.Code != 201 || json.Unmarshal(rec.Body.Bytes(), &z) != nil {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	id := strconv.FormatInt(z.ID, 10)
	// Updating a zone with its own countries is fine; taking MK is not.
	if rec := internal(t, e, http.MethodPut, "/internal/admin/zones/"+id,
		map[string]any{"name": "Balkans", "countries": []string{"AL", "RS"}, "rate_minor": 25000, "sort": 1}); rec.Code != 200 {
		t.Fatalf("self update: %d %s", rec.Code, rec.Body.String())
	}
	expectError(t, internal(t, e, http.MethodPut, "/internal/admin/zones/"+id,
		map[string]any{"name": "Balkans", "countries": []string{"AL", "MK"}, "rate_minor": 25000, "sort": 1}), 422, "invalid_field")
}

func TestAdminMarkPaid(t *testing.T) {
	e, st, now := clockedBookingApp(t)
	ck, _ := holdLine(t, e, "2026-12-16T16:30:00Z", "mark-paid-key", nil)
	rec := checkout(t, e, bookingCheckoutBody(150000), ck)
	if rec.Code != http.StatusCreated {
		t.Fatalf("checkout: %d %s", rec.Code, rec.Body)
	}
	var id int64
	if err := st.DB.QueryRow(`SELECT id FROM orders`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Hour)
	path := "/internal/admin/orders/" + strconv.FormatInt(id, 10) + "/paid"
	type paidResp struct {
		ID            int64   `json:"id"`
		PaidAt        *string `json:"paid_at"`
		PaymentReview bool    `json:"payment_review"`
		Lines         []struct {
			Appointment *struct {
				Status string `json:"status"`
			} `json:"appointment"`
		} `json:"lines"`
		Events []any `json:"events"`
	}
	rec = internal(t, e, http.MethodPost, path, nil)
	r := decode[paidResp](t, rec.Body.Bytes())
	if rec.Code != 200 || r.ID != id || r.PaidAt == nil || *r.PaidAt != "2026-12-01T10:00:00Z" || r.PaymentReview ||
		len(r.Lines) != 1 || r.Lines[0].Appointment == nil || r.Lines[0].Appointment.Status != "confirmed" ||
		r.Events == nil {
		t.Fatalf("paid: %d %s", rec.Code, rec.Body)
	}
	*now = now.Add(time.Hour)
	rec = internal(t, e, http.MethodPost, path, nil)
	if r := decode[paidResp](t, rec.Body.Bytes()); rec.Code != 200 || *r.PaidAt != "2026-12-01T10:00:00Z" {
		t.Fatalf("again: %d %s", rec.Code, rec.Body)
	}
	if n := count(t, st, `SELECT COUNT(*) FROM outbox WHERE type = 'order.paid'`); n != 1 {
		t.Fatalf("order.paid events = %d", n)
	}
	expectError(t, internal(t, e, http.MethodPost, "/internal/admin/orders/999/paid", nil), 404, "not_found")
	expectError(t, internal(t, e, http.MethodPost, "/internal/admin/orders/x/paid", nil), 400, "invalid_id")
}

func TestAdminSetStatus_UnpaidBooking409(t *testing.T) {
	e, st, _ := clockedBookingApp(t)
	ck, _ := holdLine(t, e, "2026-12-16T16:30:00Z", "unpaid-409-key", nil)
	if rec := checkout(t, e, bookingCheckoutBody(150000), ck); rec.Code != http.StatusCreated {
		t.Fatalf("checkout: %d %s", rec.Code, rec.Body)
	}
	var id int64
	st.DB.QueryRow(`SELECT id FROM orders`).Scan(&id)
	path := "/internal/admin/orders/" + strconv.FormatInt(id, 10)
	m := expectError(t, internal(t, e, http.MethodPost, path+"/status", map[string]any{"status": "completed"}),
		409, "payment_required")
	if m["error"] != "mark the order paid before shipping or completing it" {
		t.Fatalf("message %v", m["error"])
	}
	if rec := internal(t, e, http.MethodPost, path+"/paid", nil); rec.Code != 200 {
		t.Fatalf("paid: %d %s", rec.Code, rec.Body)
	}
	if m := setStatus(t, e, id, "completed"); m["status"] != "completed" {
		t.Fatalf("completed: %v", m)
	}
}
