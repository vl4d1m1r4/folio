package middleware

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

func runHoneypot(t *testing.T, header *string) (rec *httptest.ResponseRecorder, ran bool) {
	t.Helper()
	e := echo.New()
	hp := Honeypot(2*time.Second, func(c echo.Context) error {
		return c.JSON(http.StatusCreated, map[string]any{})
	})
	e.POST("/x", func(c echo.Context) error {
		ran = true
		return c.NoContent(http.StatusNoContent)
	}, hp)
	req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader("{}"))
	if header != nil {
		req.Header.Set(HoneypotHeader, *header)
	}
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec, ran
}

func str(s string) *string { return &s }

func TestHoneypotPasses(t *testing.T) {
	rec, ran := runHoneypot(t, str("2500:0"))
	if !ran || rec.Code != http.StatusNoContent {
		t.Fatalf("ran=%v code=%d, want handler run with 204", ran, rec.Code)
	}
}

func TestHoneypotBoundary(t *testing.T) {
	rec, ran := runHoneypot(t, str("2000:0"))
	if !ran || rec.Code != http.StatusNoContent {
		t.Fatalf("ran=%v code=%d, want pass at the boundary", ran, rec.Code)
	}
}

func TestHoneypotRejectsMissing(t *testing.T) {
	cases := map[string]*string{
		"missing":   nil,
		"abc":       str("abc"),
		"negative":  str("-5:0"),
		"no trap":   str("100"),
		"bad trap":  str("2500:2"),
		"empty":     str(""),
		"extra":     str("2500:0:1"),
		"nonnum ms": str("1.5:0"),
		"overflow":  str("99999999999999999999:0"),
	}
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			rec, ran := runHoneypot(t, h)
			if ran {
				t.Fatal("inner handler ran for a request without a valid header")
			}
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("code = %d, want 400", rec.Code)
			}
			var body map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("body %q: %v", rec.Body.String(), err)
			}
			if body["error"] != HoneypotStaleMessage {
				t.Fatalf("error = %q, want %q", body["error"], HoneypotStaleMessage)
			}
		})
	}
}

func TestHoneypotLargeElapsedPasses(t *testing.T) {
	// Past the int64 nanosecond range of time.Duration: still a slow fill.
	rec, ran := runHoneypot(t, str("9223372036854775:0"))
	if !ran || rec.Code != http.StatusNoContent {
		t.Fatalf("ran=%v code=%d, want handler run with 204", ran, rec.Code)
	}
}

func TestHoneypotRejects(t *testing.T) {
	cases := map[string]*string{
		"trap set":  str("9000:1"),
		"too fast":  str("1999:0"),
		"zero":      str("0:0"),
		"fast trap": str("10:1"),
	}
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			rec, ran := runHoneypot(t, h)
			if ran {
				t.Fatal("inner handler ran for a bot request")
			}
			if rec.Code != http.StatusCreated {
				t.Fatalf("code = %d, want onBot 201", rec.Code)
			}
		})
	}
}

func TestHoneypotLogsReason(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	runHoneypot(t, str("1999:0"))
	runHoneypot(t, str("9000:1"))
	runHoneypot(t, nil)
	out := buf.String()
	for _, want := range []string{"reason=fast", "reason=trap", "reason=missing", "honeypot: rejected POST /x"} {
		if !strings.Contains(out, want) {
			t.Errorf("log %q missing %q", out, want)
		}
	}
}
