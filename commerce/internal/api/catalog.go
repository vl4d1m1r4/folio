package api

import (
	"net/http"
	"regexp"
	"strconv"

	"folio-commerce/internal/store"

	"github.com/labstack/echo/v4"
)

var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

type catalogHandler struct{ st *store.Store }

func registerCatalog(g *echo.Group, st *store.Store) {
	h := catalogHandler{st}
	g.PUT("/catalog/products/:id", h.putProduct)
	g.DELETE("/catalog/products/:id", h.deleteProduct)
	g.PUT("/catalog", h.putCatalog)
}

func pathID(c echo.Context, name string) (int64, bool) {
	id, err := strconv.ParseInt(c.Param(name), 10, 64)
	return id, err == nil && id > 0
}

// validateProduct returns a user-facing message for an invalid payload.
func validateProduct(p store.CatalogProduct) string {
	if p.ProductID <= 0 {
		return "product_id is required"
	}
	for _, v := range p.Variants {
		if v.VariantID <= 0 {
			return "variant_id is required"
		}
		if v.PriceMinor < 0 || (v.SalePriceMinor != nil && *v.SalePriceMinor < 0) {
			return "prices cannot be negative"
		}
		if v.VATRateBP < 0 || v.VATRateBP > 10000 {
			return "invalid VAT rate"
		}
		if !store.ValidPublishedAt(v.PublishedAt) {
			return "published_at must be an RFC3339 time"
		}
	}
	return ""
}

// putProduct — PUT /internal/catalog/products/:id
func (h catalogHandler) putProduct(c echo.Context) error {
	id, ok := pathID(c, "id")
	if !ok {
		return respondError(c, http.StatusBadRequest, "invalid product id", "invalid_id")
	}
	var p store.CatalogProduct
	if err := c.Bind(&p); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON", "invalid_json")
	}
	if p.ProductID != id {
		return respondError(c, http.StatusUnprocessableEntity, "product_id does not match the path", "invalid_catalog")
	}
	if msg := validateProduct(p); msg != "" {
		return respondError(c, http.StatusUnprocessableEntity, msg, "invalid_catalog")
	}
	if msg := store.ValidBooking(p.Booking); msg != "" {
		return respondError(c, http.StatusUnprocessableEntity, msg, "invalid_booking")
	}
	if err := h.st.PutProduct(c.Request().Context(), p); err != nil {
		c.Logger().Errorf("put product %d: %v", id, err)
		return respondError(c, http.StatusInternalServerError, "failed to store product", "internal")
	}
	return c.NoContent(http.StatusNoContent)
}

// deleteProduct — DELETE /internal/catalog/products/:id
func (h catalogHandler) deleteProduct(c echo.Context) error {
	id, ok := pathID(c, "id")
	if !ok {
		return respondError(c, http.StatusBadRequest, "invalid product id", "invalid_id")
	}
	if err := h.st.DeleteProduct(c.Request().Context(), id); err != nil {
		c.Logger().Errorf("delete product %d: %v", id, err)
		return respondError(c, http.StatusInternalServerError, "failed to delete product", "internal")
	}
	return c.NoContent(http.StatusNoContent)
}

// putCatalog — PUT /internal/catalog (full resync)
func (h catalogHandler) putCatalog(c echo.Context) error {
	var body struct {
		Currency string                 `json:"currency"`
		Products []store.CatalogProduct `json:"products"`
	}
	if err := c.Bind(&body); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON", "invalid_json")
	}
	if !currencyRe.MatchString(body.Currency) {
		return respondError(c, http.StatusUnprocessableEntity, "currency must be a 3-letter ISO code", "invalid_currency")
	}
	for _, p := range body.Products {
		if msg := validateProduct(p); msg != "" {
			return respondError(c, http.StatusUnprocessableEntity, msg, "invalid_catalog")
		}
		if msg := store.ValidBooking(p.Booking); msg != "" {
			return respondError(c, http.StatusUnprocessableEntity, msg, "invalid_booking")
		}
	}
	if err := h.st.PutCatalog(c.Request().Context(), body.Currency, body.Products); err != nil {
		c.Logger().Errorf("put catalog: %v", err)
		return respondError(c, http.StatusInternalServerError, "failed to store catalog", "internal")
	}
	return c.NoContent(http.StatusNoContent)
}
