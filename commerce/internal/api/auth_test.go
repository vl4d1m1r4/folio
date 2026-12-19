package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"folio-commerce/internal/api"

	"github.com/labstack/echo/v4"
)

const secret = "test-secret-0123456789abcdef0123456789"

func TestRequireInternal(t *testing.T) {
	e := echo.New()
	e.GET("/x", func(c echo.Context) error { return c.String(200, "ok") }, api.RequireInternal(secret))
	cases := []struct {
		name, remote, auth string
		want               int
	}{
		{"v4 loopback ok", "127.0.0.1:5000", "Bearer " + secret, 200},
		{"v6 loopback ok", "[::1]:5000", "Bearer " + secret, 200},
		{"remote ip", "10.0.0.2:5000", "Bearer " + secret, 401},
		{"no bearer", "127.0.0.1:5000", "", 401},
		{"wrong bearer", "127.0.0.1:5000", "Bearer nope", 401},
		{"no scheme", "127.0.0.1:5000", secret, 401},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/x", nil)
			req.RemoteAddr = c.remote
			req.Header.Set("X-Forwarded-For", "127.0.0.1")
			if c.auth != "" {
				req.Header.Set("Authorization", c.auth)
			}
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != c.want {
				t.Fatalf("code = %d, want %d", rec.Code, c.want)
			}
			if c.want == 401 {
				if got := rec.Body.String(); got != `{"error":"unauthorized","code":"unauthorized"}`+"\n" {
					t.Fatalf("body = %q", got)
				}
			}
		})
	}
}

func TestHealth(t *testing.T) {
	e := api.New(nil, api.Config{Secret: secret})
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/shop/api/health", nil))
	if rec.Code != 200 || rec.Body.String() != `{"ok":true}`+"\n" {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
}
