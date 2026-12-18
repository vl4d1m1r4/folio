package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"folio-commerce/internal/api"
	"folio-commerce/internal/db"
	"folio-commerce/internal/payments"
	"folio-commerce/internal/store"

	"github.com/labstack/echo/v4"
)

type publicLine struct {
	Title     string `json:"title"`
	SKU       string `json:"sku"`
	Qty       int    `json:"qty"`
	Unit      int64  `json:"unit_price_minor"`
	LineTotal int64  `json:"line_total_minor"`
}

type publicOrder struct {
	Number        int64        `json:"number"`
	Token         string       `json:"token"`
	Status        string       `json:"status"`
	Lang          string       `json:"lang"`
	Currency      string       `json:"currency"`
	PaymentMethod string       `json:"payment_method"`
	CreatedAt     string       `json:"created_at"`
	Lines         []publicLine `json:"lines"`
	Subtotal      int64        `json:"subtotal_minor"`
	Shipping      int64        `json:"shipping_minor"`
	VATTotal      int64        `json:"vat_total_minor"`
	Total         int64        `json:"total_minor"`
}

// checkoutApp seeds variants 40 and 41 (120000 each, 18 % VAT; 40 has an mk
// title) and sets the MK zone to 15000 with no free-shipping threshold.
func checkoutApp(t *testing.T) (*echo.Echo, *store.Store) {
	t.Helper()
	e, st := newTestApp(t)
	seedCheckout(t, e, st)
	return e, st
}

func seedCheckout(t *testing.T, e *echo.Echo, st *store.Store) {
	t.Helper()
	v := variant(40, "TEE-M")
	v["titles"] = map[string]string{"en": "Tee — M", "mk": "Маица — M"}
	putProduct(t, e, v, variant(41, "TEE-L"))
	if _, err := st.DB.Exec(`UPDATE shipping_zones SET rate_minor = 15000, free_over_minor = NULL`); err != nil {
		t.Fatal(err)
	}
}

func checkoutBody(total int64) map[string]any {
	return map[string]any{
		"lang":    "mk",
		"buyer":   map[string]any{"name": "Ana", "email": "ana@example.com", "phone": "+38970000000"},
		"address": map[string]any{"line1": "Ul. 1", "line2": "", "city": "Skopje", "postal_code": "1000", "country": "MK"},
		"note":    "", "payment_method": "cod", "expected_total_minor": total,
	}
}

// fillCart adds qty of variant to a new cart and returns its cookie.
func fillCart(t *testing.T, e *echo.Echo, variantID int64, qty int) *http.Cookie {
	t.Helper()
	rec := shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": variantID, "qty": qty}, nil)
	if rec.Code != 200 {
		t.Fatalf("add: %d %s", rec.Code, rec.Body.String())
	}
	return cartCookie(rec)
}

func checkout(t *testing.T, e *echo.Echo, body map[string]any, ck *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	return shop(t, e, http.MethodPost, "/shop/api/checkout", body, ck)
}

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return m
}

