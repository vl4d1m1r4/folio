package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"folio-commerce/internal/api"
	"folio-commerce/internal/db"
	"folio-commerce/internal/store"

	"github.com/labstack/echo/v4"
)

type cartLine struct {
	LineID    int64  `json:"line_id"`
	VariantID int64  `json:"variant_id"`
	ProductID int64  `json:"product_id"`
	SKU       string `json:"sku"`
	Title     string `json:"title"`
	Qty       int    `json:"qty"`
	Unit      int64  `json:"unit_price_minor"`
	Regular   int64  `json:"regular_price_minor"`
	LineTotal int64  `json:"line_total_minor"`
	Available bool   `json:"available"`
	MaxQty    *int64 `json:"max_qty"`
	Changed   bool   `json:"changed"`
}

type cartResp struct {
	Currency string     `json:"currency"`
	Count    int        `json:"count"`
	Subtotal int64      `json:"subtotal_minor"`
	Changed  bool       `json:"changed"`
	Items    []cartLine `json:"items"`
}

// cartApp seeds product 12 with variants 40 and 41 and returns the app.
func cartApp(t *testing.T) (*echo.Echo, *store.Store) {
	t.Helper()
	e, st := newTestApp(t)
	putProduct(t, e, variant(40, "M"), variant(41, "L"))
	return e, st
}

func putProduct(t *testing.T, e *echo.Echo, vs ...map[string]any) {
	t.Helper()
	list := []any{}
	for _, v := range vs {
		list = append(list, v)
	}
	if rec := internal(t, e, http.MethodPut, "/internal/catalog/products/12",
		map[string]any{"product_id": 12, "variants": list}); rec.Code/100 != 2 {
		t.Fatalf("put product: %d %s", rec.Code, rec.Body.String())
	}
}

// shop sends a public request, optionally with a cart cookie.
func shop(t *testing.T, e *echo.Echo, method, target string, body any, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, target, &buf)
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func cartCookie(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == "folio_cart" {
			return c
		}
	}
	return nil
}

func decodeCart(t *testing.T, rec *httptest.ResponseRecorder) cartResp {
	t.Helper()
	var r cartResp
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return r
}

func TestCart_AddCreatesCookieAndTotals(t *testing.T) {
	e, _ := cartApp(t)
	if rec := shop(t, e, http.MethodGet, "/shop/api/cart", nil, nil); rec.Code != 200 || cartCookie(rec) != nil {
		t.Fatalf("empty get: %d cookie=%v", rec.Code, cartCookie(rec))
	} else if r := decodeCart(t, rec); r.Count != 0 || r.Subtotal != 0 || r.Items == nil || r.Currency != "MKD" {
		t.Fatalf("empty cart = %+v", r)
	}

	rec := shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": 2}, nil)
	if rec.Code != 200 {
		t.Fatalf("add: %d %s", rec.Code, rec.Body.String())
	}
	ck := cartCookie(rec)
	if ck == nil {
		t.Fatal("no cookie set")
	}
	if !ck.HttpOnly || ck.Secure || ck.SameSite != http.SameSiteLaxMode || ck.Path != "/shop" || ck.MaxAge != 2592000 {
		t.Fatalf("cookie attrs = %+v", ck)
	}
	if len(ck.Value) != 43 {
		t.Fatalf("token length %d", len(ck.Value))
	}
	shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": 1}, ck)
	rec = shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 41, "qty": 1}, ck)
	r := decodeCart(t, rec)
	if r.Count != 4 || r.Subtotal != 480000 || r.Changed || len(r.Items) != 2 {
		t.Fatalf("cart = %+v", r)
	}
	l := r.Items[0]
	if l.VariantID != 40 || l.ProductID != 12 || l.SKU != "M" || l.Title != "Tee — M" || l.Qty != 3 ||
		l.Unit != 120000 || l.Regular != 120000 || l.LineTotal != 360000 || !l.Available || l.MaxQty != nil {
		t.Fatalf("line = %+v", l)
	}
	if renewed := cartCookie(rec); renewed == nil || renewed.Value != ck.Value || renewed.MaxAge != 2592000 {
		t.Fatalf("cookie not renewed: %+v", renewed)
	}
}

