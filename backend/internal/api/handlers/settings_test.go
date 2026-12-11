package handlers

import (
	"net/http"
	"strings"
	"testing"

	"folio/internal/db"
	"folio/internal/models"
)

func newSettingsTestHandler(t *testing.T) (*SettingsHandler, *models.Repository) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	repo := models.NewRepository(database)
	return NewSettingsHandler(repo, "", false, nil), repo
}

func TestPutSettings_ShopCurrencyValidation(t *testing.T) {
	h, repo := newSettingsTestHandler(t)
	ctx := t.Context()

	for _, cur := range []string{"MK", "mkd", "EURO", "", "E1R"} {
		t.Run("reject "+cur, func(t *testing.T) {
			body := map[string]any{
				"site": map[string]any{"name": "should not be written"},
				"shop": map[string]any{"catalog_enabled": true, "currency": cur, "default_vat_rate_bp": 1800},
			}
			rec := call(t, h.PutSettings, http.MethodPut, "/admin/settings", body, nil)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
			}
			if got := errMsg(t, rec); got != "currency must be a 3-letter ISO code" {
				t.Errorf("message = %q", got)
			}
			if v, _ := repo.GetSetting(ctx, "shop"); v != "" {
				t.Errorf("shop written despite 422: %s", v)
			}
			if v, _ := repo.GetSetting(ctx, "site"); v != "" {
				t.Errorf("site written despite 422: %s", v)
			}
		})
	}

	body := map[string]any{"shop": map[string]any{"catalog_enabled": true, "currency": "EUR", "default_vat_rate_bp": 1800}}
	rec := call(t, h.PutSettings, http.MethodPut, "/admin/settings", body, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid currency: status = %d (body %s)", rec.Code, rec.Body.String())
	}
}

func TestPutSettings_OwnerEmailValidation(t *testing.T) {
	h, repo := newSettingsTestHandler(t)
	ctx := t.Context()

	for _, addr := range []string{"owner", "owner@", "owner@example", "a b@example.com", "@example.com", strings.Repeat("a", 200) + "@example.com"} {
		t.Run("reject "+addr, func(t *testing.T) {
			body := map[string]any{"shop": map[string]any{"currency": "MKD", "owner_email": addr}}
			rec := call(t, h.PutSettings, http.MethodPut, "/admin/settings", body, nil)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
			}
			if got := errMsg(t, rec); got != "owner email is not a valid address" {
				t.Errorf("message = %q", got)
			}
			if v, _ := repo.GetSetting(ctx, "shop"); v != "" {
				t.Errorf("shop written despite 422: %s", v)
			}
		})
	}

	for _, addr := range []string{"", "owner@example.com"} {
		body := map[string]any{"shop": map[string]any{"currency": "MKD", "owner_email": addr}}
		rec := call(t, h.PutSettings, http.MethodPut, "/admin/settings", body, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("owner_email %q: status = %d (body %s)", addr, rec.Code, rec.Body.String())
		}
	}
	// Absent is fine too.
	body := map[string]any{"shop": map[string]any{"currency": "MKD"}}
	if rec := call(t, h.PutSettings, http.MethodPut, "/admin/settings", body, nil); rec.Code != http.StatusOK {
		t.Fatalf("no owner_email: status = %d", rec.Code)
	}
}
