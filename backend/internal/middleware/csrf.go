package middleware

import (
	"net/http"
	"net/url"

	"github.com/labstack/echo/v4"
)

// SameOrigin rejects state-changing requests that a browser marks as coming
// from another site. It backs up the SameSite=Strict session cookie.
//
//   - Sec-Fetch-Site present: only "same-origin" and "none" pass. It takes
//     precedence, so the Vite dev proxy (which rewrites Host) still works.
//   - Otherwise an Origin header must name the request's own host.
//   - No Origin either: a non-browser client, which can't carry a victim's
//     cookie, so it passes.
func SameOrigin() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			req := c.Request()
			switch req.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				return next(c)
			}
			if site := req.Header.Get("Sec-Fetch-Site"); site != "" {
				if site == "same-origin" || site == "none" {
					return next(c)
				}
				return blocked(c)
			}
			if origin := req.Header.Get("Origin"); origin != "" {
				u, err := url.Parse(origin)
				if err != nil || u.Host == "" || u.Host != req.Host {
					return blocked(c)
				}
			}
			return next(c)
		}
	}
}

func blocked(c echo.Context) error {
	return c.JSON(http.StatusForbidden, map[string]string{"error": "cross-site request blocked"})
}
