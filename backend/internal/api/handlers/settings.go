package handlers

import (
	"context"
	"encoding/json"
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
	core            *services.Core
	emailProvider   string
	emailConfigured bool
	emailSvc        services.EmailSender
}

// SetAfterShopSave sets the hook run after a save that changed the shop
// currency or the languages, on the handler's service core.
func (h *SettingsHandler) SetAfterShopSave(fn func(ctx context.Context) error) {
	h.core.SetAfterShopSave(fn)
}

// NewSettingsHandler creates a new SettingsHandler with its own service core;
// main.go replaces it with the shared one through SetCore.
func NewSettingsHandler(repo *models.Repository, emailProvider string, emailConfigured bool, emailSvc services.EmailSender) *SettingsHandler {
	return &SettingsHandler{
		repo: repo, core: newDefaultCore(repo, ""),
		emailProvider: emailProvider, emailConfigured: emailConfigured, emailSvc: emailSvc,
	}
}

// SetCore makes the handler use the shared service core.
func (h *SettingsHandler) SetCore(core *services.Core) { h.core = core }

// settingsKeys is the canonical set of top-level settings keys.
var settingsKeys = services.SettingsKeys

// GetSettings — GET /api/v1/admin/settings
// Returns a JSON object whose keys are settings keys and values are already-parsed JSON.
func (h *SettingsHandler) GetSettings(c echo.Context) error {
	result, stamp, err := h.core.GetSettings(c.Request().Context())
	if err != nil {
		return respondServiceError(c, err, "failed to load settings")
	}

	// Computed read-only field — not stored in DB.
	type emailStatus struct {
		Provider   string `json:"provider"`
		Configured bool   `json:"configured"`
	}
	esRaw, _ := json.Marshal(emailStatus{Provider: h.emailProvider, Configured: h.emailConfigured})
	result["email_status"] = json.RawMessage(esRaw)

	// Global version stamp for optimistic concurrency.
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

	warning, err := h.core.PutSettings(adminContext(c), raw, knownUpdatedAt)
	if err != nil {
		return respondServiceError(c, err, "failed to save settings")
	}
	if warning != "" {
		return c.JSON(http.StatusOK, map[string]string{
			"message":          "settings saved",
			"commerce_warning": warning,
		})
	}
	return msgResponse(c, http.StatusOK, "settings saved")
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
