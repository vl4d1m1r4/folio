package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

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
	// syncer pushes catalog changes to commerce; nil when commerce is off.
	syncer catalogSyncer
	// syncMu serializes pushes so an older product state is never pushed last.
	syncMu sync.Mutex
	core   *services.Core
}

// SetCore makes the handler use the shared service core.
func (h *ProductsHandler) SetCore(core *services.Core) { h.core = core }

// SetCommerceEnabled records whether the commerce service runs behind Folio.
func (h *ProductsHandler) SetCommerceEnabled(enabled bool) { h.commerceEnabled = enabled }

// NewProductsHandler creates a ProductsHandler that rebuilds via site/build.sh.
func NewProductsHandler(repo *models.Repository, cfg *config.Config) *ProductsHandler {
	return &ProductsHandler{repo: repo, cfg: cfg, rebuild: triggerSiteRebuild, core: newDefaultCore(repo, "")}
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

// currencyRe matches an ISO 4217 code as stored (uppercase).
var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

func validCurrency(code string) bool { return currencyRe.MatchString(code) }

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

type validationError string

func (e validationError) Error() string { return string(e) }

// validateProduct checks a product payload; the error text is user-facing.
func validateProduct(p models.Product) error {
	if len(p.Translations) == 0 {
		return validationError("at least one translation is required")
	}
	for _, t := range p.Translations {
		if t.Slug == "" || t.Title == "" {
			return validationError(fmt.Sprintf("translation %q requires slug and title", t.LangCode))
		}
		if msg := services.ReservedItemSlugError(t.Slug); msg != "" {
			return validationError(msg)
		}
	}
	if len(p.Variants) == 0 {
		return validationError("at least one variant is required")
	}
	if p.Booking != nil {
		if err := validateBooking(p); err != nil {
			return err
		}
	}

	// Value keys are unique across the whole product (variants reference
	// them without the option), and an option without values can't be picked.
	valueKeys := map[string]bool{}
	for _, o := range p.Options {
		if len(o.Values) == 0 {
			return validationError("every option needs at least one value")
		}
		for _, val := range o.Values {
			if valueKeys[val.Key] {
				return validationError("option values must be unique")
			}
			valueKeys[val.Key] = true
		}
	}

	skus := map[string]bool{}
	for _, v := range p.Variants {
		sku := strings.TrimSpace(v.SKU)
		if sku == "" || skus[sku] {
			return validationError("every variant needs a unique SKU")
		}
		skus[sku] = true
	}
	for _, v := range p.Variants {
		if v.PriceMinor < 0 || (v.SalePriceMinor != nil && *v.SalePriceMinor < 0) {
			return validationError("prices cannot be negative")
		}
		if v.SalePriceMinor != nil && *v.SalePriceMinor >= v.PriceMinor {
			return validationError("sale price must be lower than the regular price")
		}
		if v.VATRateBP < 0 || v.VATRateBP > 10000 {
			return validationError("invalid VAT rate")
		}
	}

	optionValues := make([]map[string]bool, len(p.Options))
	for i, o := range p.Options {
		optionValues[i] = map[string]bool{}
		for _, val := range o.Values {
			optionValues[i][val.Key] = true
		}
	}
	combos := map[string]bool{}
	for _, v := range p.Variants {
		if len(v.ValueKeys) != len(p.Options) {
			return validationError("each variant must pick one value of every option")
		}
		// Exactly one of the variant's keys must belong to each option, and
		// every key must belong to some option.
		for _, vals := range optionValues {
			n := 0
			for _, k := range v.ValueKeys {
				if vals[k] {
					n++
				}
			}
			if n != 1 {
				return validationError("each variant must pick one value of every option")
			}
		}
		sorted := slices.Clone(v.ValueKeys)
		slices.Sort(sorted)
		key := strings.Join(sorted, "\x00")
		if combos[key] {
			return validationError("two variants have the same options")
		}
		combos[key] = true
	}

	if p.PublishedAt != nil {
		enabled := false
		for _, v := range p.Variants {
			if v.Enabled {
				enabled = true
				break
			}
		}
		if !enabled {
			return validationError("a published product needs at least one enabled variant")
		}
	}
	return nil
}

// validateBooking checks a bookable product's settings. Each message starts
// with the field it is about.
func validateBooking(p models.Product) error {
	b := p.Booking
	if len(p.Options) > 0 || len(p.Variants) != 1 {
		return validationError("booking.variants: a bookable product has exactly one variant and no options")
	}
	if b.DurationMin < 1 || b.DurationMin > 1440 {
		return validationError("booking.duration_min: the duration must be 1 to 1440 minutes")
	}
	if b.IntervalMin < 5 || b.IntervalMin > 1440 {
		return validationError("booking.interval_min: the start interval must be 5 to 1440 minutes")
	}
	if b.BufferAfterMin < 0 || b.BufferAfterMin > 240 {
		return validationError("booking.buffer_after_min: the buffer must be 0 to 240 minutes")
	}
	if len(b.Calendars) == 0 {
		return validationError("booking.calendars: link at least one calendar")
	}
	seen := map[int64]bool{}
	for _, c := range b.Calendars {
		if c.CalendarID <= 0 {
			return validationError("booking.calendars: invalid calendar id")
		}
		if seen[c.CalendarID] {
			return validationError(fmt.Sprintf("booking.calendars: calendar %d is linked twice", c.CalendarID))
		}
		seen[c.CalendarID] = true
		if c.FeeMinor < 0 {
			return validationError("booking.fee_minor: fees cannot be negative")
		}
	}
	return nil
}

// checkBookingStaff returns a 422 message when the product's person step
// shows a calendar that has no staff profile to show for it.
func (h *ProductsHandler) checkBookingStaff(ctx context.Context, p models.Product) (string, error) {
	if p.Booking == nil || !p.Booking.PersonStep() {
		return "", nil
	}
	staff, err := h.repo.StaffByCalendar(ctx)
	if err != nil {
		return "", err
	}
	for _, c := range p.Booking.Calendars {
		if _, ok := staff[c.CalendarID]; !ok {
			return fmt.Sprintf("booking.calendars: calendar %d has no staff profile; the person step needs one for every calendar", c.CalendarID), nil
		}
	}
	return "", nil
}

// checkProductSlugs returns a 409 message if any slug is taken by another product.
func (h *ProductsHandler) checkProductSlugs(ctx context.Context, p models.Product, excludeID int64) (string, error) {
	for _, t := range p.Translations {
		conflict, err := h.repo.ProductSlugConflictExists(ctx, t.Slug, t.LangCode, excludeID)
		if err != nil {
			return "", err
		}
		if conflict {
			return fmt.Sprintf("slug %q already used in language %q", t.Slug, t.LangCode), nil
		}
	}
	return "", nil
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
	items, total, err := h.repo.ListAllProducts(c.Request().Context(), limit, offset, categoryID)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load products")
	}
	if items == nil {
		items = []models.Product{}
	}
	return c.JSON(http.StatusOK, models.PaginatedProducts{Items: items, Total: total, Page: page, Limit: limit})
}

