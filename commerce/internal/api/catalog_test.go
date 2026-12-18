package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"folio-commerce/internal/api"
	"folio-commerce/internal/db"
	"folio-commerce/internal/store"

	"github.com/labstack/echo/v4"
)

func newTestApp(t *testing.T) (*echo.Echo, *store.Store) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	st := store.New(d)
	return api.New(st, api.Config{Secret: secret}), st
}

// internal sends an authenticated loopback request to the app.
func internal(t *testing.T, e *echo.Echo, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if s, ok := body.(string); ok {
			buf.WriteString(s)
		} else if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, target, &buf)
	req.RemoteAddr = "127.0.0.1:5000"
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func variant(id int64, sku string) map[string]any {
	return map[string]any{"variant_id": id, "sku": sku, "titles": map[string]string{"en": "Tee — " + sku},
		"price_minor": 120000, "sale_price_minor": nil, "vat_rate_bp": 1800, "enabled": true, "published_at": "2026-01-01T00:00:00Z"}
}

func catalogIDs(t *testing.T, st *store.Store) []int64 {
	t.Helper()
	rows, err := st.DB.Query(`SELECT variant_id FROM catalog_variants ORDER BY variant_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	return ids
}

func TestPutProduct_ReplacesVariantsKeepsStock(t *testing.T) {
	e, st := newTestApp(t)
	rec := internal(t, e, http.MethodPut, "/internal/catalog/products/12",
		map[string]any{"product_id": 12, "variants": []any{variant(40, "M"), variant(41, "L")}})
	if rec.Code/100 != 2 {
		t.Fatalf("put: %d %s", rec.Code, rec.Body.String())
	}
	if got := catalogIDs(t, st); len(got) != 2 {
		t.Fatalf("catalog = %v", got)
	}
	var titles string
	st.DB.QueryRow(`SELECT titles FROM catalog_variants WHERE variant_id=40`).Scan(&titles)
	if titles != `{"en":"Tee — M"}` {
		t.Fatalf("titles = %q", titles)
	}

	if rec := internal(t, e, http.MethodPut, "/internal/admin/stock/41",
		map[string]any{"track_stock": true, "on_hand": 5}); rec.Code != 200 {
		t.Fatalf("stock: %d %s", rec.Code, rec.Body.String())
	}

	rec = internal(t, e, http.MethodPut, "/internal/catalog/products/12",
		map[string]any{"product_id": 12, "variants": []any{variant(40, "M")}})
	if rec.Code/100 != 2 {
		t.Fatalf("put again: %d %s", rec.Code, rec.Body.String())
	}
	if got := catalogIDs(t, st); len(got) != 1 || got[0] != 40 {
		t.Fatalf("catalog = %v, want [40]", got)
	}
	var onHand int
	if err := st.DB.QueryRow(`SELECT on_hand FROM stock WHERE variant_id=41`).Scan(&onHand); err != nil || onHand != 5 {
		t.Fatalf("stock row for 41: on_hand %d, err %v", onHand, err)
	}

	// A bad publish time is rejected.
	bad := variant(40, "M")
	bad["published_at"] = "yesterday"
	rec = internal(t, e, http.MethodPut, "/internal/catalog/products/12",
		map[string]any{"product_id": 12, "variants": []any{bad}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad published_at: %d %s", rec.Code, rec.Body.String())
	}

	// Mismatched id in body.
	rec = internal(t, e, http.MethodPut, "/internal/catalog/products/12",
		map[string]any{"product_id": 13, "variants": []any{variant(40, "M")}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("mismatch: %d %s", rec.Code, rec.Body.String())
	}

	// Delete removes the product's variants.
	if rec := internal(t, e, http.MethodDelete, "/internal/catalog/products/12", nil); rec.Code/100 != 2 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if got := catalogIDs(t, st); len(got) != 0 {
		t.Fatalf("after delete = %v", got)
	}
}

func TestPutCatalog_FullReplace(t *testing.T) {
	e, st := newTestApp(t)
	internal(t, e, http.MethodPut, "/internal/catalog/products/1",
		map[string]any{"product_id": 1, "variants": []any{variant(10, "A")}})
	internal(t, e, http.MethodPut, "/internal/catalog/products/2",
		map[string]any{"product_id": 2, "variants": []any{variant(20, "B")}})

	rec := internal(t, e, http.MethodPut, "/internal/catalog", map[string]any{
		"currency": "EUR",
		"products": []any{map[string]any{"product_id": 2, "variants": []any{variant(20, "B"), variant(21, "C")}}},
	})
	if rec.Code/100 != 2 {
		t.Fatalf("resync: %d %s", rec.Code, rec.Body.String())
	}
	if got := catalogIDs(t, st); len(got) != 2 || got[0] != 20 || got[1] != 21 {
		t.Fatalf("catalog = %v, want [20 21]", got)
	}
	var cur string
	st.DB.QueryRow(`SELECT value FROM settings WHERE key='currency'`).Scan(&cur)
	if cur != "EUR" {
		t.Fatalf("currency = %q", cur)
	}

	rec = internal(t, e, http.MethodPut, "/internal/catalog", map[string]any{"currency": "eu", "products": []any{}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad currency: %d %s", rec.Code, rec.Body.String())
	}
}

func TestStockAdmin(t *testing.T) {
	e, _ := newTestApp(t)
	internal(t, e, http.MethodPut, "/internal/catalog/products/12",
		map[string]any{"product_id": 12, "variants": []any{variant(40, "M"), variant(41, "L")}})

	rec := internal(t, e, http.MethodGet, "/internal/admin/stock?product_id=12", nil)
	want := `[{"product_id":12,"variant_id":40,"track_stock":false,"on_hand":0,"reserved":0},{"product_id":12,"variant_id":41,"track_stock":false,"on_hand":0,"reserved":0}]` + "\n"
	if rec.Code != 200 || rec.Body.String() != want {
		t.Fatalf("get defaults: %d %s", rec.Code, rec.Body.String())
	}

	rec = internal(t, e, http.MethodPut, "/internal/admin/stock/40", map[string]any{"track_stock": true, "on_hand": 5})
	if rec.Code != 200 || rec.Body.String() != `{"variant_id":40,"track_stock":true,"on_hand":5,"reserved":0}`+"\n" {
		t.Fatalf("put: %d %s", rec.Code, rec.Body.String())
	}
	rec = internal(t, e, http.MethodGet, "/internal/admin/stock?product_id=12", nil)
	want = `[{"product_id":12,"variant_id":40,"track_stock":true,"on_hand":5,"reserved":0},{"product_id":12,"variant_id":41,"track_stock":false,"on_hand":0,"reserved":0}]` + "\n"
	if rec.Body.String() != want {
		t.Fatalf("get after put: %s", rec.Body.String())
	}

	rec = internal(t, e, http.MethodPut, "/internal/admin/stock/40", map[string]any{"track_stock": true, "on_hand": -1})
	if rec.Code != http.StatusUnprocessableEntity || rec.Body.String() != `{"error":"on_hand cannot be negative","code":"invalid_quantity"}`+"\n" {
		t.Fatalf("negative: %d %s", rec.Code, rec.Body.String())
	}

	rec = internal(t, e, http.MethodPut, "/internal/admin/stock/999", map[string]any{"track_stock": true, "on_hand": 1})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown: %d %s", rec.Code, rec.Body.String())
	}

	rec = internal(t, e, http.MethodGet, "/internal/admin/stock?product_id=99", nil)
	if rec.Code != 200 || rec.Body.String() != "[]\n" {
		t.Fatalf("unknown product: %d %s", rec.Code, rec.Body.String())
	}
	rec = internal(t, e, http.MethodGet, "/internal/admin/stock", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing product_id: %d %s", rec.Code, rec.Body.String())
	}
}

// A page of products reads its stock in one call: product_ids.
func TestStockAdmin_ManyProducts(t *testing.T) {
	e, _ := newTestApp(t)
	internal(t, e, http.MethodPut, "/internal/catalog/products/12",
		map[string]any{"product_id": 12, "variants": []any{variant(40, "M")}})
	internal(t, e, http.MethodPut, "/internal/catalog/products/13",
		map[string]any{"product_id": 13, "variants": []any{variant(50, "S"), variant(51, "L")}})
	internal(t, e, http.MethodPut, "/internal/admin/stock/51", map[string]any{"track_stock": true, "on_hand": 7})

	rec := internal(t, e, http.MethodGet, "/internal/admin/stock?product_ids=13,12,99", nil)
	want := `[{"product_id":12,"variant_id":40,"track_stock":false,"on_hand":0,"reserved":0},` +
		`{"product_id":13,"variant_id":50,"track_stock":false,"on_hand":0,"reserved":0},` +
		`{"product_id":13,"variant_id":51,"track_stock":true,"on_hand":7,"reserved":0}]` + "\n"
	if rec.Code != 200 || rec.Body.String() != want {
		t.Fatalf("product_ids: %d %s", rec.Code, rec.Body.String())
	}

	for _, q := range []string{"product_ids=12,x", "product_ids=12,", "product_ids=0"} {
		if rec := internal(t, e, http.MethodGet, "/internal/admin/stock?"+q, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", q, rec.Code)
		}
	}
	ids := make([]string, 101) // one over the limit
	for i := range ids {
		ids[i] = strconv.Itoa(i + 1)
	}
	if rec := internal(t, e, http.MethodGet, "/internal/admin/stock?product_ids="+strings.Join(ids, ","), nil); rec.Code != http.StatusBadRequest {
		t.Errorf("101 ids: %d, want 400", rec.Code)
	}
}

const bookingVector = `{"product_id":7,"variants":[{"variant_id":70,"sku":"S30","titles":{"mk":"Кратко советување"},"price_minor":120000,"sale_price_minor":null,"vat_rate_bp":1800,"enabled":true,"published_at":"2026-11-01T00:00:00Z"}],"booking":{"duration_min":30,"interval_min":30,"buffer_after_min":0,"choose_person":true,"calendars":[{"calendar_id":1,"fee_minor":30000,"active":true},{"calendar_id":2,"fee_minor":0,"active":true}]}}`

func TestPutProduct_WithBooking(t *testing.T) {
	e, st := newTestApp(t)
	rec := internal(t, e, http.MethodPut, "/internal/catalog/products/7", bookingVector)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	b, err := st.ProductBooking(context.Background(), 7)
	if err != nil || b == nil || b.DurationMin != 30 || len(b.Calendars) != 2 {
		t.Fatalf("booking = %+v, %v", b, err)
	}
}

func TestPutProduct_BookingInvalid(t *testing.T) {
	e, _ := newTestApp(t)
	mut := map[string]func(b map[string]any){
		"duration": func(b map[string]any) { b["duration_min"] = 0 },
		"interval": func(b map[string]any) { b["interval_min"] = 0 },
		"buffer":   func(b map[string]any) { b["buffer_after_min"] = -1 },
		"none":     func(b map[string]any) { b["calendars"] = []any{} },
		"duplicate": func(b map[string]any) {
			b["calendars"] = []any{map[string]any{"calendar_id": 1}, map[string]any{"calendar_id": 1}}
		},
		"fee": func(b map[string]any) { b["calendars"] = []any{map[string]any{"calendar_id": 1, "fee_minor": -5}} },
	}
	for name, f := range mut {
		var p map[string]any
		if err := json.Unmarshal([]byte(bookingVector), &p); err != nil {
			t.Fatal(err)
		}
		f(p["booking"].(map[string]any))
		for _, target := range []string{"/internal/catalog/products/7", "/internal/catalog"} {
			var body any = p
			if target == "/internal/catalog" {
				body = map[string]any{"currency": "MKD", "products": []any{p}}
			}
			method := http.MethodPut
			rec := internal(t, e, method, target, body)
			if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"invalid_booking"`) {
				t.Errorf("%s %s: %d %s", name, target, rec.Code, rec.Body)
			}
		}
	}
}