func decodeDone(t *testing.T, rec *httptest.ResponseRecorder) publicOrder {
	t.Helper()
	var r struct {
		Kind  string      `json:"kind"`
		Order publicOrder `json:"order"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil || r.Kind != "done" {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return r.Order
}

func expectError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) map[string]any {
	t.Helper()
	m := decodeBody(t, rec)
	if rec.Code != status || m["code"] != code {
		t.Fatalf("want %d %s, got %d %s", status, code, rec.Code, rec.Body.String())
	}
	return m
}

func count(t *testing.T, st *store.Store, q string, args ...any) int {
	t.Helper()
	var n int
	if err := st.DB.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestCheckout_Options(t *testing.T) {
	e, st := checkoutApp(t)
	st.DB.Exec(`UPDATE shipping_zones SET free_over_minor = 300000`)
	st.DB.Exec(`INSERT INTO shipping_zones (name, countries, rate_minor, sort) VALUES ('Neighbours', 'AL,MK,RS', 40000, 1)`)
	rec := shop(t, e, http.MethodGet, "/shop/api/checkout/options?lang=en", nil, nil)
	want := `{"currency":"MKD","countries":["MK","AL","RS"],"zones":[` +
		`{"id":1,"name":"North Macedonia","countries":["MK"],"rate_minor":15000,"free_over_minor":300000},` +
		`{"id":2,"name":"Neighbours","countries":["AL","MK","RS"],"rate_minor":40000,"free_over_minor":null}],` +
		`"payment_methods":["cod"],"needs_shipping":true}` + "\n"
	if rec.Code != 200 || rec.Body.String() != want {
		t.Fatalf("options: %d %s", rec.Code, rec.Body.String())
	}
	st.DB.Exec(`UPDATE settings SET value = 'false' WHERE key = 'cod_enabled'`)
	rec = shop(t, e, http.MethodGet, "/shop/api/checkout/options", nil, nil)
	if !strings.Contains(rec.Body.String(), `"payment_methods":[]`) {
		t.Fatalf("closed: %s", rec.Body.String())
	}
}

func TestCheckout_COD_CreatesOrder(t *testing.T) {
	e, st := checkoutApp(t)
	internal(t, e, http.MethodPut, "/internal/admin/stock/40", map[string]any{"track_stock": true, "on_hand": 10})
	ck := fillCart(t, e, 40, 3)
	rec := checkout(t, e, checkoutBody(375000), ck)
	if rec.Code != 201 {
		t.Fatalf("checkout: %d %s", rec.Code, rec.Body.String())
	}
	o := decodeDone(t, rec)
	if o.Number != 1001 || o.Status != "awaiting_fulfillment" || o.Lang != "mk" || o.Currency != "MKD" ||
		o.PaymentMethod != "cod" || o.Token == "" || o.CreatedAt == "" {
		t.Fatalf("order = %+v", o)
	}
	if len(o.Lines) != 1 || o.Lines[0] != (publicLine{"Маица — M", "TEE-M", 3, 120000, 360000}) {
		t.Fatalf("lines = %+v", o.Lines)
	}
	if o.Subtotal != 360000 || o.Shipping != 15000 || o.VATTotal != 57203 || o.Total != 375000 {
		t.Fatalf("totals = %+v", o)
	}
	if r := decodeCart(t, shop(t, e, http.MethodGet, "/shop/api/cart", nil, ck)); len(r.Items) != 0 {
		t.Fatalf("cart not emptied: %+v", r)
	}
	if n := count(t, st, `SELECT reserved FROM stock WHERE variant_id = 40`); n != 3 {
		t.Fatalf("reserved = %d", n)
	}
	if n := count(t, st, `SELECT COUNT(*) FROM outbox WHERE type = 'order.created'`); n != 1 {
		t.Fatalf("outbox rows = %d", n)
	}
	// The emptied cart cannot check out again.
	expectError(t, checkout(t, e, checkoutBody(375000), ck), 422, "cart_empty")

	ck2 := fillCart(t, e, 41, 1)
	rec = checkout(t, e, checkoutBody(135000), ck2)
	if rec.Code != 201 || decodeDone(t, rec).Number != 1002 {
		t.Fatalf("second: %d %s", rec.Code, rec.Body.String())
	}
	if n := count(t, st, `SELECT COUNT(*) FROM outbox WHERE type = 'order.created'`); n != 2 {
		t.Fatalf("outbox rows = %d", n)
	}
}

func TestCheckout_Totals(t *testing.T) {
	e, st := checkoutApp(t)
	st.DB.Exec(`UPDATE shipping_zones SET free_over_minor = 300000`)
	ck := fillCart(t, e, 40, 3)
	expectError(t, checkout(t, e, checkoutBody(375000), ck), 409, "cart_changed")
	o := decodeDone(t, checkout(t, e, checkoutBody(360000), ck))
	if o.Subtotal != 360000 || o.Shipping != 0 || o.VATTotal != 54915 || o.Total != 360000 {
		t.Fatalf("free shipping = %+v", o)
	}

	st.DB.Exec(`UPDATE shipping_zones SET free_over_minor = NULL`)
	ck = fillCart(t, e, 40, 3)
	o = decodeDone(t, checkout(t, e, checkoutBody(375000), ck))
	if o.Subtotal != 360000 || o.Shipping != 15000 || o.VATTotal != 57203 || o.Total != 375000 {
		t.Fatalf("paid shipping = %+v", o)
	}
	var shipVAT int64
	st.DB.QueryRow(`SELECT shipping_vat_minor FROM orders WHERE number = ?`, o.Number).Scan(&shipVAT)
	if shipVAT != 2288 {
		t.Fatalf("shipping VAT = %d", shipVAT)
	}
}

func TestCheckout_TotalMismatch(t *testing.T) {
	e, st := checkoutApp(t)
	internal(t, e, http.MethodPut, "/internal/admin/stock/40", map[string]any{"track_stock": true, "on_hand": 10})
	ck := fillCart(t, e, 40, 3)
	m := expectError(t, checkout(t, e, checkoutBody(1), ck), 409, "cart_changed")
	cart, ok := m["cart"].(map[string]any)
	if !ok || cart["subtotal_minor"] != float64(360000) || len(cart["items"].([]any)) != 1 {
		t.Fatalf("cart = %v", m["cart"])
	}
	if count(t, st, `SELECT COUNT(*) FROM orders`) != 0 || count(t, st, `SELECT reserved FROM stock WHERE variant_id = 40`) != 0 ||
		count(t, st, `SELECT COUNT(*) FROM outbox`) != 0 || count(t, st, `SELECT COUNT(*) FROM cart_items`) != 1 {
		t.Fatal("a mismatched checkout changed state")
	}
	// A price change since the cart was read is also a mismatch.
	v := variant(40, "TEE-M")
	v["price_minor"] = 130000
	putProduct(t, e, v, variant(41, "TEE-L"))
	m = expectError(t, checkout(t, e, checkoutBody(375000), ck), 409, "cart_changed")
	if m["cart"].(map[string]any)["subtotal_minor"] != float64(390000) {
		t.Fatalf("cart = %v", m["cart"])
	}
	if rec := checkout(t, e, checkoutBody(405000), ck); rec.Code != 201 {
		t.Fatalf("new total: %d %s", rec.Code, rec.Body.String())
	}
}

func TestCheckout_UnavailableLine(t *testing.T) {
	e, st := checkoutApp(t)
	ck := fillCart(t, e, 40, 1)
	shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 41, "qty": 1}, ck)
	v := variant(41, "TEE-L")
	v["enabled"] = false
	putProduct(t, e, variant(40, "TEE-M"), v)
	expectError(t, checkout(t, e, checkoutBody(135000), ck), 409, "unavailable")
	// Only unavailable lines left: the cart counts as empty.
	shop(t, e, http.MethodDelete, "/shop/api/cart/items/40", nil, ck)
	expectError(t, checkout(t, e, checkoutBody(15000), ck), 422, "cart_empty")
	// No cart at all.
	expectError(t, checkout(t, e, checkoutBody(0), nil), 422, "cart_empty")
	if count(t, st, `SELECT COUNT(*) FROM orders`) != 0 {
		t.Fatal("order created")
	}
}

func TestCheckout_NoShipping(t *testing.T) {
	e, _ := checkoutApp(t)
	ck := fillCart(t, e, 40, 1)
	b := checkoutBody(135000)
	b["address"].(map[string]any)["country"] = "DE"
	expectError(t, checkout(t, e, b, ck), 422, "no_shipping")
}

func TestCheckout_ShopClosed(t *testing.T) {
	e, st := checkoutApp(t)
	ck := fillCart(t, e, 40, 1)
	b := checkoutBody(135000)
	b["payment_method"] = "card"
	expectError(t, checkout(t, e, b, ck), 422, "method_unavailable")
	st.DB.Exec(`UPDATE settings SET value = 'false' WHERE key = 'cod_enabled'`)
	expectError(t, checkout(t, e, checkoutBody(135000), ck), 422, "shop_closed")
	if count(t, st, `SELECT COUNT(*) FROM orders`) != 0 {
		t.Fatal("order created")
	}
}

func TestCheckout_InvalidFields(t *testing.T) {
	e, _ := checkoutApp(t)
	ck := fillCart(t, e, 40, 1)
	cases := []struct {
		field string
		set   func(b map[string]any)
	}{
		{"name", func(b map[string]any) { b["buyer"].(map[string]any)["name"] = "  " }},
		{"email", func(b map[string]any) { b["buyer"].(map[string]any)["email"] = "ana@example" }},
		{"email", func(b map[string]any) { b["buyer"].(map[string]any)["email"] = "a na@example.com" }},
		{"phone", func(b map[string]any) { b["buyer"].(map[string]any)["phone"] = "" }},
		{"line1", func(b map[string]any) { b["address"].(map[string]any)["line1"] = "" }},
		{"city", func(b map[string]any) { b["address"].(map[string]any)["city"] = "" }},
		{"postal_code", func(b map[string]any) { b["address"].(map[string]any)["postal_code"] = "" }},
		{"country", func(b map[string]any) { b["address"].(map[string]any)["country"] = "mk" }},
		{"country", func(b map[string]any) { b["address"].(map[string]any)["country"] = "MKD" }},
		{"lang", func(b map[string]any) { b["lang"] = "" }},
		{"lang", func(b map[string]any) { b["lang"] = strings.Repeat("x", 11) }},
		{"name", func(b map[string]any) { b["buyer"].(map[string]any)["name"] = strings.Repeat("x", 201) }},
		{"note", func(b map[string]any) { b["note"] = strings.Repeat("x", 1001) }},
	}
	for _, tc := range cases {
		b := checkoutBody(135000)
		tc.set(b)
		m := expectError(t, checkout(t, e, b, ck), 422, "invalid_field")
		if m["field"] != tc.field {
			t.Errorf("%s: field = %v", tc.field, m["field"])
		}
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/shop/api/checkout", bytes.NewBufferString("{"))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(ck)
	e.ServeHTTP(rec, req)
	expectError(t, rec, 400, "invalid_json")
}

func TestCheckout_InsufficientStock(t *testing.T) {
	e, st := checkoutApp(t)
	internal(t, e, http.MethodPut, "/internal/admin/stock/40", map[string]any{"track_stock": true, "on_hand": 3})
	ck := fillCart(t, e, 40, 3)
	internal(t, e, http.MethodPut, "/internal/admin/stock/40", map[string]any{"track_stock": true, "on_hand": 2})
	m := expectError(t, checkout(t, e, checkoutBody(375000), ck), 409, "insufficient_stock")
	if m["variant_id"] != float64(40) || m["available"] != float64(2) {
		t.Fatalf("body = %v", m)
	}
	if count(t, st, `SELECT COUNT(*) FROM orders`) != 0 || count(t, st, `SELECT reserved FROM stock WHERE variant_id = 40`) != 0 {
		t.Fatal("state changed")
	}
}

func TestCheckout_ConcurrentLastItem(t *testing.T) {
	e, st := checkoutApp(t) // file DB in t.TempDir()
	internal(t, e, http.MethodPut, "/internal/admin/stock/40", map[string]any{"track_stock": true, "on_hand": 1})
	cookies := []*http.Cookie{fillCart(t, e, 40, 1), fillCart(t, e, 40, 1)}

	recs := make([]*httptest.ResponseRecorder, len(cookies))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, ck := range cookies {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var buf bytes.Buffer
			json.NewEncoder(&buf).Encode(checkoutBody(135000))
			req := httptest.NewRequest(http.MethodPost, "/shop/api/checkout", &buf)
			req.Header.Set("Content-Type", "application/json")
			req.AddCookie(ck)
			rec := httptest.NewRecorder()
			<-start
			e.ServeHTTP(rec, req)
			recs[i] = rec
		}()
	}
	close(start)
	wg.Wait()

	codes := map[int]int{}
	for _, rec := range recs {
		codes[rec.Code]++
		if rec.Code == 409 {
			expectError(t, rec, 409, "insufficient_stock")
		}
	}
	if codes[201] != 1 || codes[409] != 1 {
		t.Fatalf("codes = %v (%s | %s)", codes, recs[0].Body.String(), recs[1].Body.String())
	}
	if n := count(t, st, `SELECT reserved FROM stock WHERE variant_id = 40`); n != 1 {
		t.Fatalf("reserved = %d", n)
	}
	if n := count(t, st, `SELECT COUNT(*) FROM orders`); n != 1 {
		t.Fatalf("orders = %d", n)
	}
}

func TestOrderByToken(t *testing.T) {
	e, _ := checkoutApp(t)
	ck := fillCart(t, e, 40, 3)
	b := checkoutBody(375000)
	b["note"] = "leave at the door"
	o := decodeDone(t, checkout(t, e, b, ck))

	rec := shop(t, e, http.MethodGet, "/shop/api/orders/"+o.Token, nil, nil)
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}
	var got publicOrder
	json.Unmarshal(rec.Body.Bytes(), &got)
	if got.Number != 1001 || got.Token != o.Token || got.Total != 375000 || len(got.Lines) != 1 {
		t.Fatalf("order = %+v", got)
	}
	body := rec.Body.String()
	for _, secret := range []string{"ana@example.com", "+38970000000", "Ul. 1", "Skopje", "1000\"", "leave at the door", `"id"`, "vat_rate_bp", "variant_id"} {
		if strings.Contains(body, secret) {
			t.Errorf("public order leaks %q: %s", secret, body)
		}
	}
	expectError(t, shop(t, e, http.MethodGet, "/shop/api/orders/nope", nil, nil), 404, "not_found")
}

func TestCheckout_InvalidFields_AtCapsPass(t *testing.T) {
	e, _ := checkoutApp(t)
	ck := fillCart(t, e, 40, 1)
	b := checkoutBody(135000)
	b["note"] = strings.Repeat("ж", 1000) // characters, not bytes
	b["buyer"].(map[string]any)["name"] = strings.Repeat("x", 200)
	if rec := checkout(t, e, b, ck); rec.Code != 201 {
		t.Fatalf("at caps: %d %s", rec.Code, rec.Body.String())
	}
}

// A sold-out tracked line: the cart leaves it out of its subtotal, so a buyer
// who checks out with the cart's total must get insufficient_stock, not an
// endless cart_changed.
func TestCheckout_SoldOutLineReportsStock(t *testing.T) {
	e, st := checkoutApp(t)
	internal(t, e, http.MethodPut, "/internal/admin/stock/40", map[string]any{"track_stock": true, "on_hand": 1})
	first, second := fillCart(t, e, 40, 1), fillCart(t, e, 40, 1)
	if rec := checkout(t, e, checkoutBody(135000), first); rec.Code != 201 {
		t.Fatalf("first: %d %s", rec.Code, rec.Body.String())
	}
	r := decodeCart(t, shop(t, e, http.MethodGet, "/shop/api/cart", nil, second))
	m := expectError(t, checkout(t, e, checkoutBody(r.Subtotal+15000), second), 409, "insufficient_stock")
	if m["variant_id"] != float64(40) || m["available"] != float64(0) {
		t.Fatalf("body = %v", m)
	}
	if n := count(t, st, `SELECT COUNT(*) FROM orders`); n != 1 {
		t.Fatalf("orders = %d", n)
	}
	if n := count(t, st, `SELECT reserved FROM stock WHERE variant_id = 40`); n != 1 {
		t.Fatalf("reserved = %d", n)
	}
}

// clockedBookingApp is bookingApp with a clock the test can move, seeded with
// the booking vector and bank transfer enabled.
func clockedBookingApp(t *testing.T) (*echo.Echo, *store.Store, *time.Time) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	st := store.New(d)
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	e := api.New(st, api.Config{Secret: secret, Now: func() time.Time { return now }})
	seedBooking(t, e)
	rec := internal(t, e, http.MethodPut, "/internal/admin/settings",
		map[string]any{"shipping_vat_rate_bp": 1800, "bank_transfer_enabled": true})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"bank_transfer_enabled":true`) {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body)
	}
	return e, st, &now
}