func TestCart_SecureCookieAndStoredHash(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	st := store.New(d)
	e := api.New(st, api.Config{Secret: secret, SecureCookies: true})
	putProduct(t, e, variant(40, "M"))
	rec := shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": 1}, nil)
	ck := cartCookie(rec)
	if ck == nil || !ck.Secure {
		t.Fatalf("cookie = %+v", ck)
	}
	var h string
	st.DB.QueryRow(`SELECT token_hash FROM carts`).Scan(&h)
	if h == "" || h == ck.Value {
		t.Fatalf("token stored as %q", h)
	}
}

func TestCart_PersistsAcrossRequests(t *testing.T) {
	e, _ := cartApp(t)
	ck := cartCookie(shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": 2}, nil))
	r := decodeCart(t, shop(t, e, http.MethodGet, "/shop/api/cart", nil, ck))
	if r.Count != 2 || len(r.Items) != 1 {
		t.Fatalf("cart = %+v", r)
	}
	other := &http.Cookie{Name: "folio_cart", Value: "unknown-token"}
	rec := shop(t, e, http.MethodGet, "/shop/api/cart", nil, other)
	if r := decodeCart(t, rec); r.Count != 0 || len(r.Items) != 0 {
		t.Fatalf("other cart = %+v", r)
	}
	if cartCookie(rec) != nil {
		t.Fatal("unknown token must not get a cookie on GET")
	}
}

func TestCart_QuantityRules(t *testing.T) {
	e, _ := cartApp(t)
	for _, q := range []int{0, 100, -1} {
		rec := shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": q}, nil)
		if rec.Code != 422 || !bytes.Contains(rec.Body.Bytes(), []byte(`"invalid_quantity"`)) {
			t.Fatalf("qty %d: %d %s", q, rec.Code, rec.Body.String())
		}
	}
	ck := cartCookie(shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": 99}, nil))
	if rec := shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": 1}, ck); rec.Code != 422 {
		t.Fatalf("100 total: %d", rec.Code)
	}
	r := decodeCart(t, shop(t, e, http.MethodPatch, "/shop/api/cart/items/40", map[string]any{"qty": 3}, ck))
	if r.Count != 3 || r.Items[0].Qty != 3 {
		t.Fatalf("patch = %+v", r)
	}
	if rec := shop(t, e, http.MethodPatch, "/shop/api/cart/items/40", map[string]any{"qty": 100}, ck); rec.Code != 422 {
		t.Fatalf("patch 100: %d", rec.Code)
	}
	r = decodeCart(t, shop(t, e, http.MethodPatch, "/shop/api/cart/items/40", map[string]any{"qty": 0}, ck))
	if r.Count != 0 || len(r.Items) != 0 {
		t.Fatalf("after remove = %+v", r)
	}
}

func TestCart_DeleteItem(t *testing.T) {
	e, _ := cartApp(t)
	ck := cartCookie(shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": 1}, nil))
	shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 41, "qty": 1}, ck)
	r := decodeCart(t, shop(t, e, http.MethodDelete, "/shop/api/cart/items/40", nil, ck))
	if len(r.Items) != 1 || r.Items[0].VariantID != 41 {
		t.Fatalf("cart = %+v", r)
	}
}

func TestCart_InsufficientStock(t *testing.T) {
	e, _ := cartApp(t)
	internal(t, e, http.MethodPut, "/internal/admin/stock/40", map[string]any{"track_stock": true, "on_hand": 2})
	rec := shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": 3}, nil)
	var body map[string]any
	json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != 409 || body["code"] != "insufficient_stock" || body["available"] != float64(2) {
		t.Fatalf("add 3: %d %s", rec.Code, rec.Body.String())
	}
	rec = shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": 2}, nil)
	r := decodeCart(t, rec)
	if rec.Code != 200 || r.Items[0].MaxQty == nil || *r.Items[0].MaxQty != 2 {
		t.Fatalf("add 2: %d %s", rec.Code, rec.Body.String())
	}
	ck := cartCookie(rec)
	if rec := shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": 1}, ck); rec.Code != 409 {
		t.Fatalf("add past stock: %d", rec.Code)
	}
	if rec := shop(t, e, http.MethodPatch, "/shop/api/cart/items/40", map[string]any{"qty": 3}, ck); rec.Code != 409 {
		t.Fatalf("patch past stock: %d", rec.Code)
	}
}

