package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/labstack/echo/v4"
)

const testCommerceSecret = "test-secret-0123456789abcdef0123456789"

// seenRequest records what the fake commerce upstream received.
type seenRequest struct {
	Method   string
	Path     string
	RawQuery string
	Header   http.Header
	Body     string
}

type fakeCommerce struct {
	srv  *httptest.Server
	mu   sync.Mutex
	reqs []seenRequest
}

func newFakeCommerce(t *testing.T) *fakeCommerce {
	t.Helper()
	f := &fakeCommerce{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.reqs = append(f.reqs, seenRequest{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Clone(), string(body)})
		f.mu.Unlock()
		http.SetCookie(w, &http.Cookie{Name: "folio_cart", Value: "tok", Path: "/shop"})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeCommerce) config(t *testing.T) CommerceConfig {
	t.Helper()
	u, err := url.Parse(f.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return CommerceConfig{Enabled: true, Secret: testCommerceSecret, URL: u}
}

func (f *fakeCommerce) requests() []seenRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]seenRequest(nil), f.reqs...)
}

// serve routes one request through an Echo instance, as main.go mounts it.
func serve(e *echo.Echo, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func shopEcho(cfg CommerceConfig) *echo.Echo {
	e := echo.New()
	e.Any("/shop/*", ShopProxy(cfg))
	e.Any("/api/v1/admin/shop/*", AdminShopProxy(cfg))
	return e
}

func TestShopProxy_ForwardsShopPaths(t *testing.T) {
	f := newFakeCommerce(t)
	e := shopEcho(f.config(t))

	rec := serve(e, httptest.NewRequest(http.MethodGet, "/shop/api/cart?lang=en", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	reqs := f.requests()
	if len(reqs) != 1 {
		t.Fatalf("upstream saw %d requests, want 1", len(reqs))
	}
	if reqs[0].Path != "/shop/api/cart" || reqs[0].RawQuery != "lang=en" {
		t.Errorf("upstream got %s?%s", reqs[0].Path, reqs[0].RawQuery)
	}
	if sc := rec.Header().Get("Set-Cookie"); !strings.Contains(sc, "folio_cart=tok") {
		t.Errorf("Set-Cookie = %q, want folio_cart", sc)
	}
}

func TestShopProxy_RejectsEscapingPaths(t *testing.T) {
	f := newFakeCommerce(t)
	e := shopEcho(f.config(t))

	for _, target := range []string{"/shop/../internal/catalog", "/shop/%2e%2e/internal/catalog"} {
		rec := serve(e, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", target, rec.Code)
		}
	}
	if n := len(f.requests()); n != 0 {
		t.Errorf("upstream saw %d requests, want 0", n)
	}
}

func TestAdminShopProxy_RewritesAndAuthenticates(t *testing.T) {
	f := newFakeCommerce(t)
	e := shopEcho(f.config(t))

	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/shop/orders/7/status",
		strings.NewReader(`{"status":"shipped"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "folio_session=admin-jwt")
	req.Header.Set("Authorization", "Bearer browser-token")
	rec := serve(e, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	reqs := f.requests()
	if len(reqs) != 1 {
		t.Fatalf("upstream saw %d requests, want 1", len(reqs))
	}
	got := reqs[0]
	if got.Method != http.MethodPut || got.Path != "/internal/admin/orders/7/status" {
		t.Errorf("upstream got %s %s", got.Method, got.Path)
	}
	if a := got.Header.Values("Authorization"); len(a) != 1 || a[0] != "Bearer "+testCommerceSecret {
		t.Errorf("Authorization = %q", a)
	}
	if c := got.Header.Get("Cookie"); c != "" {
		t.Errorf("Cookie forwarded: %q", c)
	}
	if got.Body != `{"status":"shipped"}` {
		t.Errorf("body = %q", got.Body)
	}
}

func TestAdminShopProxy_RejectsEscapingPaths(t *testing.T) {
	f := newFakeCommerce(t)
	e := shopEcho(f.config(t))

	rec := serve(e, httptest.NewRequest(http.MethodGet, "/api/v1/admin/shop/%2e%2e/catalog", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
	if n := len(f.requests()); n != 0 {
		t.Errorf("upstream saw %d requests, want 0", n)
	}
}

func TestShopProxy_UpstreamDown(t *testing.T) {
	f := newFakeCommerce(t)
	cfg := f.config(t)
	f.srv.Close()
	e := shopEcho(cfg)

	for _, target := range []string{"/shop/api/health", "/api/v1/admin/shop/orders"} {
		rec := serve(e, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("%s: status = %d, want 502", target, rec.Code)
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: body %q: %v", target, rec.Body.String(), err)
		}
		if body["error"] != "the shop service is unavailable" {
			t.Errorf("%s: error = %q", target, body["error"])
		}
	}
}

func TestGetShopConfig_CommerceFlag(t *testing.T) {
	h, _ := newProductsTestHandler(t)
	for _, enabled := range []bool{false, true} {
		h.SetCommerceEnabled(enabled)
		rec := call(t, h.GetShopConfig, http.MethodGet, "/config/shop", nil, nil)
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body["commerce"] != enabled {
			t.Errorf("enabled=%v: commerce = %v", enabled, body["commerce"])
		}
	}
	h2, _ := newProductsTestHandler(t)
	rec := call(t, h2.GetShopConfig, http.MethodGet, "/config/shop", nil, nil)
	if !strings.Contains(rec.Body.String(), `"commerce":false`) {
		t.Errorf("default body = %s", rec.Body.String())
	}
}

// guardedShopEcho registers the shop routes as main.go does, with a guard on
// checkout that rejects every request (standing in for formLimit/turnstile).
func guardedShopEcho(cfg CommerceConfig) *echo.Echo {
	e := echo.New()
	admin := e.Group("/api/v1/admin")
	guard := func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			return c.JSON(http.StatusForbidden, map[string]string{"error": "guarded"})
		}
	}
	RegisterShopRoutes(e, admin, cfg, nil, nil, nil, guard)
	return e
}

func TestShopProxy_CheckoutGuardCannotBeBypassed(t *testing.T) {
	f := newFakeCommerce(t)
	e := guardedShopEcho(f.config(t))

	rec := serve(e, httptest.NewRequest(http.MethodPost, "/shop/api/checkout", strings.NewReader("{}")))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("canonical checkout: status = %d, want 403 from the guard", rec.Code)
	}
	for _, target := range []string{
		"/shop/api/checkout/",
		"/shop/api/x/../checkout",
		"/shop//api/checkout",
		"/shop/api/%63heckout",
	} {
		rec := serve(e, httptest.NewRequest(http.MethodPost, target, strings.NewReader("{}")))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", target, rec.Code)
		}
	}
	if n := len(f.requests()); n != 0 {
		t.Errorf("upstream saw %d requests, want 0", n)
	}
	// Other shop paths still go through.
	rec = serve(e, httptest.NewRequest(http.MethodGet, "/shop/api/cart", nil))
	if rec.Code != http.StatusOK || len(f.requests()) != 1 {
		t.Errorf("cart: status = %d, upstream requests = %d", rec.Code, len(f.requests()))
	}
}

func TestAdminShopProxy_RejectsNonCanonicalPaths(t *testing.T) {
	f := newFakeCommerce(t)
	e := guardedShopEcho(f.config(t))
	for _, target := range []string{
		"/api/v1/admin/shop/orders/",
		"/api/v1/admin/shop//orders",
		"/api/v1/admin/shop/x/../orders",
		"/api/v1/admin/shop/%6frders",
	} {
		rec := serve(e, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", target, rec.Code)
		}
	}
	if n := len(f.requests()); n != 0 {
		t.Errorf("upstream saw %d requests, want 0", n)
	}
}

func TestShopProxy_StripsAuthorization(t *testing.T) {
	f := newFakeCommerce(t)
	e := shopEcho(f.config(t))
	req := httptest.NewRequest(http.MethodGet, "/shop/api/cart", nil)
	req.Header.Set("Authorization", "Bearer "+testCommerceSecret)
	req.Header.Set("Cookie", "folio_cart=abc")
	serve(e, req)
	reqs := f.requests()
	if len(reqs) != 1 {
		t.Fatalf("upstream saw %d requests, want 1", len(reqs))
	}
	if a := reqs[0].Header.Get("Authorization"); a != "" {
		t.Errorf("Authorization forwarded: %q", a)
	}
	if c := reqs[0].Header.Get("Cookie"); c != "folio_cart=abc" {
		t.Errorf("Cookie = %q, want the cart cookie", c)
	}
}

func TestAdminShopProxy_PassesQuery(t *testing.T) {
	f := newFakeCommerce(t)
	e := shopEcho(f.config(t))
	serve(e, httptest.NewRequest(http.MethodGet, "/api/v1/admin/shop/orders?status=shipped&page=2", nil))
	reqs := f.requests()
	if len(reqs) != 1 {
		t.Fatalf("upstream saw %d requests, want 1", len(reqs))
	}
	if reqs[0].Path != "/internal/admin/orders" || reqs[0].RawQuery != "status=shipped&page=2" {
		t.Errorf("upstream got %s?%s", reqs[0].Path, reqs[0].RawQuery)
	}
}

// An upstream 401 means commerce rejected the shared secret, not that the
// admin's session expired; it must not reach the admin UI as a 401 (which
// would log the admin out).
func TestAdminShopProxy_Upstream401Becomes502(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"unauthorized","code":"unauthorized"}`))
	}))
	t.Cleanup(up.Close)
	u, _ := url.Parse(up.URL)
	e := shopEcho(CommerceConfig{Enabled: true, Secret: testCommerceSecret, URL: u})

	rec := serve(e, httptest.NewRequest(http.MethodGet, "/api/v1/admin/shop/orders", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["error"] != "the shop service rejected the shared secret" {
		t.Fatalf("body = %s (%v)", rec.Body.String(), err)
	}
	// The public proxy passes commerce's statuses through unchanged.
	rec = serve(e, httptest.NewRequest(http.MethodGet, "/shop/api/cart", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("public proxy status = %d, want 401 passed through", rec.Code)
	}
}

// POST /shop/api/cart/items gets the cart limiter; other cart and checkout
// routes don't.
func TestShopProxy_AddToCartIsRateLimited(t *testing.T) {
	f := newFakeCommerce(t)
	e := echo.New()
	admin := e.Group("/api/v1/admin")
	cartLimit := func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			return c.JSON(http.StatusTooManyRequests, map[string]string{"error": "limited"})
		}
	}
	RegisterShopRoutes(e, admin, f.config(t), nil, nil, cartLimit)

	rec := serve(e, httptest.NewRequest(http.MethodPost, "/shop/api/cart/items", strings.NewReader("{}")))
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("add to cart: status = %d, want 429 from the limiter", rec.Code)
	}
	for _, target := range []string{"/shop/api/cart/items/", "/shop/api/cart/x/../items", "/shop//api/cart/items"} {
		if rec := serve(e, httptest.NewRequest(http.MethodPost, target, strings.NewReader("{}"))); rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", target, rec.Code)
		}
	}
	if n := len(f.requests()); n != 0 {
		t.Fatalf("upstream saw %d requests, want 0", n)
	}
	for _, r := range []struct{ method, target string }{
		{http.MethodGet, "/shop/api/cart"},
		{http.MethodPatch, "/shop/api/cart/items/1"},
		{http.MethodPost, "/shop/api/checkout"},
	} {
		if rec := serve(e, httptest.NewRequest(r.method, r.target, strings.NewReader("{}"))); rec.Code != http.StatusOK {
			t.Errorf("%s %s: status = %d, want 200", r.method, r.target, rec.Code)
		}
	}
}