// holdLine holds a slot of product 7 on calendar 1 and returns the cookie
// and the line id.
func holdLine(t *testing.T, e *echo.Echo, start, key string, ck *http.Cookie) (*http.Cookie, int64) {
	t.Helper()
	rec := shop(t, e, http.MethodPost, "/shop/api/booking/hold", holdBody(start, key), ck)
	if rec.Code != http.StatusCreated {
		t.Fatalf("hold: %d %s", rec.Code, rec.Body)
	}
	if c := cartCookie(rec); c != nil {
		ck = c
	}
	return ck, decode[holdResp](t, rec.Body.Bytes()).LineID
}

func bookingCheckoutBody(total int64) map[string]any {
	b := checkoutBody(total)
	b["address"] = map[string]any{}
	b["payment_method"] = "bank_transfer"
	return b
}

func TestCheckout_BookingOnlyAddressOptional(t *testing.T) {
	e, st, _ := clockedBookingApp(t)
	ck, _ := holdLine(t, e, "2026-12-16T16:30:00Z", "booking-key-1", nil)

	cod := bookingCheckoutBody(150000)
	cod["payment_method"] = "cod"
	expectError(t, checkout(t, e, cod, ck), 422, "method_unavailable")

	rec := checkout(t, e, bookingCheckoutBody(150000), ck)
	if rec.Code != http.StatusCreated {
		t.Fatalf("checkout: %d %s", rec.Code, rec.Body)
	}
	var r struct {
		Order struct {
			NeedsShipping bool  `json:"needs_shipping"`
			Shipping      int64 `json:"shipping_minor"`
			Total         int64 `json:"total_minor"`
			Lines         []struct {
				Appointment *struct {
					Start       string  `json:"start_utc"`
					CalendarID  int64   `json:"calendar_id"`
					Status      string  `json:"status"`
					PayBy       *string `json:"pay_by"`
					NeedsReview *string `json:"needs_review"`
				} `json:"appointment"`
			} `json:"lines"`
		} `json:"order"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	o := r.Order
	if o.NeedsShipping || o.Shipping != 0 || o.Total != 150000 || len(o.Lines) != 1 || o.Lines[0].Appointment == nil {
		t.Fatalf("order = %s", rec.Body)
	}
	ap := o.Lines[0].Appointment
	if ap.Start != "2026-12-16T16:30:00Z" || ap.CalendarID != 1 || ap.Status != "pending" ||
		ap.PayBy == nil || *ap.PayBy != "2026-12-03T09:00:00Z" || ap.NeedsReview != nil {
		t.Fatalf("appointment = %s", rec.Body)
	}
	if n := count(t, st, `SELECT COUNT(*) FROM appointments WHERE status = 'pending' AND order_id IS NOT NULL`); n != 1 {
		t.Fatalf("pending appointments = %d", n)
	}
}

func TestCheckout_SlotTaken409(t *testing.T) {
	e, st, now := clockedBookingApp(t)
	ck, line := holdLine(t, e, "2026-12-16T16:30:00Z", "buyer-one-key", nil)
	*now = now.Add(20 * time.Minute)
	holdLine(t, e, "2026-12-16T16:30:00Z", "buyer-two-key", nil)
	rec := checkout(t, e, bookingCheckoutBody(150000), ck)
	m := expectError(t, rec, http.StatusConflict, "slot_taken")
	if m["line_id"] != float64(line) {
		t.Fatalf("409 = %s", rec.Body)
	}
	cart, ok := m["cart"].(map[string]any)
	if !ok || len(cart["items"].([]any)) != 1 {
		t.Fatalf("409 cart = %s", rec.Body)
	}
	if n := count(t, st, `SELECT COUNT(*) FROM orders`); n != 0 {
		t.Fatalf("orders = %d", n)
	}
}

func TestCheckoutOptions_NoCODWithBooking(t *testing.T) {
	e, _, _ := clockedBookingApp(t)
	type opts struct {
		Methods       []string `json:"payment_methods"`
		NeedsShipping bool     `json:"needs_shipping"`
	}
	rec := shop(t, e, http.MethodGet, "/shop/api/checkout/options", nil, nil)
	o := decode[opts](t, rec.Body.Bytes())
	if rec.Code != 200 || !reflect.DeepEqual(o.Methods, []string{"cod", "bank_transfer"}) || !o.NeedsShipping {
		t.Fatalf("no cart: %d %s", rec.Code, rec.Body)
	}
	ck, _ := holdLine(t, e, "2026-12-16T16:30:00Z", "options-key-1", nil)
	rec = shop(t, e, http.MethodGet, "/shop/api/checkout/options", nil, ck)
	o = decode[opts](t, rec.Body.Bytes())
	if !reflect.DeepEqual(o.Methods, []string{"bank_transfer"}) || o.NeedsShipping {
		t.Fatalf("booking cart: %s", rec.Body)
	}
}

// The order page shows the bank-transfer instructions until the order is
// paid: the public order carries paid_at (null while unpaid).
func TestPublicOrder_PaidAt(t *testing.T) {
	e, st, now := clockedBookingApp(t)
	ck, _ := holdLine(t, e, "2026-12-16T16:30:00Z", "paid-at-key-1", nil)
	rec := checkout(t, e, bookingCheckoutBody(150000), ck)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"paid_at":null`) {
		t.Fatalf("checkout: %d %s", rec.Code, rec.Body)
	}
	var r struct {
		Order struct {
			Token string `json:"token"`
		} `json:"order"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := st.DB.QueryRow(`SELECT id FROM orders WHERE public_token = ?`, r.Order.Token).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := st.MarkPaid(context.Background(), id, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	rec = shop(t, e, http.MethodGet, "/shop/api/orders/"+r.Order.Token, nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"paid_at":"2026-12-01T10:00:00Z"`) {
		t.Fatalf("order: %d %s", rec.Code, rec.Body)
	}
}

