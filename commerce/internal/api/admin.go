package api

import (
	"errors"
	"net/http"
	"strconv"

	"folio-commerce/internal/store"

	"github.com/labstack/echo/v4"
)

// adminHandler serves /internal/admin/*, which Folio's admin proxy reaches.
type adminHandler struct{ st *store.Store }

func registerAdmin(g *echo.Group, st *store.Store) {
	h := adminHandler{st}
	g.GET("/admin/stock", h.listStock)
	g.PUT("/admin/stock/:variant_id", h.putStock)
}

// listStock — GET /internal/admin/stock?product_id=12
func (h adminHandler) listStock(c echo.Context) error {
	id, err := strconv.ParseInt(c.QueryParam("product_id"), 10, 64)
	if err != nil || id <= 0 {
		return respondError(c, http.StatusBadRequest, "product_id is required", "invalid_id")
	}
	rows, err := h.st.StockForProduct(c.Request().Context(), id)
	if err != nil {
		c.Logger().Errorf("list stock %d: %v", id, err)
		return respondError(c, http.StatusInternalServerError, "failed to load stock", "internal")
	}
	return c.JSON(http.StatusOK, rows)
}

// putStock — PUT /internal/admin/stock/:variant_id
func (h adminHandler) putStock(c echo.Context) error {
	id, ok := pathID(c, "variant_id")
	if !ok {
		return respondError(c, http.StatusBadRequest, "invalid variant id", "invalid_id")
	}
	var body struct {
		TrackStock bool  `json:"track_stock"`
		OnHand     int64 `json:"on_hand"`
	}
	if err := c.Bind(&body); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON", "invalid_json")
	}
	if body.OnHand < 0 {
		return respondError(c, http.StatusUnprocessableEntity, "on_hand cannot be negative", "invalid_quantity")
	}
	row, err := h.st.SetStock(c.Request().Context(), id, body.TrackStock, body.OnHand)
	if errors.Is(err, store.ErrNotFound) {
		return respondError(c, http.StatusNotFound, "variant not found", "not_found")
	}
	if err != nil {
		c.Logger().Errorf("set stock %d: %v", id, err)
		return respondError(c, http.StatusInternalServerError, "failed to save stock", "internal")
	}
	return c.JSON(http.StatusOK, row)
}