// GetProductByID — GET /admin/products/:id
func (h *ProductsHandler) GetProductByID(c echo.Context) error {
	id, ok := parseID(c, "product")
	if !ok {
		return nil
	}
	p, err := h.repo.GetProductByID(c.Request().Context(), id)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load product")
	}
	if p == nil {
		return respondError(c, http.StatusNotFound, "product not found")
	}
	return c.JSON(http.StatusOK, p)
}

// CreateProduct — POST /admin/products
func (h *ProductsHandler) CreateProduct(c echo.Context) error {
	var p models.Product
	if err := c.Bind(&p); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}
	if err := validateProduct(p); err != nil {
		return respondError(c, http.StatusUnprocessableEntity, err.Error())
	}
	ctx := c.Request().Context()
	if msg, err := h.checkBookingStaff(ctx, p); err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load staff")
	} else if msg != "" {
		return respondError(c, http.StatusUnprocessableEntity, msg)
	}
	msg, err := h.checkProductSlugs(ctx, p, 0)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to check slug uniqueness")
	}
	if msg != "" {
		return respondError(c, http.StatusConflict, msg)
	}

	id, err := h.repo.CreateProduct(ctx, p)
	if err != nil {
		if errors.Is(err, models.ErrDuplicateSKU) {
			return respondError(c, http.StatusConflict, "SKU already used by another product")
		}
		return respondError(c, http.StatusInternalServerError, "failed to create product")
	}
	created, err := h.repo.GetProductByID(ctx, id)
	if err != nil || created == nil {
		return respondError(c, http.StatusInternalServerError, "failed to load product")
	}

	syncErr := h.syncProduct(ctx, id)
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
	ctx := c.Request().Context()
	existing, err := h.repo.GetProductByID(ctx, id)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load product")
	}
	if existing == nil {
		return respondError(c, http.StatusNotFound, "product not found")
	}

	var p models.Product
	if err := c.Bind(&p); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}
	p.ID = id
	if err := validateProduct(p); err != nil {
		return respondError(c, http.StatusUnprocessableEntity, err.Error())
	}
	if msg, err := h.checkBookingStaff(ctx, p); err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load staff")
	} else if msg != "" {
		return respondError(c, http.StatusUnprocessableEntity, msg)
	}
	msg, err := h.checkProductSlugs(ctx, p, id)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to check slug uniqueness")
	}
	if msg != "" {
		return respondError(c, http.StatusConflict, msg)
	}

	if err := h.repo.UpdateProduct(ctx, p, p.UpdatedAt.UTC().Format("2006-01-02 15:04:05")); err != nil {
		switch {
		case errors.Is(err, models.ErrStaleWrite):
			return respondError(c, http.StatusConflict, staleWriteMessage)
		case errors.Is(err, models.ErrDuplicateSKU):
			return respondError(c, http.StatusConflict, "SKU already used by another product")
		}
		return respondError(c, http.StatusInternalServerError, "failed to update product")
	}
	updated, err := h.repo.GetProductByID(ctx, id)
	if err != nil || updated == nil {
		return respondError(c, http.StatusInternalServerError, "failed to load product")
	}

	syncErr := h.syncProduct(ctx, id)
	var warning string
	if existing.PublishedAt != nil || updated.PublishedAt != nil {
		warning = h.rebuildAndWait()
	}
	return productSaved(c, http.StatusOK, updated, warning, syncErr)
}

