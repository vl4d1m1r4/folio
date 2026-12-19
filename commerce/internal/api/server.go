// Package api registers every commerce route.
package api

import (
	"bytes"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"folio-commerce/internal/store"

	"github.com/labstack/echo/v4"
)

type Config struct {
	Secret        string
	SecureCookies bool
	// CPayPushCIDRs are the networks cPay's server-to-server callback may
	// come from (COMMERCE_CPAY_PUSH_CIDRS); empty means no push is accepted.
	CPayPushCIDRs []netip.Prefix
	// PublicURL is the shop's public base URL (COMMERCE_PUBLIC_URL, else
	// FOLIO_URL); the card gateways return the buyer to it.
	PublicURL string
	// Now is the clock; nil means time.Now. Tests inject one to control
	// scheduled publishing.
	Now func() time.Time
}

func clock(cfg Config) time.Time {
	if cfg.Now != nil {
		return cfg.Now()
	}
	return time.Now()
}

// PublicBodyLimit caps the request body of the public routes (/shop/api/*,
// /shop/pay/*). See limitPublicBodies.
const PublicBodyLimit = 64 << 10

// New builds the Echo app. All routes are registered here.
func New(st *store.Store, cfg Config) *echo.Echo {
	e := echo.New()
	e.HideBanner = true
	e.HidePort = true
	e.Use(limitPublicBodies(PublicBodyLimit))

	shop := e.Group("/shop/api")
	shop.GET("/health", func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]bool{"ok": true})
	})

	registerCart(shop, st, cfg)
	registerCheckout(shop, st, cfg)
	registerBooking(shop, st, cfg)
	registerPay(e, st, cfg)

	internal := e.Group("/internal", RequireInternal(cfg.Secret))
	registerCatalog(internal, st)
	registerAdmin(internal, st, cfg)
	return e
}

// limitPublicBodies reads the body of every public request (any path under
// /shop/) up to limit bytes before the handler runs, and answers 413 if it
// is longer, whether the length was declared or streamed. Folio's proxy
// already enforces the same limit; this protects commerce when it is reached
// directly. The secret-protected /internal/* routes carry catalog syncs and
// admin settings and are not limited here.
func limitPublicBodies(limit int64) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			req := c.Request()
			if !strings.HasPrefix(req.URL.Path, "/shop/") || req.Body == nil || req.Body == http.NoBody {
				return next(c)
			}
			if req.ContentLength > limit {
				return respondError(c, http.StatusRequestEntityTooLarge, "request body too large", "body_too_large")
			}
			body, err := io.ReadAll(io.LimitReader(req.Body, limit+1))
			if err != nil {
				return respondError(c, http.StatusBadRequest, "could not read the request body", "invalid_body")
			}
			if int64(len(body)) > limit {
				return respondError(c, http.StatusRequestEntityTooLarge, "request body too large", "body_too_large")
			}
			req.Body = io.NopCloser(bytes.NewReader(body))
			req.ContentLength = int64(len(body))
			return next(c)
		}
	}
}
