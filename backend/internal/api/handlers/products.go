package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"folio/internal/blocks"
	"folio/internal/builds"
	"folio/internal/config"
	"folio/internal/models"
	"folio/internal/services"

	"github.com/labstack/echo/v4"
)

const staleWriteMessage = services.StaleWriteMessage

// ProductsHandler serves the product catalog: public reads and admin CRUD.
type ProductsHandler struct {
	repo *models.Repository
	cfg  *config.Config
	// rebuild starts a site rebuild; tests replace it so no script runs.
	rebuild func() <-chan error
	// commerceEnabled is reported by GET /config/shop; set by main.go.
	commerceEnabled bool
	// syncer is the catalog syncer handed to the core; nil when commerce is off.
	syncer catalogSyncer
	core   *services.Core
}

// SetCore makes the handler use the shared service core, keeping the
// catalog syncer set on the handler.
func (h *ProductsHandler) SetCore(core *services.Core) {
	h.core = core
	if h.syncer != nil {
		core.SetCatalogSyncer(h.syncer)
	}
}

// SetCommerceEnabled records whether the commerce service runs behind Folio.
func (h *ProductsHandler) SetCommerceEnabled(enabled bool) { h.commerceEnabled = enabled }

// NewProductsHandler creates a ProductsHandler that rebuilds via site/build.sh.
func NewProductsHandler(repo *models.Repository, cfg *config.Config) *ProductsHandler {
	core := services.NewCore(services.CoreConfig{
		Repo:       repo,
		Blocks:     blocks.Default(),
		Builds:     builds.Default(),
		SiteConfig: cfg,
	})
	return &ProductsHandler{repo: repo, cfg: cfg, rebuild: triggerSiteRebuild, core: core}
}

// shopSettings is the parsed "shop" setting.
type shopSettings struct {
	CatalogEnabled bool `json:"catalog_enabled"`
	// SellingEnabled turns on cart, checkout and orders on the site; it
	// needs the catalog and the commerce service as well.
	SellingEnabled   bool   `json:"selling_enabled"`
	Currency         string `json:"currency"`
	DefaultVATRateBP int    `json:"default_vat_rate_bp"`
	// OwnerEmail receives new-order emails; empty falls back to the site's
	// contact email. Never exposed by /config/shop.
	OwnerEmail string `json:"owner_email,omitempty"`
}

// loadShop returns the shop setting, with defaults when absent or invalid.
func (h *ProductsHandler) loadShop(ctx context.Context) shopSettings {
	return loadShopSettings(ctx, h.repo)
}

// loadShopSettings returns the shop setting, with defaults when absent or
// invalid.
func loadShopSettings(ctx context.Context, repo *models.Repository) shopSettings {
	s := shopSettings{Currency: "MKD", DefaultVATRateBP: 1800}
	raw, err := repo.GetSetting(ctx, "shop")
	if err != nil || raw == "" {
		return s
	}
	parsed := s
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return s
	}
	// An invalid code would make every Intl price format throw on the site.
	if !validCurrency(parsed.Currency) {
		parsed.Currency = s.Currency
	}
	return parsed
}

// Selling reports whether buyers can use the shop: the catalog and the
// "Sell online" switch are both on. Commerce itself is checked by the caller.
func (s shopSettings) Selling() bool { return s.CatalogEnabled && s.SellingEnabled }

// ShopOpen answers the public shop API with 404 shop_closed while selling is
// off, so a page built before the switch can't still place an order.
func ShopOpen(repo *models.Repository) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if !loadShopSettings(c.Request().Context(), repo).Selling() {
				return c.JSON(http.StatusNotFound, map[string]string{
					"error": "the shop is not taking orders", "code": "shop_closed",
				})
			}
			return next(c)
		}
	}
}

func validCurrency(code string) bool { return services.ValidCurrency(code) }

// rebuildAndWait runs a rebuild and returns a warning message if it failed.
func (h *ProductsHandler) rebuildAndWait() string {
	select {
	case err := <-h.rebuild():
		if err != nil {
			return "Site regeneration failed — check server logs."
		}
	case <-time.After(30 * time.Second):
		// Still running; don't block the response.
	}
	return ""
}

