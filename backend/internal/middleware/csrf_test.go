package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

func TestSameOrigin(t *testing.T) {
	cases := []struct {
		name, method, fetchSite, origin, host string
		want                                  int
	}{
		{"GET cross-site is safe", http.MethodGet, "cross-site", "", "folio.test", 200},
		{"POST same-origin", http.MethodPost, "same-origin", "", "folio.test", 200},
		{"POST none (typed URL / bookmark)", http.MethodPost, "none", "", "folio.test", 200},
		{"POST cross-site", http.MethodPost, "cross-site", "", "folio.test", 403},
		{"POST same-site", http.MethodPost, "same-site", "", "folio.test", 403},
		{"PUT cross-site", http.MethodPut, "cross-site", "", "folio.test", 403},
		{"DELETE cross-site", http.MethodDelete, "cross-site", "", "folio.test", 403},
		{"PATCH cross-site", http.MethodPatch, "cross-site", "", "folio.test", 403},
		{"no fetch-site, foreign Origin", http.MethodPost, "", "http://evil.test", "folio.test", 403},
		{"no fetch-site, matching Origin", http.MethodPost, "", "https://folio.test", "folio.test", 200},
		{"no fetch-site, no Origin (non-browser)", http.MethodPost, "", "", "folio.test", 200},
		{"no fetch-site, Origin null", http.MethodPost, "", "null", "folio.test", 403},
		{"Vite proxy: same-origin wins over Host mismatch", http.MethodPost, "same-origin", "http://localhost:5173", "localhost:8080", 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := echo.New()
			h := SameOrigin()(func(c echo.Context) error { return c.String(200, "ok") })
			req := httptest.NewRequest(tc.method, "/api/v1/admin/x", nil)
			req.Host = tc.host
			if tc.fetchSite != "" {
				req.Header.Set("Sec-Fetch-Site", tc.fetchSite)
			}
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			rec := httptest.NewRecorder()
			if err := h(e.NewContext(req, rec)); err != nil {
				t.Fatal(err)
			}
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
			if tc.want == 403 && !strings.Contains(rec.Body.String(), `"cross-site request blocked"`) {
				t.Errorf("403 body = %s", rec.Body)
			}
		})
	}
}