// selling needs commerce, the catalog and the "Sell online" switch; the
// public shop API is closed (404 shop_closed) unless the last two are on.
func TestSelling_FlagAndShopOpen(t *testing.T) {
	cases := []struct {
		shop     string
		commerce bool
		selling  bool
	}{
		{`{"catalog_enabled":true,"selling_enabled":true,"currency":"MKD"}`, true, true},
		{`{"catalog_enabled":true,"selling_enabled":true,"currency":"MKD"}`, false, false},
		{`{"catalog_enabled":true,"currency":"MKD"}`, true, false},
		{`{"catalog_enabled":false,"selling_enabled":true,"currency":"MKD"}`, true, false},
	}
	for _, c := range cases {
		h, repo := newProductsTestHandler(t)
		h.SetCommerceEnabled(c.commerce)
		if err := repo.SetSetting(t.Context(), "shop", c.shop); err != nil {
			t.Fatal(err)
		}
		rec := call(t, h.GetShopConfig, http.MethodGet, "/config/shop", nil, nil)
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body["selling"] != c.selling {
			t.Errorf("%s commerce=%v: selling = %v, want %v", c.shop, c.commerce, body["selling"], c.selling)
		}

		open := c.selling || !c.commerce // ShopOpen ignores commerce: it only runs when commerce does
		next := func(c echo.Context) error { return c.NoContent(http.StatusNoContent) }
		rec = call(t, ShopOpen(repo)(next), http.MethodGet, "/shop/api/cart", nil, nil)
		wantCode := http.StatusNotFound
		if open {
			wantCode = http.StatusNoContent
		}
		if rec.Code != wantCode {
			t.Errorf("%s: ShopOpen status = %d, want %d", c.shop, rec.Code, wantCode)
		}
		if rec.Code == http.StatusNotFound && !strings.Contains(rec.Body.String(), `"code":"shop_closed"`) {
			t.Errorf("%s: closed body = %s", c.shop, rec.Body.String())
		}
	}
}

