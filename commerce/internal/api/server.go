// Package api registers every commerce route.
package api

import (
	"net/http"
	"net/netip"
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

// New builds the Echo app. All routes are registered here.
func New(st *store.Store, cfg Config) *echo.Echo {
	e := echo.New()
	e.HideBanner = true
	e.HidePort = true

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
