package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
)

func turnstileSiteKey(t *testing.T, siteKey, secret string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/config/turnstile", nil)
	rec := httptest.NewRecorder()
	if err := TurnstileConfig(siteKey, secret)(echo.New().NewContext(req, rec)); err != nil {
		t.Fatalf("handler error: %v", err)
	}
	var out map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out["site_key"]
}

func TestTurnstileConfigReturnsSiteKey(t *testing.T) {
	if got := turnstileSiteKey(t, "0xSITE", "0xSECRET"); got != "0xSITE" {
		t.Errorf("site_key = %q, want 0xSITE", got)
	}
}

// Without the secret the backend can't verify tokens, so the site must not
// show a widget whose answer would be ignored.
func TestTurnstileConfigEmptyWithoutSecret(t *testing.T) {
	if got := turnstileSiteKey(t, "0xSITE", ""); got != "" {
		t.Errorf("site_key = %q, want empty", got)
	}
}
