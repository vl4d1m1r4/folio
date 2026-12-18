package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"folio/internal/emails"
	"folio/internal/models"
	"folio/internal/services"

	"github.com/labstack/echo/v4"
)

// SettingsHandler handles reading and writing site settings.
type SettingsHandler struct {
	repo            *models.Repository
	emailProvider   string
	emailConfigured bool
	emailSvc        services.EmailSender
	// afterShopSave resyncs the commerce catalog after a save that changed
	// the shop currency or the languages; nil when commerce is off.
	afterShopSave func(ctx context.Context) error
}

// SetAfterShopSave sets the hook run after a save that changed the shop
// currency or the languages.
func (h *SettingsHandler) SetAfterShopSave(fn func(ctx context.Context) error) { h.afterShopSave = fn }

// NewSettingsHandler creates a new SettingsHandler.
func NewSettingsHandler(repo *models.Repository, emailProvider string, emailConfigured bool, emailSvc services.EmailSender) *SettingsHandler {
	return &SettingsHandler{repo: repo, emailProvider: emailProvider, emailConfigured: emailConfigured, emailSvc: emailSvc}
}

// settingsKeys is the canonical set of top-level settings keys.
var settingsKeys = []string{
	"site",
	"theme",
	"nav_links",
	"footer_links",
	"social_links",
	"home_sections",
	"header_sections",
	"footer_sections",
	"article_sections",
	"languages",
	"ui_strings",
	"custom_code",
	"block_patterns",
	"shop",
	"product_sections",
	"product_card",
	"robots_txt",
}

// GetSettings — GET /api/v1/admin/settings
// Returns a JSON object whose keys are settings keys and values are already-parsed JSON.
func (h *SettingsHandler) GetSettings(c echo.Context) error {
	all, err := h.repo.GetAllSettings(c.Request().Context())
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load settings")
	}

	result := make(map[string]json.RawMessage, len(settingsKeys)+1)
	for _, k := range settingsKeys {
		if v, ok := all[k]; ok && v != "" {
			result[k] = json.RawMessage(v)
		} else {
			result[k] = json.RawMessage("null")
		}
	}

	// Computed read-only field — not stored in DB.
	type emailStatus struct {
		Provider   string `json:"provider"`
		Configured bool   `json:"configured"`
	}
	esRaw, _ := json.Marshal(emailStatus{Provider: h.emailProvider, Configured: h.emailConfigured})
	result["email_status"] = json.RawMessage(esRaw)

	// Global version stamp for optimistic concurrency.
	stamp, err := h.repo.GetSettingsMaxUpdatedAt(c.Request().Context())
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load settings version")
	}
	if stamp != "" {
		stampJSON, _ := json.Marshal(stamp)
		result["settings_updated_at"] = json.RawMessage(stampJSON)
	}

	return c.JSON(http.StatusOK, result)
}

// PutSettings — PUT /api/v1/admin/settings
// Accepts a JSON object of key→value pairs.  Only recognised keys are stored.
func (h *SettingsHandler) PutSettings(c echo.Context) error {
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(c.Request().Body).Decode(&raw); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}

	// Extract optional concurrency stamp — not a stored settings key.
	var knownUpdatedAt string
	if v, ok := raw["settings_updated_at"]; ok {
		_ = json.Unmarshal(v, &knownUpdatedAt)
		delete(raw, "settings_updated_at")
	}

	allowed := make(map[string]struct{}, len(settingsKeys))
	for _, k := range settingsKeys {
		allowed[k] = struct{}{}
	}

	// Validate before writing anything so a rejected request stores nothing.
	if v, ok := raw["shop"]; ok && string(v) != "null" {
		var shop struct {
			Currency   string `json:"currency"`
			OwnerEmail string `json:"owner_email"`
		}
		if err := json.Unmarshal(v, &shop); err != nil {
			return respondError(c, http.StatusUnprocessableEntity, "invalid shop settings")
		}
		if !validCurrency(shop.Currency) {
			return respondError(c, http.StatusUnprocessableEntity, "currency must be a 3-letter ISO code")
		}
		if shop.OwnerEmail != "" && !validEmailAddress(shop.OwnerEmail) {
			return respondError(c, http.StatusUnprocessableEntity, "owner email is not a valid address")
		}
	}

	ctx := c.Request().Context()
	var catalogBefore string
	if h.afterShopSave != nil {
		catalogBefore = h.catalogInputs(ctx)
	}
	for k, v := range raw {
		if _, ok := allowed[k]; !ok {
			continue
		}
		if err := h.repo.SetSettingIfFresh(ctx, k, string(v), knownUpdatedAt); err != nil {
			if errors.Is(err, models.ErrStaleWrite) {
				return respondError(c, http.StatusConflict, "This record was modified by someone else since you opened it. Reload to get the latest version.")
			}
			return respondError(c, http.StatusInternalServerError, "failed to save setting: "+k)
		}
		// After first successful write the stamp is consumed — remaining keys in
		// this same request are written unconditionally (same save operation).
		knownUpdatedAt = ""
	}

	// The commerce catalog depends on the currency and the languages (variant
	// titles). Resync only when one of them changed; the settings are saved
	// either way, so a failure is a warning, not an error.
	if h.afterShopSave != nil && h.catalogInputs(ctx) != catalogBefore {
		if err := h.afterShopSave(context.WithoutCancel(ctx)); err != nil {
			return c.JSON(http.StatusOK, map[string]string{
				"message":          "settings saved",
				"commerce_warning": syncFailedMessage(err),
			})
		}
	}

	return msgResponse(c, http.StatusOK, "settings saved")
}

// catalogInputs returns the stored settings the commerce catalog depends on
// (shop currency and languages) in a canonical form for comparison.
func (h *SettingsHandler) catalogInputs(ctx context.Context) string {
	currency := ""
	if raw, err := h.repo.GetSetting(ctx, "shop"); err == nil && raw != "" {
		var shop struct {
			Currency string `json:"currency"`
		}
		if json.Unmarshal([]byte(raw), &shop) == nil {
			currency = shop.Currency
		}
	}
	langs := ""
	if raw, err := h.repo.GetSetting(ctx, "languages"); err == nil && raw != "" {
		var v any
		if json.Unmarshal([]byte(raw), &v) == nil {
			b, _ := json.Marshal(v) // re-encoded so formatting changes don't count
			langs = string(b)
		} else {
			langs = raw
		}
	}
	return currency + "\x00" + langs
}

// SendTestEmail — POST /api/v1/admin/settings/test-email
// Sends a test email to the supplied address using the configured provider.
func (h *SettingsHandler) SendTestEmail(c echo.Context) error {
	if !h.emailConfigured {
		return respondError(c, http.StatusUnprocessableEntity, "email is not configured — set the required environment variables and restart the server")
	}

	var body struct {
		To string `json:"to"`
	}
	if err := json.NewDecoder(c.Request().Body).Decode(&body); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}
	body.To = strings.TrimSpace(body.To)
	if body.To == "" || !strings.Contains(body.To, "@") {
		return respondError(c, http.StatusBadRequest, "valid recipient email is required")
	}

	ctx := c.Request().Context()
	site := siteSetting(ctx, h.repo).Name
	if site == "" {
		site = "Folio"
	}
	subject, htmlBody, err := emails.RenderTest(site, ownerEmailStrings(ctx, h.repo, nil))
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to render test email: "+err.Error())
	}
	if err := h.emailSvc.SendEmail(ctx, body.To, subject, htmlBody); err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to send test email: "+err.Error())
	}

	return msgResponse(c, http.StatusOK, "test email sent to "+body.To)
}
