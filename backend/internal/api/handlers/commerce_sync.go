package handlers

import (
	"context"
	"net/http"
	"time"

	"folio/internal/services"

	"github.com/labstack/echo/v4"
)

// catalogSyncer pushes the product catalog to the commerce service.
type catalogSyncer = services.CatalogSyncer

// SetCatalogSyncer enables catalog sync on the handler's core. Pass a non-nil
// syncer only when commerce is enabled (a typed nil pointer would count as
// enabled).
func (h *ProductsHandler) SetCatalogSyncer(s catalogSyncer) {
	h.syncer = s
	h.core.SetCatalogSyncer(s)
}

// syncFailedMessage is the 502 text for a Folio write whose commerce push failed.
func syncFailedMessage(err error) string {
	return services.SyncFailedMessage(err)
}

// deleteSyncFailedMessage is the 502 text for a delete whose commerce push failed.
func deleteSyncFailedMessage(err error) string {
	return services.DeleteSyncFailedMessage(err)
}

// resyncCatalog replaces commerce's whole catalog (see services.ResyncCatalog).
func (h *ProductsHandler) resyncCatalog(ctx context.Context) (int, error) {
	return h.core.ResyncCatalog(ctx)
}

// ResyncCatalog — POST /admin/shop-resync
func (h *ProductsHandler) ResyncCatalog(c echo.Context) error {
	if !h.core.CatalogSyncEnabled() {
		return respondError(c, http.StatusNotFound, "the shop service is not enabled")
	}
	n, err := h.resyncCatalog(context.WithoutCancel(c.Request().Context()))
	if err != nil {
		return respondError(c, http.StatusBadGateway, "The shop could not be updated: "+err.Error())
	}
	return c.JSON(http.StatusOK, map[string]int{"products": n})
}

// ResyncShopSettings is the settings hook for a saved "shop" key: a full
// resync, which also pushes the currency.
func (h *ProductsHandler) ResyncShopSettings(ctx context.Context) error {
	_, err := h.resyncCatalog(ctx)
	return err
}

// StartupCatalogResync runs a full resync in the background, retrying every
// 2 s for up to 60 s while commerce starts, and logs the outcome.
func (h *ProductsHandler) StartupCatalogResync() {
	h.core.StartupCatalogResync()
}

// resyncWithRetry retries a full resync (see services.ResyncWithRetry).
func (h *ProductsHandler) resyncWithRetry(ctx context.Context, every, limit time.Duration) error {
	return h.core.ResyncWithRetry(ctx, every, limit)
}