func TestCart_PriceChangeFlaggedOnce(t *testing.T) {
	e, _ := cartApp(t)
	ck := cartCookie(shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": 1}, nil))
	v := variant(40, "M")
	v["price_minor"] = 150000
	v["sale_price_minor"] = 100000
	putProduct(t, e, v, variant(41, "L"))
	r := decodeCart(t, shop(t, e, http.MethodGet, "/shop/api/cart", nil, ck))
	if !r.Changed || !r.Items[0].Changed || r.Items[0].Unit != 100000 || r.Items[0].Regular != 150000 || r.Subtotal != 100000 {
		t.Fatalf("after price change = %+v", r)
	}
	r = decodeCart(t, shop(t, e, http.MethodGet, "/shop/api/cart", nil, ck))
	if r.Changed || r.Items[0].Changed {
		t.Fatalf("second get = %+v", r)
	}
}

func TestCart_UnavailableVariant(t *testing.T) {
	e, _ := cartApp(t)
	ck := cartCookie(shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": 2}, nil))
	shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 41, "qty": 1}, ck)
	v := variant(40, "M")
	v["published_at"] = nil
	putProduct(t, e, v, variant(41, "L"))
	r := decodeCart(t, shop(t, e, http.MethodGet, "/shop/api/cart", nil, ck))
	if r.Count != 1 || r.Subtotal != 120000 || len(r.Items) != 2 || !r.Changed {
		t.Fatalf("cart = %+v", r)
	}
	if l := r.Items[0]; l.Available || l.LineTotal != 0 || !l.Changed || l.Qty != 2 {
		t.Fatalf("line = %+v", l)
	}
	// Adding an unavailable or unknown variant is rejected.
	for _, id := range []int{40, 999} {
		rec := shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": id, "qty": 1}, ck)
		if rec.Code != 422 || !bytes.Contains(rec.Body.Bytes(), []byte(`"unavailable"`)) {
			t.Fatalf("add %d: %d %s", id, rec.Code, rec.Body.String())
		}
	}
	// A variant removed from the catalog stays listed as unavailable.
	putProduct(t, e, variant(41, "L"))
	r = decodeCart(t, shop(t, e, http.MethodGet, "/shop/api/cart", nil, ck))
	if len(r.Items) != 2 || r.Items[0].Available || r.Count != 1 {
		t.Fatalf("after removal = %+v", r)
	}
}

func TestCart_ScheduledPublishUsesClock(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	clock := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	e := api.New(store.New(d), api.Config{Secret: secret, Now: func() time.Time { return clock }})
	v := variant(40, "M")
	v["published_at"] = "2026-07-01T00:00:00Z"
	putProduct(t, e, v)
	if rec := shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": 1}, nil); rec.Code != 422 {
		t.Fatalf("before publish: %d", rec.Code)
	}
	clock = time.Date(2026, 7, 2, 0, 0, 0, 0, time.UTC)
	if rec := shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": 1}, nil); rec.Code != 200 {
		t.Fatalf("after publish: %d", rec.Code)
	}
}

