package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/labstack/echo/v4"

	"folio/internal/config"
	"folio/internal/db"
	"folio/internal/models"
)

func newCustomCodeTestHandler(t *testing.T) (*PublicHandler, *models.Repository) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	repo := models.NewRepository(database)
	return NewPublicHandler(repo, &config.Config{}), repo
}

func getCustomCode(t *testing.T, h *PublicHandler) map[string]any {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/config/custom-code", nil)
	rec := httptest.NewRecorder()
	if err := h.GetCustomCode(echo.New().NewContext(req, rec)); err != nil {
		t.Fatalf("handler error: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return out
}

func assertCustomCode(t *testing.T, got map[string]any, css, js, siteHTML string) {
	t.Helper()
	want := map[string]any{"css": css, "js": js, "site_html": siteHTML}
	if len(got) != len(want) {
		t.Fatalf("keys = %v, want exactly css, js, site_html", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %#v, want %#v", k, got[k], v)
		}
	}
}

func TestGetCustomCode_Unset(t *testing.T) {
	h, _ := newCustomCodeTestHandler(t)
	assertCustomCode(t, getCustomCode(t, h), "", "", "")
}

func TestGetCustomCode_Stored(t *testing.T) {
	h, repo := newCustomCodeTestHandler(t)
	if err := repo.SetSetting(context.Background(), "custom_code", `{"css":"a{}","js":"x()","site_html":"<b>"}`); err != nil {
		t.Fatal(err)
	}
	assertCustomCode(t, getCustomCode(t, h), "a{}", "x()", "<b>")
}

func TestGetCustomCode_Partial(t *testing.T) {
	h, repo := newCustomCodeTestHandler(t)
	if err := repo.SetSetting(context.Background(), "custom_code", `{"css":"a{}"}`); err != nil {
		t.Fatal(err)
	}
	assertCustomCode(t, getCustomCode(t, h), "a{}", "", "")
}

func TestGetCustomCode_Invalid(t *testing.T) {
	for _, raw := range []string{"not json", "null", `"str"`, `{"css":5}`} {
		t.Run(raw, func(t *testing.T) {
			h, repo := newCustomCodeTestHandler(t)
			if err := repo.SetSetting(context.Background(), "custom_code", raw); err != nil {
				t.Fatal(err)
			}
			assertCustomCode(t, getCustomCode(t, h), "", "", "")
		})
	}
}

func TestGetCustomCode_DropsUnknown(t *testing.T) {
	h, repo := newCustomCodeTestHandler(t)
	if err := repo.SetSetting(context.Background(), "custom_code", `{"css":"a","evil":1}`); err != nil {
		t.Fatal(err)
	}
	assertCustomCode(t, getCustomCode(t, h), "a", "", "")
}

func TestSettingsKeys_IncludesCustomCode(t *testing.T) {
	if !slices.Contains(settingsKeys, "custom_code") {
		t.Fatal(`settingsKeys does not contain "custom_code"`)
	}
}
