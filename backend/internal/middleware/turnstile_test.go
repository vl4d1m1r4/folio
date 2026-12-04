package middleware

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/labstack/echo/v4"
)

// fakeSiteverify stands in for Cloudflare's siteverify endpoint.
type fakeSiteverify struct {
	calls  int
	form   url.Values
	status int
	body   string
}

func (f *fakeSiteverify) server(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls++
		_ = r.ParseForm()
		f.form = r.PostForm
		w.WriteHeader(f.status)
		_, _ = w.Write([]byte(f.body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func turnstileRequest(t *testing.T, secret, verifyURL, token string) int {
	t.Helper()
	e := echo.New()
	e.POST("/form", func(c echo.Context) error {
		return c.NoContent(http.StatusOK)
	}, Turnstile(secret, verifyURL, http.DefaultClient))
	req := httptest.NewRequest(http.MethodPost, "/form", nil)
	req.RemoteAddr = "203.0.113.5:1234"
	if token != "" {
		req.Header.Set(TurnstileTokenHeader, token)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec.Code
}

func TestTurnstileDisabledWithoutSecret(t *testing.T) {
	if code := turnstileRequest(t, "", "http://127.0.0.1:1", ""); code != http.StatusOK {
		t.Fatalf("got %d, want 200", code)
	}
}

func TestTurnstileMissingTokenRejectedWithoutCallingCloudflare(t *testing.T) {
	f := &fakeSiteverify{status: http.StatusOK, body: `{"success":true}`}
	srv := f.server(t)
	if code := turnstileRequest(t, "sec", srv.URL, ""); code != http.StatusForbidden {
		t.Fatalf("got %d, want 403", code)
	}
	if f.calls != 0 {
		t.Fatalf("siteverify called %d times, want 0", f.calls)
	}
}

func TestTurnstileValidTokenPasses(t *testing.T) {
	f := &fakeSiteverify{status: http.StatusOK, body: `{"success":true}`}
	srv := f.server(t)
	if code := turnstileRequest(t, "sec", srv.URL, "tok"); code != http.StatusOK {
		t.Fatalf("got %d, want 200", code)
	}
	for k, want := range map[string]string{"secret": "sec", "response": "tok", "remoteip": "203.0.113.5"} {
		if got := f.form.Get(k); got != want {
			t.Errorf("siteverify %s = %q, want %q", k, got, want)
		}
	}
}

func TestTurnstileRejectedToken(t *testing.T) {
	f := &fakeSiteverify{status: http.StatusOK, body: `{"success":false,"error-codes":["invalid-input-response"]}`}
	srv := f.server(t)
	if code := turnstileRequest(t, "sec", srv.URL, "bad"); code != http.StatusForbidden {
		t.Fatalf("got %d, want 403", code)
	}
}

func TestTurnstileFailsClosedWhenCloudflareErrors(t *testing.T) {
	f := &fakeSiteverify{status: http.StatusInternalServerError, body: `oops`}
	srv := f.server(t)
	if code := turnstileRequest(t, "sec", srv.URL, "tok"); code != http.StatusServiceUnavailable {
		t.Fatalf("got %d, want 503", code)
	}
	if code := turnstileRequest(t, "sec", "http://127.0.0.1:1", "tok"); code != http.StatusServiceUnavailable {
		t.Fatalf("unreachable: got %d, want 503", code)
	}
}

func TestTurnstileKeysNeedsBoth(t *testing.T) {
	cases := []struct{ site, secret, wantSite, wantSecret string }{
		{"s", "x", "s", "x"},
		{"s", "", "", ""},
		{"", "x", "", ""}, // secret alone would reject every post: the site has no widget
		{" ", "x", "", ""},
		{"", "", "", ""},
	}
	for _, tc := range cases {
		site, secret := TurnstileKeys(tc.site, tc.secret)
		if site != tc.wantSite || secret != tc.wantSecret {
			t.Errorf("TurnstileKeys(%q, %q) = (%q, %q), want (%q, %q)",
				tc.site, tc.secret, site, secret, tc.wantSite, tc.wantSecret)
		}
	}
}
