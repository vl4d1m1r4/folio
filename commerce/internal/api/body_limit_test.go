package api_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"folio-commerce/internal/api"
)

// Public routes (/shop/api/*, /shop/pay/*) refuse a body over
// api.PublicBodyLimit with 413, declared or streamed; the secret-protected
// /internal/* routes take larger bodies (catalog sync, admin settings).
func TestBodyLimit_PublicRoutesOnly(t *testing.T) {
	e, _ := cartApp(t)
	big := `{"qty":1,"x":"` + strings.Repeat("A", api.PublicBodyLimit) + `"}`
	for _, target := range []struct{ method, path string }{
		{http.MethodPatch, "/shop/api/cart/items/40"},
		{http.MethodPost, "/shop/api/cart/items"},
		{http.MethodPost, "/shop/api/checkout"},
		{http.MethodPost, "/shop/api/booking/hold"},
		{http.MethodPost, "/shop/pay/cpay/push"},
	} {
		for _, chunked := range []bool{false, true} {
			req := httptest.NewRequest(target.method, target.path, strings.NewReader(big))
			req.Header.Set("Content-Type", "application/json")
			if chunked {
				req.ContentLength = -1
				req.Body = io.NopCloser(strings.NewReader(big))
			}
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != http.StatusRequestEntityTooLarge {
				t.Errorf("%s %s (chunked=%v): status = %d, want 413", target.method, target.path, chunked, rec.Code)
			}
		}
	}

	// A normal add still works.
	if rec := shop(t, e, http.MethodPost, "/shop/api/cart/items", map[string]any{"variant_id": 40, "qty": 1}, nil); rec.Code != http.StatusOK {
		t.Fatalf("add: %d %s", rec.Code, rec.Body.String())
	}

	// A large product body over the secret-protected route is accepted.
	v := variant(40, "M")
	v["titles"] = map[string]string{"en": strings.Repeat("Т", 300<<10)}
	if rec := internal(t, e, http.MethodPut, "/internal/catalog/products/12",
		map[string]any{"product_id": 12, "variants": []any{v}}); rec.Code/100 != 2 {
		t.Fatalf("large internal product: %d %s", rec.Code, rec.Body.String())
	}
}