// productSaved writes the response for a stored product. When the commerce
// push failed it is a 502 that still carries the saved product, so the editor
// can pick up its id and updated_at.
func productSaved(c echo.Context, status int, p *models.Product, warning string, syncErr error) error {
	type resp struct {
		*models.Product
		RebuildWarning string `json:"rebuild_warning,omitempty"`
	}
	body := resp{Product: p, RebuildWarning: warning}
	if syncErr != nil {
		return c.JSON(http.StatusBadGateway, struct {
			Error   string `json:"error"`
			Product resp   `json:"product"`
		}{syncFailedMessage(syncErr), body})
	}
	return c.JSON(status, body)
}

// DeleteProduct — DELETE /admin/products/:id
func (h *ProductsHandler) DeleteProduct(c echo.Context) error {
	id, ok := parseID(c, "product")
	if !ok {
		return nil
	}
	ctx := c.Request().Context()
	existing, err := h.repo.GetProductByID(ctx, id)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load product")
	}
	if existing == nil {
		return respondError(c, http.StatusNotFound, "product not found")
	}
	if err := h.repo.DeleteProduct(ctx, id); err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to delete product")
	}
	syncErr := h.syncProduct(ctx, id)
	var warning string
	if existing.PublishedAt != nil {
		warning = h.rebuildAndWait()
	}
	if syncErr != nil {
		return respondError(c, http.StatusBadGateway, deleteSyncFailedMessage(syncErr))
	}
	if warning != "" {
		return c.JSON(http.StatusOK, map[string]string{"rebuild_warning": warning})
	}
	return c.NoContent(http.StatusNoContent)
}

// ── Admin: categories ─────────────────────────────────────────────────────────

func validateCategory(cat models.ProductCategory) error {
	if len(cat.Translations) == 0 {
		return validationError("at least one translation is required")
	}
	for _, t := range cat.Translations {
		if t.Slug == "" || t.Name == "" {
			return validationError(fmt.Sprintf("translation %q requires slug and name", t.LangCode))
		}
	}
	return nil
}

// ListCategories — GET /admin/product-categories
func (h *ProductsHandler) ListCategories(c echo.Context) error {
	items, err := h.repo.ListProductCategories(c.Request().Context())
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load categories")
	}
	if items == nil {
		items = []models.ProductCategory{}
	}
	return c.JSON(http.StatusOK, items)
}

// CreateCategory — POST /admin/product-categories
func (h *ProductsHandler) CreateCategory(c echo.Context) error {
	var cat models.ProductCategory
	if err := c.Bind(&cat); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}
	return h.saveCategory(c, cat, 0)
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
	return h.saveCategory(c, cat, id)
}

func (h *ProductsHandler) saveCategory(c echo.Context, cat models.ProductCategory, id int64) error {
	if err := validateCategory(cat); err != nil {
		return respondError(c, http.StatusUnprocessableEntity, err.Error())
	}
	ctx := c.Request().Context()
	for _, t := range cat.Translations {
		conflict, err := h.repo.ProductCategorySlugConflictExists(ctx, t.Slug, t.LangCode, id)
		if err != nil {
			return respondError(c, http.StatusInternalServerError, "failed to check slug uniqueness")
		}
		if conflict {
			return respondError(c, http.StatusConflict,
				fmt.Sprintf("slug %q already used in language %q", t.Slug, t.LangCode))
		}
	}
	status := http.StatusOK
	if id == 0 {
		newID, err := h.repo.CreateProductCategory(ctx, cat)
		if err != nil {
			return respondError(c, http.StatusInternalServerError, "failed to create category")
		}
		cat.ID = newID
		status = http.StatusCreated
	} else if err := h.repo.UpdateProductCategory(ctx, cat); err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to update category")
	}
	warning := h.rebuildAndWait()
	type resp struct {
		models.ProductCategory
		RebuildWarning string `json:"rebuild_warning,omitempty"`
	}
	return c.JSON(status, resp{ProductCategory: cat, RebuildWarning: warning})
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
	if err := h.repo.ReorderProductCategories(c.Request().Context(), body.IDs); err != nil {
		if errors.Is(err, models.ErrCategoryOrderStale) {
			return respondError(c, http.StatusConflict, "the categories changed meanwhile; reload and try again")
		}
		return respondError(c, http.StatusInternalServerError, "failed to reorder categories")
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
	if err := h.repo.DeleteProductCategory(c.Request().Context(), id); err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to delete category")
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