func TestCart_TitleLanguageFallback(t *testing.T) {
	e, _ := cartApp(t)
	v := variant(40, "M")
	v["titles"] = map[string]string{"en": "Tee", "mk": "Мајица"}
	putProduct(t, e, v)
	ck := cartCookie(shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": 1}, nil))
	if r := decodeCart(t, shop(t, e, http.MethodGet, "/shop/api/cart?lang=mk", nil, ck)); r.Items[0].Title != "Мајица" {
		t.Fatalf("mk title = %q", r.Items[0].Title)
	}
	if r := decodeCart(t, shop(t, e, http.MethodGet, "/shop/api/cart?lang=de", nil, ck)); r.Items[0].Title == "" {
		t.Fatal("no fallback title")
	}
}

func TestStock_Endpoint(t *testing.T) {
	e, _ := cartApp(t)
	internal(t, e, http.MethodPut, "/internal/admin/stock/41", map[string]any{"track_stock": true, "on_hand": 0})
	rec := shop(t, e, http.MethodGet, "/shop/api/stock?variants=40,41", nil, nil)
	want := `{"40":{"available":true,"qty":null},"41":{"available":false,"qty":0}}` + "\n"
	if rec.Code != 200 || rec.Body.String() != want {
		t.Fatalf("stock: %d %s", rec.Code, rec.Body.String())
	}
	internal(t, e, http.MethodPut, "/internal/admin/stock/41", map[string]any{"track_stock": true, "on_hand": 4})
	rec = shop(t, e, http.MethodGet, "/shop/api/stock?variants=41", nil, nil)
	if rec.Body.String() != `{"41":{"available":true,"qty":4}}`+"\n" {
		t.Fatalf("tracked: %s", rec.Body.String())
	}
	ids := ""
	for i := 1; i <= 101; i++ {
		ids += itoa(i) + ","
	}
	if rec := shop(t, e, http.MethodGet, "/shop/api/stock?variants="+ids, nil, nil); rec.Code != 422 {
		t.Fatalf("101 ids: %d", rec.Code)
	}
	if rec := shop(t, e, http.MethodGet, "/shop/api/stock?variants=abc", nil, nil); rec.Code != 422 {
		t.Fatalf("bad id: %d", rec.Code)
	}
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

func TestStock_TrailingCommaDoesNotCount(t *testing.T) {
	e, _ := cartApp(t)
	ids := ""
	for i := 1; i <= 100; i++ {
		ids += itoa(i) + ","
	}
	if rec := shop(t, e, http.MethodGet, "/shop/api/stock?variants="+ids+",,", nil, nil); rec.Code != 200 {
		t.Fatalf("100 ids + trailing commas: %d %s", rec.Code, rec.Body.String())
	}
}

func TestCart_FailedFirstAddLeavesNoCart(t *testing.T) {
	e, st := cartApp(t)
	internal(t, e, http.MethodPut, "/internal/admin/stock/40", map[string]any{"track_stock": true, "on_hand": 1})
	for _, tc := range []struct {
		vid  int
		code int
	}{{40, 409}, {999, 422}} {
		rec := shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": tc.vid, "qty": 2}, nil)
		if rec.Code != tc.code || cartCookie(rec) != nil {
			t.Fatalf("add %d: %d %s cookie=%v", tc.vid, rec.Code, rec.Body.String(), cartCookie(rec))
		}
	}
	var n int
	st.DB.QueryRow(`SELECT COUNT(*) FROM carts`).Scan(&n)
	if n != 0 {
		t.Fatalf("carts after failed adds = %d", n)
	}
}

func TestCart_CookieExpiresUsesClock(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	clock := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	e := api.New(store.New(d), api.Config{Secret: secret, Now: func() time.Time { return clock }})
	putProduct(t, e, variant(40, "M"))
	ck := cartCookie(shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": 1}, nil))
	if ck == nil || !ck.Expires.Equal(clock.Add(30*24*time.Hour)) {
		t.Fatalf("cookie = %+v", ck)
	}
}

// Viewing a cart renews its cookie, so it renews the cart's age as well: a
// cart that is only viewed is not swept while its cookie lives.
func TestCart_GetRenewsCartAge(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	clock := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	st := store.New(d)
	e := api.New(st, api.Config{Secret: secret, Now: func() time.Time { return clock }})
	putProduct(t, e, variant(40, "M"))
	ck := cartCookie(shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": 1}, nil))

	clock = clock.Add(20 * 24 * time.Hour)
	if rec := shop(t, e, http.MethodGet, "/shop/api/cart", nil, ck); rec.Code != http.StatusOK {
		t.Fatalf("get: %d", rec.Code)
	}
	if n, err := st.DeleteStaleCarts(t.Context(), clock.Add(20*24*time.Hour)); err != nil || n != 0 {
		t.Fatalf("swept %d carts (%v) 20 days after the last view, want 0", n, err)
	}
}

func TestCartItems_BookingRequired422(t *testing.T) {
	e, _ := bookingApp(t)
	seedBooking(t, e)
	rec := shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 70, "qty": 1}, nil)
	if rec.Code != http.StatusUnprocessableEntity || !bytes.Contains(rec.Body.Bytes(), []byte(`"code":"booking_required"`)) ||
		cartCookie(rec) != nil {
		t.Fatalf("add: %d %s", rec.Code, rec.Body)
	}
	// PATCH and DELETE by variant never reach a booking line.
	rec = shop(t, e, http.MethodPost, "/shop/api/booking/hold", map[string]any{"product": 7, "calendar": 1,
		"start_utc": "2026-12-16T16:00:00Z", "tz": "Europe/Skopje", "client_key": "cart-items-key"}, nil)
	ck := cartCookie(rec)
	if rec.Code != 201 || ck == nil {
		t.Fatalf("hold: %d %s", rec.Code, rec.Body)
	}
	if rec := shop(t, e, http.MethodPatch, "/shop/api/cart/items/70", map[string]any{"qty": 2}, ck); rec.Code != 404 {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	rec = shop(t, e, http.MethodDelete, "/shop/api/cart/items/70", nil, ck)
	if r := decodeCart(t, rec); rec.Code != 200 || len(r.Items) != 1 || r.Items[0].Qty != 1 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
}

func TestCartResponse_BookingLineShape(t *testing.T) {
	e, _ := bookingApp(t)
	seedBooking(t, e)
	rec := shop(t, e, http.MethodPost, "/shop/api/booking/hold", map[string]any{"product": 7, "calendar": 1,
		"start_utc": "2026-12-16T16:00:00Z", "tz": "Europe/Belgrade", "client_key": "shape-test-key"}, nil)
	ck := cartCookie(rec)
	if rec.Code != 201 || ck == nil {
		t.Fatalf("hold: %d %s", rec.Code, rec.Body)
	}
	rec = shop(t, e, http.MethodGet, "/shop/api/cart?lang=mk", nil, ck)
	var r struct {
		Count         int   `json:"count"`
		Subtotal      int64 `json:"subtotal_minor"`
		NeedsShipping bool  `json:"needs_shipping"`
		HasBooking    bool  `json:"has_booking"`
		Items         []struct {
			LineID    int64           `json:"line_id"`
			VariantID int64           `json:"variant_id"`
			Title     string          `json:"title"`
			Qty       int             `json:"qty"`
			Unit      int64           `json:"unit_price_minor"`
			LineTotal int64           `json:"line_total_minor"`
			Available bool            `json:"available"`
			Booking   json.RawMessage `json:"booking"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if r.NeedsShipping || !r.HasBooking || r.Count != 1 || r.Subtotal != 150000 || len(r.Items) != 1 {
		t.Fatalf("cart = %s", rec.Body)
	}
	l := r.Items[0]
	if l.LineID == 0 || l.VariantID != 70 || l.Title != "Кратко советување" || l.Qty != 1 || l.Unit != 150000 ||
		l.LineTotal != 150000 || !l.Available {
		t.Fatalf("line = %s", rec.Body)
	}
	var b map[string]any
	if err := json.Unmarshal(l.Booking, &b); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"appointment_id": float64(1), "calendar_id": float64(1),
		"start_utc": "2026-12-16T16:00:00Z", "end_utc": "2026-12-16T16:30:00Z",
		"calendar_tz": "Europe/Skopje", "buyer_tz": "Europe/Belgrade", "duration_min": float64(30),
		"fee_minor": float64(30000), "expires_at": "2026-12-01T09:10:00Z", "live": true}
	if !reflect.DeepEqual(b, want) {
		t.Fatalf("booking = %v", b)
	}

	// An ordinary line makes the cart need shipping; it has a null booking.
	putProduct(t, e, variant(40, "M"))
	rec = shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": 1}, ck)
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if !r.NeedsShipping || !r.HasBooking || len(r.Items) != 2 || string(r.Items[1].Booking) != "null" {
		t.Fatalf("mixed cart = %s", rec.Body)
	}
}
