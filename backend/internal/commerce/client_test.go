package commerce_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"folio/internal/commerce"
)

const secret = "test-secret-0123456789abcdef0123456789"

func newClient(t *testing.T, h http.HandlerFunc) *commerce.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return commerce.NewClient(u, secret)
}

func TestClient_NewClientHasTimeout(t *testing.T) {
	c := commerce.NewClient(&url.URL{Scheme: "http", Host: "127.0.0.1:1"}, secret)
	if c.HTTP == nil || c.HTTP.Timeout != 5*time.Second {
		t.Fatalf("HTTP client = %+v", c.HTTP)
	}
}

func TestClient_SendsBearerAndPayload(t *testing.T) {
	type got struct{ method, path, auth, body string }
	var calls []got
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		calls = append(calls, got{r.Method, r.URL.Path, r.Header.Get("Authorization"), string(b)})
		w.WriteHeader(http.StatusNoContent)
	})
	ctx := context.Background()
	sale := int64(100000)
	pub := "2026-12-01T09:00:00Z"
	p := commerce.CatalogProduct{ProductID: 12, Variants: []commerce.CatalogVariant{{
		VariantID: 40, SKU: "TEE-M", Titles: map[string]string{"en": "Tee — M"},
		PriceMinor: 120000, SalePriceMinor: &sale, VATRateBP: 1800, Enabled: true, PublishedAt: &pub,
	}}}
	if err := c.PutProduct(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteProduct(ctx, 12); err != nil {
		t.Fatal(err)
	}
	if err := c.PutCatalog(ctx, "MKD", []commerce.CatalogProduct{p}); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 3 {
		t.Fatalf("calls = %+v", calls)
	}
	for _, cl := range calls {
		if cl.auth != "Bearer "+secret {
			t.Errorf("%s %s: auth = %q", cl.method, cl.path, cl.auth)
		}
	}
	if calls[0].method != "PUT" || calls[0].path != "/internal/catalog/products/12" {
		t.Errorf("put product = %+v", calls[0])
	}
	wantProduct := `{"product_id":12,"variants":[{"variant_id":40,"sku":"TEE-M","titles":{"en":"Tee — M"},"price_minor":120000,"sale_price_minor":100000,"vat_rate_bp":1800,"enabled":true,"published_at":"2026-12-01T09:00:00Z"}]}`
	if strings.TrimSpace(calls[0].body) != wantProduct {
		t.Errorf("put product body = %s", calls[0].body)
	}
	if calls[1].method != "DELETE" || calls[1].path != "/internal/catalog/products/12" {
		t.Errorf("delete = %+v", calls[1])
	}
	if calls[2].method != "PUT" || calls[2].path != "/internal/catalog" ||
		strings.TrimSpace(calls[2].body) != `{"currency":"MKD","products":[`+wantProduct+`]}` {
		t.Errorf("put catalog = %+v", calls[2])
	}
}

func TestClient_NullSalePriceAndEmptyCatalog(t *testing.T) {
	var body string
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
	})
	if err := c.PutCatalog(context.Background(), "EUR", nil); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(body) != `{"currency":"EUR","products":[]}` {
		t.Errorf("body = %s", body)
	}
	if err := c.PutProduct(context.Background(), commerce.CatalogProduct{ProductID: 1,
		Variants: []commerce.CatalogVariant{{VariantID: 2}}}); err != nil {
		t.Fatal(err)
	}
	var v struct {
		Variants []map[string]json.RawMessage `json:"variants"`
	}
	_ = json.Unmarshal([]byte(body), &v)
	if string(v.Variants[0]["sale_price_minor"]) != "null" || string(v.Variants[0]["titles"]) != "{}" ||
		string(v.Variants[0]["published_at"]) != "null" {
		t.Errorf("body = %s", body)
	}
}

func TestClient_Non2xxCarriesUpstreamError(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		w.Write([]byte(`{"error":"prices cannot be negative","code":"invalid_catalog"}`))
	})
	err := c.DeleteProduct(context.Background(), 1)
	if err == nil || !strings.Contains(err.Error(), "prices cannot be negative") {
		t.Fatalf("err = %v", err)
	}

	c = newClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("boom"))
	})
	if err := c.DeleteProduct(context.Background(), 1); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("plain 500: err = %v", err)
	}
}

func TestClient_TimeoutHonoured(t *testing.T) {
	release := make(chan struct{})
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	defer close(release)
	c.HTTP.Timeout = 50 * time.Millisecond
	start := time.Now()
	err := c.DeleteProduct(context.Background(), 1)
	var ue *commerce.UnreachableError
	if !errors.As(err, &ue) || err.Error() != "the shop service is unreachable" {
		t.Fatalf("err = %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %v", d)
	}
}

// TestCatalogVector_Booking pins the booking payload to the vector shared
// with commerce/internal/store/catalog_booking_test.go.
func TestCatalogVector_Booking(t *testing.T) {
	const vector = `{"product_id":7,"variants":[{"variant_id":70,"sku":"S30","titles":{"mk":"Кратко советување"},"price_minor":120000,"sale_price_minor":null,"vat_rate_bp":1800,"enabled":true,"published_at":"2026-11-01T00:00:00Z"}],"booking":{"duration_min":30,"interval_min":30,"buffer_after_min":0,"choose_person":true,"calendars":[{"calendar_id":1,"fee_minor":30000,"active":true},{"calendar_id":2,"fee_minor":0,"active":true}]}}`
	var body string
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
	})
	var p commerce.CatalogProduct
	if err := json.Unmarshal([]byte(vector), &p); err != nil {
		t.Fatal(err)
	}
	if p.Booking == nil || len(p.Booking.Calendars) != 2 {
		t.Fatalf("decoded = %+v", p)
	}
	if err := c.PutProduct(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(body) != vector {
		t.Fatalf("body\n got %s\nwant %s", body, vector)
	}

	p.Booking = nil
	if err := c.PutProduct(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "booking") {
		t.Fatalf("ordinary product: %s", body)
	}
}
