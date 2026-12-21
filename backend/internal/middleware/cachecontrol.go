package middleware

import (
	"strings"

	"github.com/labstack/echo/v4"
)

const immutableCache = "public, max-age=31536000, immutable"

// StaticCacheControl sets Cache-Control on the site and admin files.
//
// Without it browsers cache by heuristic (about 10% of the time since
// Last-Modified) and reuse a page for hours after a rebuild. The stale page
// then asks for its old /site-assets/x.css?v=<old hash>, the server ignores
// the query and returns the new file, and the page renders with CSS that no
// longer has its classes. So pages and unversioned files are revalidated on
// every load (a cheap 304 when nothing changed), and only content-hashed URLs
// are cached for good. /api sets its own headers; uploads are UUID-named.
func StaticCacheControl() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			req := c.Request()
			p := req.URL.Path
			switch {
			case strings.HasPrefix(p, "/api/"), strings.HasPrefix(p, "/uploads/"):
			case strings.HasPrefix(p, "/site-assets/") && req.URL.Query().Get("v") != "",
				strings.HasPrefix(p, "/admin/assets/"):
				c.Response().Header().Set(echo.HeaderCacheControl, immutableCache)
			default:
				c.Response().Header().Set(echo.HeaderCacheControl, "no-cache")
			}
			return next(c)
		}
	}
}
