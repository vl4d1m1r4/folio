package api

import (
	"crypto/subtle"
	"net"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
)

func respondError(c echo.Context, code int, msg, errCode string) error {
	return c.JSON(code, struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}{msg, errCode})
}

// RequireInternal admits only loopback remote addresses carrying the shared
// bearer secret. It uses the socket address, never forwarded headers.
func RequireInternal(secret string) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			host, _, err := net.SplitHostPort(c.Request().RemoteAddr)
			if err != nil {
				host = c.Request().RemoteAddr
			}
			ip := net.ParseIP(host)
			got := strings.TrimPrefix(c.Request().Header.Get("Authorization"), "Bearer ")
			hasScheme := strings.HasPrefix(c.Request().Header.Get("Authorization"), "Bearer ")
			// Always run the comparison so timing doesn't depend on the earlier checks.
			tokenOK := subtle.ConstantTimeCompare([]byte(got), []byte(secret)) == 1
			if ip == nil || !ip.IsLoopback() || !hasScheme || !tokenOK {
				return respondError(c, http.StatusUnauthorized, "unauthorized", "unauthorized")
			}
			return next(c)
		}
	}
}
