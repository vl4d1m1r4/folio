package api

import (
	"net/http"

	"folio-commerce/internal/payments"
	"folio-commerce/internal/store"

	"github.com/labstack/echo/v4"
)

type paymentProviderInfo struct {
	ID           string   `json:"id"`
	SecretFields []string `json:"secret_fields"`
	Currencies   []string `json:"currencies"`
}

type adminPayments struct {
	Enabled          bool              `json:"enabled"`
	Settings         payments.Settings `json:"settings"`
	WindowMinutes    int               `json:"window_minutes"`
	SecretSet        bool              `json:"secret_set"`
	SecretUnreadable bool              `json:"secret_unreadable"`
	Ready            bool              `json:"ready"`
	NotReadyReason   string            `json:"not_ready_reason"`
	MockAvailable    bool              `json:"mock_available"`
	// StatusQuery: the provider can ask the bank for a payment's status
	// with the stored credentials.
	StatusQuery bool                  `json:"status_query"`
	Providers   []paymentProviderInfo `json:"providers"`
}

func (h adminHandler) paymentsView(c echo.Context) (adminPayments, error) {
	ctx := c.Request().Context()
	cfg, err := h.st.CardConfig(ctx)
	if err != nil {
		return adminPayments{}, err
	}
	set, err := h.st.Settings(ctx)
	if err != nil {
		return adminPayments{}, err
	}
	out := adminPayments{
		Enabled: set.CardEnabled, Settings: cfg.Settings, WindowMinutes: cfg.WindowMinutes,
		SecretSet: cfg.SecretSet, SecretUnreadable: cfg.SecretUnreadable,
		Ready: cfg.Ready, NotReadyReason: cfg.NotReadyReason, MockAvailable: h.st.MockAllowed,
		Providers: []paymentProviderInfo{},
	}
	out.StatusQuery = h.st.StatusQueryReady(ctx, cfg.Settings)
	for _, id := range payments.IDs() {
		p, _ := payments.Get(id)
		out.Providers = append(out.Providers, paymentProviderInfo{id, p.SecretFields(), p.Currencies()})
	}
	return out, nil
}

// getPayments — GET /internal/admin/payments. Secrets are never returned,
// only whether one is stored.
func (h adminHandler) getPayments(c echo.Context) error {
	v, err := h.paymentsView(c)
	if err != nil {
		return internalError(c, "failed to load payment settings", err)
	}
	return c.JSON(http.StatusOK, v)
}

// putPayments — PUT /internal/admin/payments {"enabled","settings",
// "window_minutes","secret"}. A missing or blank secret keeps the stored one.
func (h adminHandler) putPayments(c echo.Context) error {
	var body struct {
		Enabled       bool              `json:"enabled"`
		Settings      payments.Settings `json:"settings"`
		WindowMinutes int               `json:"window_minutes"`
		Secret        payments.Secret   `json:"secret"`
	}
	if err := c.Bind(&body); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON", "invalid_json")
	}
	set := body.Settings
	if set.Provider != "" {
		if _, ok := payments.Get(set.Provider); !ok {
			return invalidField(c, "settings.provider", "unknown provider")
		}
	}
	if set.Mode != "" && !set.Mode.Valid() {
		return invalidField(c, "settings.mode", "unknown mode")
	}
	if set.Mode == payments.ModeMock && !h.st.MockAllowed {
		return invalidField(c, "settings.mode", "mock mode is not available")
	}
	if body.WindowMinutes == 0 {
		body.WindowMinutes = store.DefaultCardWindowMinutes
	}
	if body.WindowMinutes < 5 || body.WindowMinutes > 1440 {
		return invalidField(c, "window_minutes", "must be between 5 and 1440")
	}
	if body.Secret != nil {
		p, _ := payments.Get(set.Provider)
		for k := range body.Secret {
			ok := false
			if p != nil {
				for _, f := range p.SecretFields() {
					ok = ok || f == k
				}
			}
			if !ok {
				return invalidField(c, "secret."+k, "unknown secret field")
			}
		}
	}
	if err := h.st.SaveCardConfig(c.Request().Context(), body.Enabled, set, body.WindowMinutes, body.Secret); err != nil {
		return internalError(c, "failed to save payment settings", err)
	}
	return h.getPayments(c)
}