// POST /shop/api/booking/hold gets the cart limiter (a hold can create a
// cart); the booking GETs stay unlimited.
func TestShopProxy_HoldIsRateLimited(t *testing.T) {
	f := newFakeCommerce(t)
	e := echo.New()
	admin := e.Group("/api/v1/admin")
	cartLimit := func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			return c.JSON(http.StatusTooManyRequests, map[string]string{"error": "limited"})
		}
	}
	RegisterShopRoutes(e, admin, f.config(t), nil, nil, cartLimit)

	rec := serve(e, httptest.NewRequest(http.MethodPost, "/shop/api/booking/hold", strings.NewReader("{}")))
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("hold: status = %d, want 429 from the limiter", rec.Code)
	}
	for _, target := range []string{"/shop/api/booking/hold/", "/shop/api/booking/x/../hold"} {
		if rec := serve(e, httptest.NewRequest(http.MethodPost, target, strings.NewReader("{}"))); rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", target, rec.Code)
		}
	}
	for _, target := range []string{"/shop/api/booking/times", "/shop/api/booking/days"} {
		if rec := serve(e, httptest.NewRequest(http.MethodGet, target, nil)); rec.Code != http.StatusOK {
			t.Errorf("GET %s: status = %d, want 200", target, rec.Code)
		}
	}
}

