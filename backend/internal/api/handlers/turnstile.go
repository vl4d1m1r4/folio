package handlers

import (
	"net/http"

	"github.com/labstack/echo/v4"
)

// TurnstileConfig — GET /api/v1/config/turnstile
// Returns the public Turnstile site key for the site build, or "" when
// Turnstile is off. Both keys must be set: without the secret the backend
// can't verify tokens, so the widget would only get in visitors' way.
func TurnstileConfig(siteKey, secret string) echo.HandlerFunc {
	if secret == "" {
		siteKey = ""
	}
	return func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"site_key": siteKey})
	}
}