// parseID reads the :id param; ok is false once a 400 has been written.
func parseID(c echo.Context, what string) (id int64, ok bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		_ = respondError(c, http.StatusBadRequest, "invalid "+what+" id")
		return 0, false
	}
	return id, true
}

// ── Admin: products ───────────────────────────────────────────────────────────

// ListProducts — GET /admin/products
func (h *ProductsHandler) ListProducts(c echo.Context) error {
	limit, offset, page := paginationParams(c)
	categoryID, _ := strconv.ParseInt(c.QueryParam("category"), 10, 64)
	items, total, err := h.core.ListProducts(c.Request().Context(), limit, offset, categoryID)
	if err != nil {
		return respondServiceError(c, err, "failed to load products")
	}
	return c.JSON(http.StatusOK, models.PaginatedProducts{Items: items, Total: total, Page: page, Limit: limit})
}

// GetProductByID — GET /admin/products/:id
func (h *ProductsHandler) GetProductByID(c echo.Context) error {
	id, ok := parseID(c, "product")
	if !ok {
		return nil
	}
	p, err := h.core.GetProduct(c.Request().Context(), id)
	if err != nil {
		return respondServiceError(c, err, "failed to load product")
	}
	return c.JSON(http.StatusOK, p)
}

// catalogSyncError splits a catalog write's error: the commerce push failure
// of a stored write (answered with a 502 after the rebuild), or any other
// error.
func catalogSyncError(err error) (syncErr *services.SyncError, other error) {
	if errors.As(err, &syncErr) {
		return syncErr, nil
	}
	return nil, err
}

// CreateProduct — POST /admin/products
func (h *ProductsHandler) CreateProduct(c echo.Context) error {
	var p models.Product
	if err := c.Bind(&p); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}
	created, _, err := h.core.CreateProduct(adminContext(c), p)
	syncErr, err := catalogSyncError(err)
	if err != nil {
		return respondServiceError(c, err, "failed to create product")
	}
	var warning string
	if created.PublishedAt != nil {
		warning = h.rebuildAndWait()
	}
	return productSaved(c, http.StatusCreated, created, warning, syncErr)
}

// UpdateProduct — PUT /admin/products/:id
func (h *ProductsHandler) UpdateProduct(c echo.Context) error {
	id, ok := parseID(c, "product")
	if !ok {
		return nil
	}
	ctx := adminContext(c)
	existing, err := h.core.GetProduct(ctx, id)
	if err != nil {
		return respondServiceError(c, err, "failed to load product")
	}

	var p models.Product
	if err := c.Bind(&p); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}
	p.ID = id
	updated, _, err := h.core.UpdateProduct(ctx, p, p.UpdatedAt.UTC().Format("2006-01-02 15:04:05"))
	syncErr, err := catalogSyncError(err)
	if err != nil {
		return respondServiceError(c, err, "failed to update product")
	}
	var warning string
	if existing.PublishedAt != nil || updated.PublishedAt != nil {
		warning = h.rebuildAndWait()
	}
	return productSaved(c, http.StatusOK, updated, warning, syncErr)
}

// productSaved writes the response for a stored product. When the commerce
// push failed it is a 502 that still carries the saved product, so the editor
// can pick up its id and updated_at.
func productSaved(c echo.Context, status int, p *models.Product, warning string, syncErr *services.SyncError) error {
	type resp struct {
		*models.Product
		RebuildWarning string `json:"rebuild_warning,omitempty"`
	}
	body := resp{Product: p, RebuildWarning: warning}
	if syncErr != nil {
		return c.JSON(http.StatusBadGateway, struct {
			Error   string `json:"error"`
			Product resp   `json:"product"`
		}{syncFailedMessage(syncErr.Err), body})
	}
	return c.JSON(status, body)
}