func TestShopProxy_PayCallbackCrossOrigin(t *testing.T) {
	f := newFakeCommerce(t)
	e := echo.New()
	e.IPExtractor = echo.ExtractIPDirect()
	admin := e.Group("/api/v1/admin")
	sameOrigin := func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			return c.JSON(http.StatusForbidden, map[string]string{"error": "cross-origin"})
		}
	}
	RegisterShopRoutes(e, admin, f.config(t), nil, sameOrigin, nil)

	req := httptest.NewRequest(http.MethodPost, "/shop/pay/cpay/ok", strings.NewReader("a=1"))
	req.Header.Set("Origin", "https://bank.example")
	req.Header.Set("X-Forwarded-For", "6.6.6.6, 7.7.7.7")
	req.RemoteAddr = "203.0.113.9:4000"
	if rec := serve(e, req); rec.Code != http.StatusOK {
		t.Fatalf("pay callback: status = %d, want 200", rec.Code)
	}
	reqs := f.requests()
	if len(reqs) != 1 || reqs[0].Path != "/shop/pay/cpay/ok" || reqs[0].Body != "a=1" {
		t.Fatalf("upstream saw %+v", reqs)
	}
	if got := reqs[0].Header.Values("X-Forwarded-For"); len(got) != 1 || got[0] != "203.0.113.9" {
		t.Errorf("X-Forwarded-For = %v, want the connecting address only", got)
	}
	// Other shop writes still need same origin; non-canonical pay paths 404.
	if rec := serve(e, httptest.NewRequest(http.MethodPost, "/shop/api/cart/items", nil)); rec.Code != http.StatusForbidden {
		t.Errorf("cart items: status = %d, want 403", rec.Code)
	}
	if rec := serve(e, httptest.NewRequest(http.MethodPost, "/shop/pay/cpay/ok/", nil)); rec.Code != http.StatusNotFound {
		t.Errorf("trailing slash: status = %d, want 404", rec.Code)
	}
}

