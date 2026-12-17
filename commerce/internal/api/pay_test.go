package api_test

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"folio-commerce/internal/api"
	"folio-commerce/internal/db"
	"folio-commerce/internal/payments"
	"folio-commerce/internal/store"

	"github.com/labstack/echo/v4"
)

var payProviders = map[string]payments.Secret{
	"cpay": {"checksum_key": "k"},
	"halk": {"store_key": "k"},
}

// payApp is checkoutApp with card payment on through provider in mode.
func payApp(t *testing.T, provider string, mode payments.Mode, mock bool, cfg api.Config) (*echo.Echo, *store.Store) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	st := store.New(d)
	st.Cipher = payments.NewCipher("0123456789abcdef0123456789abcdef")
	st.MockAllowed = mock
	st.PublicURL = "https://shop.example"
	cfg.Secret, cfg.PublicURL = secret, "https://shop.example"
	e := api.New(st, cfg)
	seedCheckout(t, e, st)
	set := payments.Settings{Provider: provider, Mode: mode, MerchantID: "m1", MerchantName: "Shop <&>"}
	if mode == payments.ModeProd {
		set.CheckoutURL = "https://bank.example/pay"
	}
	if err := st.SaveCardConfig(context.Background(), true, set, 30, payProviders[provider]); err != nil {
		t.Fatal(err)
	}
	return e, st
}

func cardCheckout(t *testing.T, e *echo.Echo) paymentResp {
	t.Helper()
	ck := fillCart(t, e, 40, 1)
	body := checkoutBody(135000)
	body["payment_method"] = "card"
	rec := checkout(t, e, body, ck)
	if rec.Code != http.StatusCreated {
		t.Fatalf("checkout: %d %s", rec.Code, rec.Body)
	}
	return decode[paymentResp](t, rec.Body.Bytes())
}