// cardApp is checkoutApp with card payment on, through the mock cPay gateway.
func cardApp(t *testing.T) (*echo.Echo, *store.Store) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	st := store.New(d)
	st.Cipher = payments.NewCipher("0123456789abcdef0123456789abcdef")
	st.MockAllowed = true
	e := api.New(st, api.Config{Secret: secret, PublicURL: "https://shop.example"})
	seedCheckout(t, e, st)
	set := payments.Settings{Provider: "cpay", Mode: payments.ModeMock, MerchantID: "m1", MerchantName: "Shop"}
	if err := st.SaveCardConfig(context.Background(), true, set, 30, payments.Secret{"checksum_key": "k"}); err != nil {
		t.Fatal(err)
	}
	return e, st
}

type paymentResp struct {
	Order   publicOrder `json:"order"`
	Payment struct {
		URL    string            `json:"url"`
		Fields map[string]string `json:"fields"`
	} `json:"payment"`
}

func TestCheckout_CardReturnsPaymentForm(t *testing.T) {
	e, st := cardApp(t)
	ck := fillCart(t, e, 40, 1)
	body := checkoutBody(135000)
	body["payment_method"] = "card"
	rec := checkout(t, e, body, ck)
	if rec.Code != http.StatusCreated {
		t.Fatalf("checkout: %d %s", rec.Code, rec.Body)
	}
	r := decode[paymentResp](t, rec.Body.Bytes())
	if r.Order.PaymentMethod != "card" || r.Payment.URL != "/shop/pay/mock" ||
		r.Payment.Fields["PaymentOKURL"] != "https://shop.example/shop/pay/cpay/ok" {
		t.Fatalf("response = %s", rec.Body)
	}
	if n := count(t, st, `SELECT COUNT(*) FROM cart_items`); n != 1 {
		t.Fatalf("cart items = %d", n)
	}
	// The order page needs pay_by: RFC3339 for a card order, null for COD.
	if !regexp.MustCompile(`"pay_by":"\d{4}-\d\d-\d\dT[^"]+Z"`).Match(rec.Body.Bytes()) {
		t.Fatalf("card order has no pay_by: %s", rec.Body)
	}
	if got := shop(t, e, http.MethodGet, "/shop/api/orders/"+r.Order.Token, nil, nil); !strings.Contains(got.Body.String(), `"pay_by":"`) {
		t.Fatalf("order pay_by: %s", got.Body)
	}

	pay := shop(t, e, http.MethodPost, "/shop/api/orders/"+r.Order.Token+"/pay", nil, nil)
	if pay.Code != http.StatusOK || decode[paymentResp](t, pay.Body.Bytes()).Payment.URL != "/shop/pay/mock" {
		t.Fatalf("pay: %d %s", pay.Code, pay.Body)
	}
	if n := count(t, st, `SELECT COUNT(*) FROM payment_attempts`); n != 2 {
		t.Fatalf("attempts = %d", n)
	}
	expectError(t, shop(t, e, http.MethodPost, "/shop/api/orders/nope/pay", nil, nil), 404, "not_found")
	st.DB.Exec(`UPDATE orders SET pay_by = '2000-01-01T00:00:00Z'`)
	expectError(t, shop(t, e, http.MethodPost, "/shop/api/orders/"+r.Order.Token+"/pay", nil, nil), 410, "pay_expired")
	st.DB.Exec(`UPDATE orders SET paid_at = '2026-01-01T00:00:00Z'`)
	expectError(t, shop(t, e, http.MethodPost, "/shop/api/orders/"+r.Order.Token+"/pay", nil, nil), 409, "already_paid")
}