// Every public /shop/* route refuses a body over shopBodyLimit with 413
// before anything reaches commerce, whether or not the client declares a
// Content-Length; a realistic checkout still passes.
func TestShopProxy_BodyLimit(t *testing.T) {
	f := newFakeCommerce(t)
	e := echo.New()
	admin := e.Group("/api/v1/admin")
	RegisterShopRoutes(e, admin, f.config(t), nil, nil, nil)

	big := `{"qty":1,"x":"` + strings.Repeat("A", shopBodyLimit) + `"}`
	routes := []struct{ method, path string }{
		{http.MethodPatch, "/shop/api/cart/items/1"},
		{http.MethodPost, "/shop/api/cart/items"},
		{http.MethodPost, "/shop/api/booking/hold"},
		{http.MethodPost, "/shop/api/checkout"},
		{http.MethodPost, "/shop/api/orders/tok/pay"},
		{http.MethodPost, "/shop/pay/cpay/push"},
	}
	for _, rt := range routes {
		for _, chunked := range []bool{false, true} {
			req := httptest.NewRequest(rt.method, rt.path, strings.NewReader(big))
			if chunked {
				// An unknown length, as with Transfer-Encoding: chunked.
				req.ContentLength = -1
				req.Body = io.NopCloser(strings.NewReader(big))
			}
			if rec := serve(e, req); rec.Code != http.StatusRequestEntityTooLarge {
				t.Errorf("%s %s (chunked=%v): status = %d, want 413", rt.method, rt.path, chunked, rec.Code)
			}
		}
	}
	if n := len(f.requests()); n != 0 {
		t.Fatalf("upstream got %d oversized requests, want 0", n)
	}

	// The largest legitimate checkout: every field at its cap in a script
	// that JSON-escapes to \uXXXX (6 bytes per character).
	field := strings.Repeat(`ж`, 200)
	checkout := `{"lang":"mk","buyer":{"name":"` + field + `","email":"a@b.mk","phone":"` + field +
		`"},"address":{"line1":"` + field + `","line2":"` + field + `","city":"` + field +
		`","postal_code":"` + field + `","country":"MK"},"note":"` + strings.Repeat(`ж`, 1000) +
		`","payment_method":"cod","expected_total_minor":100}`
	req := httptest.NewRequest(http.MethodPost, "/shop/api/checkout", strings.NewReader(checkout))
	req.ContentLength = -1
	req.Body = io.NopCloser(strings.NewReader(checkout))
	if rec := serve(e, req); rec.Code != http.StatusOK {
		t.Fatalf("checkout of %d bytes: status = %d, want 200", len(checkout), rec.Code)
	}
	reqs := f.requests()
	if len(reqs) != 1 || reqs[0].Body != checkout {
		t.Fatalf("upstream did not get the checkout body intact (%d requests)", len(reqs))
	}
	if got := reqs[0].Header.Get("Content-Length"); got != strconv.Itoa(len(checkout)) {
		t.Errorf("forwarded Content-Length = %q, want %d", got, len(checkout))
	}
}