func postForm(e *echo.Echo, target string, v url.Values, remote string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if remote != "" {
		req.RemoteAddr = remote
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

var (
	formAction = regexp.MustCompile(`<form method="post" action="([^"]*)"`)
	hiddenRe   = regexp.MustCompile(`<input type="hidden" name="([^"]*)" value="([^"]*)">`)
)

// parseForm reads the action and hidden fields of a rendered page.
func parseForm(t *testing.T, body string) (string, url.Values) {
	t.Helper()
	m := formAction.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no form in %s", body)
	}
	v := url.Values{}
	for _, f := range hiddenRe.FindAllStringSubmatch(body, -1) {
		v.Set(html.UnescapeString(f[1]), html.UnescapeString(f[2]))
	}
	return html.UnescapeString(m[1]), v
}

func toValues(m map[string]string) url.Values {
	v := url.Values{}
	for k, s := range m {
		v.Set(k, s)
	}
	return v
}

func TestPayMock_ApproveFlow(t *testing.T) {
	for provider := range payProviders {
		t.Run(provider, func(t *testing.T) {
			e, st := payApp(t, provider, payments.ModeMock, true, api.Config{})
			r := cardCheckout(t, e)

			q := toValues(r.Payment.Fields)
			page := httptest.NewRecorder()
			e.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/shop/pay/mock?"+q.Encode(), nil))
			if page.Code != 200 || !strings.Contains(page.Body.String(), "1350.00 MKD") ||
				!strings.Contains(page.Body.String(), "Shop &lt;&amp;&gt;") {
				t.Fatalf("mock page: %d %s", page.Code, page.Body)
			}
			action, fields := parseForm(t, page.Body.String())
			fields.Set("action", "approve")
			sub := postForm(e, action, fields, "")
			if sub.Code != 200 {
				t.Fatalf("approve: %d %s", sub.Code, sub.Body)
			}
			target, ret := parseForm(t, sub.Body.String())
			want := "https://shop.example/shop/pay/" + provider + "/ok"
			if target != want {
				t.Fatalf("target = %q", target)
			}
			back := postForm(e, strings.TrimPrefix(target, "https://shop.example"), ret, "")
			loc := back.Header().Get("Location")
			if back.Code != http.StatusSeeOther ||
				loc != "https://shop.example/mk/order.html?t="+r.Order.Token+"&pay=ok" {
				t.Fatalf("return: %d %q %s", back.Code, loc, back.Body)
			}
			if n := count(t, st, `SELECT COUNT(*) FROM orders WHERE paid_at IS NOT NULL`); n != 1 {
				t.Fatalf("paid orders = %d", n)
			}

			// A tampered return is a plain 400 and pays nothing more.
			ret.Set(map[string]string{"cpay": "AmountToPay", "halk": "amount"}[provider], "1")
			bad := postForm(e, "/shop/pay/"+provider+"/ok", ret, "")
			if bad.Code != 400 || strings.Contains(bad.Body.String(), "<") {
				t.Fatalf("tampered: %d %s", bad.Code, bad.Body)
			}
		})
	}
}

func TestPayMock_DeclineFlow(t *testing.T) {
	e, st := payApp(t, "halk", payments.ModeMock, true, api.Config{})
	r := cardCheckout(t, e)
	fields := toValues(r.Payment.Fields)
	fields.Set("action", "decline")
	sub := postForm(e, "/shop/pay/mock", fields, "")
	target, ret := parseForm(t, sub.Body.String())
	if target != "https://shop.example/shop/pay/halk/fail" {
		t.Fatalf("target = %q", target)
	}
	back := postForm(e, "/shop/pay/halk/fail", ret, "")
	if back.Code != http.StatusSeeOther || !strings.HasSuffix(back.Header().Get("Location"), "&pay=failed") {
		t.Fatalf("return: %d %q", back.Code, back.Header().Get("Location"))
	}
	if n := count(t, st, `SELECT COUNT(*) FROM payment_attempts WHERE status = 'failed'`); n != 1 {
		t.Fatalf("failed attempts = %d", n)
	}
}

func TestPayMock_RejectsTamperedForm(t *testing.T) {
	e, _ := payApp(t, "cpay", payments.ModeMock, true, api.Config{})
	r := cardCheckout(t, e)
	fields := toValues(r.Payment.Fields)
	fields.Set("AmountToPay", "100")
	if rec := postForm(e, "/shop/pay/mock", fields, ""); rec.Code != 400 {
		t.Fatalf("tampered mock: %d", rec.Code)
	}
}

func TestPayMock_NotRegisteredWithoutFlag(t *testing.T) {
	for provider := range payProviders {
		e, _ := payApp(t, provider, payments.ModeTest, false, api.Config{})
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/shop/pay/mock", nil))
		if rec.Code != 404 {
			t.Fatalf("%s: mock = %d", provider, rec.Code)
		}
	}
}

func TestCPayPush_RejectsOutsideCIDRInProd(t *testing.T) {
	cidr := netip.MustParsePrefix("203.0.113.0/24")
	e, st := payApp(t, "cpay", payments.ModeProd, false, api.Config{CPayPushCIDRs: []netip.Prefix{cidr}})
	r := cardCheckout(t, e)
	v := toValues(r.Payment.Fields)
	if rec := postForm(e, "/shop/pay/cpay/push", v, "198.51.100.7:4000"); rec.Code != 403 {
		t.Fatalf("outside: %d %s", rec.Code, rec.Body)
	}
	// Through Folio (loopback) the forwarded address counts.
	req := httptest.NewRequest(http.MethodPost, "/shop/pay/cpay/push", strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Forwarded-For", "198.51.100.7")
	req.RemoteAddr = "127.0.0.1:5000"
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatalf("forwarded outside: %d", rec.Code)
	}
	// Inside the network, an unsigned (unreturned) form is still rejected.
	if rec := postForm(e, "/shop/pay/cpay/push", v, "203.0.113.9:4000"); rec.Code != 400 {
		t.Fatalf("inside, unsigned: %d %s", rec.Code, rec.Body)
	}
	if n := count(t, st, `SELECT COUNT(*) FROM orders WHERE paid_at IS NOT NULL`); n != 0 {
		t.Fatalf("paid = %d", n)
	}
}

func TestCPayPush_PaysMockAttempt(t *testing.T) {
	e, st := payApp(t, "cpay", payments.ModeMock, true, api.Config{})
	r := cardCheckout(t, e)
	mock := payments.Settings{Provider: "cpay", Mode: payments.ModeMock, MerchantID: "m1", MerchantName: "Shop"}
	ret, err := payments.CPay{}.MockReturn(mock, payProviders["cpay"], payments.Form{Fields: r.Payment.Fields}, true)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		push := postForm(e, "/shop/pay/cpay/push", ret, "198.51.100.7:4000")
		if push.Code != 200 || push.Body.String() != "OK" {
			t.Fatalf("push: %d %s", push.Code, push.Body)
		}
	}
	if n := count(t, st, `SELECT COUNT(*) FROM outbox WHERE type = 'order.paid'`); n != 1 {
		t.Fatalf("order.paid = %d", n)
	}
	// The route's provider must be the attempt's.
	if rec := postForm(e, "/shop/pay/halk/ok", ret, ""); rec.Code != 400 {
		t.Fatalf("wrong provider: %d", rec.Code)
	}
}

func TestPay_MockAttemptRefusedWhenMockOff(t *testing.T) {
	e, st := payApp(t, "cpay", payments.ModeMock, true, api.Config{})
	r := cardCheckout(t, e)
	page := httptest.NewRecorder()
	e.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/shop/pay/mock?"+toValues(r.Payment.Fields).Encode(), nil))
	action, fields := parseForm(t, page.Body.String())
	fields.Set("action", "approve")
	sub := postForm(e, action, fields, "")
	target, ret := parseForm(t, sub.Body.String())

	st.MockAllowed = false
	back := postForm(e, strings.TrimPrefix(target, "https://shop.example"), ret, "")
	if back.Code != 400 {
		t.Fatalf("return: %d %s", back.Code, back.Body)
	}
	if n := count(t, st, `SELECT COUNT(*) FROM orders WHERE paid_at IS NOT NULL`); n != 0 {
		t.Fatalf("paid orders = %d", n)
	}
}