// DeleteProduct — DELETE /admin/products/:id
func (h *ProductsHandler) DeleteProduct(c echo.Context) error {
	id, ok := parseID(c, "product")
	if !ok {
		return nil
	}
	ctx := adminContext(c)
	existing, err := h.core.GetProduct(ctx, id)
	if err != nil {
		return respondServiceError(c, err, "failed to load product")
	}
	_, err = h.core.DeleteProduct(ctx, id)
	syncErr, err := catalogSyncError(err)
	if err != nil {
		return respondServiceError(c, err, "failed to delete product")
	}
	var warning string
	if existing.PublishedAt != nil {
		warning = h.rebuildAndWait()
	}
	if syncErr != nil {
		return respondError(c, http.StatusBadGateway, deleteSyncFailedMessage(syncErr.Err))
	}
	if warning != "" {
		return c.JSON(http.StatusOK, map[string]string{"rebuild_warning": warning})
	}
	return c.NoContent(http.StatusNoContent)
}

// ── Admin: categories ─────────────────────────────────────────────────────────

// ListCategories — GET /admin/product-categories
func (h *ProductsHandler) ListCategories(c echo.Context) error {
	items, err := h.core.ListCategories(c.Request().Context())
	if err != nil {
		return respondServiceError(c, err, "failed to load categories")
	}
	return c.JSON(http.StatusOK, items)
}

// CreateCategory — POST /admin/product-categories
func (h *ProductsHandler) CreateCategory(c echo.Context) error {
	var cat models.ProductCategory
	if err := c.Bind(&cat); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}
	saved, _, err := h.core.CreateCategory(adminContext(c), cat)
	if err != nil {
		return respondServiceError(c, err, "failed to create category")
	}
	return h.categorySaved(c, http.StatusCreated, saved)
}

// UpdateCategory — PUT /admin/product-categories/:id
func (h *ProductsHandler) UpdateCategory(c echo.Context) error {
	id, ok := parseID(c, "category")
	if !ok {
		return nil
	}
	var cat models.ProductCategory
	if err := c.Bind(&cat); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}
	cat.ID = id
	saved, _, err := h.core.UpdateCategory(adminContext(c), cat)
	if err != nil {
		return respondServiceError(c, err, "failed to update category")
	}
	return h.categorySaved(c, http.StatusOK, saved)
}

func (h *ProductsHandler) categorySaved(c echo.Context, status int, cat *models.ProductCategory) error {
	warning := h.rebuildAndWait()
	type resp struct {
		models.ProductCategory
		RebuildWarning string `json:"rebuild_warning,omitempty"`
	}
	return c.JSON(status, resp{ProductCategory: *cat, RebuildWarning: warning})
}

// ReorderCategories — PUT /admin/product-categories/order {"ids": [...]}:
// the categories in their new order, every one of them; one rebuild.
func (h *ProductsHandler) ReorderCategories(c echo.Context) error {
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if err := c.Bind(&body); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}
	if _, err := h.core.ReorderCategories(adminContext(c), body.IDs); err != nil {
		return respondServiceError(c, err, "failed to reorder categories")
	}
	if warning := h.rebuildAndWait(); warning != "" {
		return c.JSON(http.StatusOK, map[string]string{"rebuild_warning": warning})
	}
	return c.NoContent(http.StatusNoContent)
}

// DeleteCategory — DELETE /admin/product-categories/:id
func (h *ProductsHandler) DeleteCategory(c echo.Context) error {
	id, ok := parseID(c, "category")
	if !ok {
		return nil
	}
	if _, err := h.core.DeleteCategory(adminContext(c), id); err != nil {
		return respondServiceError(c, err, "failed to delete category")
	}
	if warning := h.rebuildAndWait(); warning != "" {
		return c.JSON(http.StatusOK, map[string]string{"rebuild_warning": warning})
	}
	return c.NoContent(http.StatusNoContent)
}

// ── Public ────────────────────────────────────────────────────────────────────

func (h *ProductsHandler) langParam(c echo.Context) string {
	if lang := c.QueryParam("lang"); lang != "" {
		return lang
	}
	return h.cfg.DefaultLanguage().Code
}

