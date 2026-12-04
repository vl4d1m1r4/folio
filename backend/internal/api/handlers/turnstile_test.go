package handlers

import (
	"context"
	"encoding/json"
	"errors"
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

func TestRebuildIfTurnstileChanged(t *testing.T) {
	_, repo, _, _ := newSchedulerTest(t, schedNow) // in-memory repo
	ctx := context.Background()
	calls := 0
	var rebuildErr error
	rebuild := func() error { calls++; return rebuildErr }
	run := func(key string) {
		t.Helper()
		if err := RebuildIfTurnstileChanged(ctx, repo, key, rebuild); err != nil && rebuildErr == nil {
			t.Fatalf("unexpected error: %v", err)
		}
	}

	run("") // never configured: the existing build is right
	if calls != 0 {
		t.Fatalf("calls = %d after empty key on fresh install, want 0", calls)
	}
	run("0xA") // turned on: the HTML has no widget yet
	if calls != 1 {
		t.Fatalf("calls = %d after enabling, want 1", calls)
	}
	run("0xA") // unchanged
	if calls != 1 {
		t.Fatalf("calls = %d with unchanged key, want 1", calls)
	}
	rebuildErr = errors.New("build failed")
	run("0xB") // changed, but the build fails: try again next boot
	rebuildErr = nil
	run("0xB")
	if calls != 3 {
		t.Fatalf("calls = %d, want 3 (failed build retried)", calls)
	}
	run("") // turned off: remove the widget
	if calls != 4 {
		t.Fatalf("calls = %d after disabling, want 4", calls)
	}
}
