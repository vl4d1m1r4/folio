package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
)

func TestStaticCacheControl(t *testing.T) {
	cases := []struct {
		target string
		want   string
	}{
		// Pages must be revalidated, or stale HTML pairs with newer assets.
		{"/", "no-cache"},
		{"/mk/", "no-cache"},
		{"/en/blog/some-post/", "no-cache"},
		{"/admin/", "no-cache"},
		{"/admin/settings", "no-cache"},
		// An unversioned asset URL can change content at any time.
		{"/site-assets/tailwind.css", "no-cache"},
		// Content-hashed asset URLs never change content.
		{"/site-assets/tailwind.css?v=b1c2d07f6a", "public, max-age=31536000, immutable"},
		{"/admin/assets/index-Bx1y2z.js", "public, max-age=31536000, immutable"},
		// Left alone: API responses set their own headers, uploads are UUID-named.
		{"/api/v1/articles", ""},
		{"/uploads/abc.jpg", ""},
	}
	for _, tc := range cases {
		e := echo.New()
		req := httptest.NewRequest(http.MethodGet, tc.target, nil)
		rec := httptest.NewRecorder()
		h := StaticCacheControl()(func(c echo.Context) error { return c.NoContent(http.StatusOK) })
		if err := h(e.NewContext(req, rec)); err != nil {
			t.Fatalf("%s: %v", tc.target, err)
		}
		if got := rec.Header().Get(echo.HeaderCacheControl); got != tc.want {
			t.Errorf("%s: Cache-Control = %q, want %q", tc.target, got, tc.want)
		}
	}
}
