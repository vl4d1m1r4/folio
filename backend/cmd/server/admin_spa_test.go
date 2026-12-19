package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

// The admin (and its OAuth consent page) must not be framed by another
// site; the public site at / keeps its own headers.
func TestAdminSPAHandlerDeniesFraming(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html>spa"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "app.js"), []byte("js"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := echo.New()
	h := adminSPAHandler(dir)
	e.GET("/admin", h)
	e.GET("/admin/*", h)
	e.GET("/", func(c echo.Context) error { return c.String(http.StatusOK, "site") })

	for _, path := range []string{"/admin", "/admin/oauth/authorize?client_id=x&state=y", "/admin/assets/app.js"} {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", path, rec.Code)
		}
		if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("%s: X-Frame-Options = %q, want DENY", path, got)
		}
		if got := rec.Header().Get("Content-Security-Policy"); got != "frame-ancestors 'none'" {
			t.Errorf("%s: Content-Security-Policy = %q", path, got)
		}
	}

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/oauth/authorize", nil))
	if body := rec.Body.String(); body != "<!doctype html>spa" {
		t.Errorf("SPA fallback body = %q", body)
	}

	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Header().Get("X-Frame-Options") != "" || rec.Header().Get("Content-Security-Policy") != "" {
		t.Errorf("site at / got admin frame headers: %v", rec.Header())
	}
}

func TestUploadsNoSniff(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.webp"), []byte("RIFF"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := echo.New()
	registerUploads(e, dir)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/uploads/a.webp", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "RIFF" {
		t.Fatalf("status %d body %q", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/uploads/missing.webp", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing: %d", rec.Code)
	}
}

// Everything under /uploads is sandboxed (an SVG or HTML file opened
// directly runs no script with the admin's origin), except PDFs, which the
// browsers' viewers can't show under a CSP sandbox.
func TestUploadsSandboxed(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"a.png":   "\x89PNG\r\n\x1a\n",
		"b.svg":   `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"c.html":  "<script>alert(1)</script>",
		"d.pdf":   "%PDF-1.4\n",
		"e.PDF":   "%PDF-1.4\n",
		"f.woff2": "wOF2",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e := echo.New()
	registerUploads(e, dir)
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	for _, path := range []string{"/uploads/a.png", "/uploads/b.svg", "/uploads/c.html", "/uploads/f.woff2", "/uploads/missing.png", "/uploads/c.html?x=.pdf", "/uploads/c%2Ehtml"} {
		rec := get(path)
		if got := rec.Header().Get("Content-Security-Policy"); got != uploadsCSP {
			t.Errorf("%s: CSP = %q", path, got)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options = %q", path, got)
		}
	}
	if !strings.HasPrefix(uploadsCSP, "sandbox;") {
		t.Fatalf("uploadsCSP = %q", uploadsCSP)
	}
	if rec := get("/uploads/b.svg"); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/svg+xml" {
		t.Errorf("svg: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, path := range []string{"/uploads/d.pdf", "/uploads/e.PDF", "/uploads/d%2Epdf"} {
		rec := get(path)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/pdf" {
			t.Errorf("%s: %d %q", path, rec.Code, rec.Header().Get("Content-Type"))
		}
		if got := rec.Header().Get("Content-Security-Policy"); got != "" {
			t.Errorf("%s: CSP = %q, want none", path, got)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options = %q", path, got)
		}
	}
}