// GetShopConfig — GET /config/shop
func (h *ProductsHandler) GetShopConfig(c echo.Context) error {
	s := h.loadShop(c.Request().Context())
	return c.JSON(http.StatusOK, map[string]any{
		"catalog":             s.CatalogEnabled,
		"commerce":            h.commerceEnabled,
		"selling":             h.commerceEnabled && s.CatalogEnabled && s.SellingEnabled,
		"currency":            s.Currency,
		"default_vat_rate_bp": s.DefaultVATRateBP,
	})
}

// GetProductLayoutConfig — GET /config/product-layout?lang=en
func (h *ProductsHandler) GetProductLayoutConfig(c echo.Context) error {
	return h.blockSetting(c, "product_sections")
}

// GetProductCardConfig — GET /config/product-card?lang=en: the card the
// product list, the category pages and the search results show for each
// product ([] = the site's built-in card).
func (h *ProductsHandler) GetProductCardConfig(c echo.Context) error {
	return h.blockSetting(c, "product_card")
}

// blockSetting serves a block-tree setting with its translations resolved
// for ?lang ([] when unset).
func (h *ProductsHandler) blockSetting(c echo.Context, key string) error {
	lang := h.langParam(c)
	raw, err := h.repo.GetSetting(c.Request().Context(), key)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load "+key)
	}
	if raw == "" {
		return c.JSONBlob(http.StatusOK, []byte("[]"))
	}
	var blocks []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &blocks); err != nil {
		return c.JSONBlob(http.StatusOK, []byte(raw))
	}
	resolveBlockTranslations(blocks, lang)
	out, _ := json.Marshal(blocks)
	return c.JSONBlob(http.StatusOK, out)
}

// PublicListProducts — GET /products?lang=&category=&page=&limit=
func (h *ProductsHandler) PublicListProducts(c echo.Context) error {
	page := 1
	if v, err := strconv.Atoi(c.QueryParam("page")); err == nil && v > 0 {
		page = v
	}
	limit := 12
	if v, err := strconv.Atoi(c.QueryParam("limit")); err == nil && v > 0 {
		limit = min(v, 200)
	}
	empty := models.PaginatedPublicProducts{Items: []models.PublicProduct{}, Page: page, Limit: limit}

	ctx := c.Request().Context()
	if !h.loadShop(ctx).CatalogEnabled {
		return c.JSON(http.StatusOK, empty)
	}
	lang := h.langParam(c)
	items, total, err := h.repo.ListPublishedProducts(ctx, lang, h.cfg.DefaultLanguage().Code,
		c.QueryParam("category"), limit, (page-1)*limit)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load products")
	}
	if items == nil {
		items = []models.PublicProduct{}
	}
	empty.Items, empty.Total = items, total
	return c.JSON(http.StatusOK, empty)
}

// PublicGetProduct — GET /products/:slug?lang=
func (h *ProductsHandler) PublicGetProduct(c echo.Context) error {
	ctx := c.Request().Context()
	if !h.loadShop(ctx).CatalogEnabled {
		return respondError(c, http.StatusNotFound, "not found")
	}
	p, err := h.repo.GetPublishedProductBySlug(ctx, c.Param("slug"), h.langParam(c), h.cfg.DefaultLanguage().Code)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load product")
	}
	if p == nil {
		return respondError(c, http.StatusNotFound, "not found")
	}
	return c.JSON(http.StatusOK, p)
}

// PublicListCategories — GET /product-categories?lang=
func (h *ProductsHandler) PublicListCategories(c echo.Context) error {
	ctx := c.Request().Context()
	if !h.loadShop(ctx).CatalogEnabled {
		return c.JSON(http.StatusOK, []models.PublicProductCategory{})
	}
	items, err := h.repo.ListPublicProductCategories(ctx, h.langParam(c))
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load categories")
	}
	if items == nil {
		items = []models.PublicProductCategory{}
	}
	return c.JSON(http.StatusOK, items)
}
