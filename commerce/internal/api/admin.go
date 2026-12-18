package api

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"folio-commerce/internal/store"

	"github.com/labstack/echo/v4"
)

// adminHandler serves /internal/admin/*, which Folio's admin proxy reaches.
type adminHandler struct {
	st  *store.Store
	cfg Config
}

func registerAdmin(g *echo.Group, st *store.Store, cfg Config) {
	h := adminHandler{st, cfg}
	g.GET("/admin/stock", h.listStock)
	g.PUT("/admin/stock/:variant_id", h.putStock)

	g.GET("/admin/orders", h.listOrders)
	g.GET("/admin/orders/:id", h.getOrder)
	g.POST("/admin/orders/:id/status", h.setStatus)
	g.POST("/admin/orders/:id/paid", h.markPaid)
	g.POST("/admin/orders/:id/check-payment", h.checkPayment)
	g.PUT("/admin/orders/:id/note", h.setNote)

	g.GET("/admin/settings", h.getSettings)
	g.PUT("/admin/settings", h.putSettings)

	g.GET("/admin/payments", h.getPayments)
	g.PUT("/admin/payments", h.putPayments)

	g.GET("/admin/zones", h.listZones)
	g.POST("/admin/zones", h.createZone)
	g.PUT("/admin/zones/:id", h.updateZone)
	g.DELETE("/admin/zones/:id", h.deleteZone)

	registerAdminBooking(g, h)
	registerAdminAppointments(g, h)
}

// maxStockProducts caps product_ids on one stock read (a page of products).
const maxStockProducts = 100

// listStock — GET /internal/admin/stock?product_id=12 or
// ?product_ids=12,13 (at most maxStockProducts).
func (h adminHandler) listStock(c echo.Context) error {
	raw := c.QueryParam("product_ids")
	if raw == "" {
		raw = c.QueryParam("product_id")
	}
	parts := strings.Split(raw, ",")
	if raw == "" || len(parts) > maxStockProducts {
		return respondError(c, http.StatusBadRequest, "product_id or up to 100 product_ids are required", "invalid_id")
	}
	ids := make([]int64, 0, len(parts))
	for _, p := range parts {
		id, err := strconv.ParseInt(strings.TrimSpace(p), 10, 64)
		if err != nil || id <= 0 {
			return respondError(c, http.StatusBadRequest, "invalid product id", "invalid_id")
		}
		ids = append(ids, id)
	}
	rows, err := h.st.StockForProducts(c.Request().Context(), ids)
	if err != nil {
		c.Logger().Errorf("list stock %v: %v", ids, err)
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

const (
	defaultPageSize = 20
	maxPageSize     = 100
	maxInternalNote = 5000
)

// internalError logs err and answers 500 with msg.
func internalError(c echo.Context, msg string, err error) error {
	c.Logger().Errorf("%s: %v", msg, err)
	return respondError(c, http.StatusInternalServerError, msg, "internal")
}

func invalidField(c echo.Context, field, msg string) error {
	return c.JSON(http.StatusUnprocessableEntity, map[string]string{
		"error": msg, "code": "invalid_field", "field": field})
}

// queryInt parses a positive query parameter, falling back to def.
func queryInt(c echo.Context, name string, def int) int {
	n, err := strconv.Atoi(c.QueryParam(name))
	if err != nil || n < 1 {
		return def
	}
	return n
}

// listOrders — GET /internal/admin/orders?status=&q=&page=1&limit=20
func (h adminHandler) listOrders(c echo.Context) error {
	status := c.QueryParam("status")
	if status != "" && !store.KnownStatus(status) {
		return respondError(c, http.StatusBadRequest, "unknown status", "invalid_status")
	}
	page := queryInt(c, "page", 1)
	limit := min(queryInt(c, "limit", defaultPageSize), maxPageSize)
	items, total, err := h.st.ListOrders(c.Request().Context(), store.OrderFilter{
		Status: status, Q: c.QueryParam("q"), Page: page, Limit: limit,
		IncludeAwaitingPayment: c.QueryParam("awaiting_payment") == "1"})
	if err != nil {
		return internalError(c, "failed to list orders", err)
	}
	return c.JSON(http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "limit": limit})
}

// adminOrder is the admin order (store.Order's JSON) plus its status history.
type adminOrder struct {
	store.Order
	Events   []store.OrderEvent `json:"events"`
	Attempts []store.Attempt    `json:"attempts"`
}

// respondOrder answers 200 with the admin order and its events.
func (h adminHandler) respondOrder(c echo.Context, o store.Order) error {
	evs, err := h.st.OrderEvents(c.Request().Context(), o.ID)
	if err != nil {
		return internalError(c, "failed to load order", err)
	}
	atts, err := h.st.Attempts(c.Request().Context(), o.ID)
	if err != nil {
		return internalError(c, "failed to load order", err)
	}
	return c.JSON(http.StatusOK, adminOrder{o, evs, atts})
}

// getOrder — GET /internal/admin/orders/:id
func (h adminHandler) getOrder(c echo.Context) error {
	id, ok := pathID(c, "id")
	if !ok {
		return respondError(c, http.StatusBadRequest, "invalid order id", "invalid_id")
	}
	o, err := h.st.OrderByID(c.Request().Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return respondError(c, http.StatusNotFound, "order not found", "not_found")
	}
	if err != nil {
		return internalError(c, "failed to load order", err)
	}
	return h.respondOrder(c, o)
}

// setStatus — POST /internal/admin/orders/:id/status {"status","note"}
func (h adminHandler) setStatus(c echo.Context) error {
	id, ok := pathID(c, "id")
	if !ok {
		return respondError(c, http.StatusBadRequest, "invalid order id", "invalid_id")
	}
	var body struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := c.Bind(&body); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON", "invalid_json")
	}
	body.Note = strings.TrimSpace(body.Note)
	if utf8.RuneCountInString(body.Note) > maxNoteField {
		return invalidField(c, "note", "note is too long")
	}
	o, err := h.st.ChangeStatus(c.Request().Context(), id, body.Status, body.Note, clock(h.cfg))
	var te *store.TransitionError
	switch {
	case errors.Is(err, store.ErrNotFound):
		return respondError(c, http.StatusNotFound, "order not found", "not_found")
	case errors.As(err, &te):
		return respondError(c, http.StatusUnprocessableEntity, te.Error(), "invalid_transition")
	case errors.Is(err, store.ErrPaymentRequired):
		return respondError(c, http.StatusConflict, err.Error(), "payment_required")
	case err != nil:
		return internalError(c, "failed to change the status", err)
	}
	return h.respondOrder(c, o)
}

// markPaid — POST /internal/admin/orders/:id/paid records the payment of an
// order (offline payment). A repeat returns the order unchanged; a payment
// after the order was cancelled is flagged for review (payment_review).
func (h adminHandler) markPaid(c echo.Context) error {
	id, ok := pathID(c, "id")
	if !ok {
		return respondError(c, http.StatusBadRequest, "invalid order id", "invalid_id")
	}
	o, err := h.st.MarkPaid(c.Request().Context(), id, clock(h.cfg))
	if errors.Is(err, store.ErrNotFound) {
		return respondError(c, http.StatusNotFound, "order not found", "not_found")
	}
	if err != nil {
		return internalError(c, "failed to mark the order paid", err)
	}
	return h.respondOrder(c, o)
}

// checkPayment — POST /internal/admin/orders/:id/check-payment asks the bank
// about the order's card payment attempts and records the answers. 409
// not_supported when the provider cannot query (or has no API
// credentials), 502 query_failed when the bank did not answer.
func (h adminHandler) checkPayment(c echo.Context) error {
	id, ok := pathID(c, "id")
	if !ok {
		return respondError(c, http.StatusBadRequest, "invalid order id", "invalid_id")
	}
	o, err := h.st.CheckPayment(c.Request().Context(), id, clock(h.cfg))
	switch {
	case errors.Is(err, store.ErrNotFound):
		return respondError(c, http.StatusNotFound, "order not found", "not_found")
	case errors.Is(err, store.ErrQueryUnsupported):
		return respondError(c, http.StatusConflict, err.Error(), "not_supported")
	case errors.Is(err, store.ErrQueryFailed):
		c.Logger().Warnf("check payment of order %d: %v", id, err)
		return respondError(c, http.StatusBadGateway, store.ErrQueryFailed.Error(), "query_failed")
	case err != nil:
		return internalError(c, "failed to check the payment", err)
	}
	return h.respondOrder(c, o)
}

// setNote — PUT /internal/admin/orders/:id/note {"internal_note"}
func (h adminHandler) setNote(c echo.Context) error {
	id, ok := pathID(c, "id")
	if !ok {
		return respondError(c, http.StatusBadRequest, "invalid order id", "invalid_id")
	}
	var body struct {
		InternalNote string `json:"internal_note"`
	}
	if err := c.Bind(&body); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON", "invalid_json")
	}
	note := strings.TrimSpace(body.InternalNote)
	if utf8.RuneCountInString(note) > maxInternalNote {
		return invalidField(c, "internal_note", "internal_note is too long")
	}
	o, err := h.st.SetInternalNote(c.Request().Context(), id, note, clock(h.cfg))
	if errors.Is(err, store.ErrNotFound) {
		return respondError(c, http.StatusNotFound, "order not found", "not_found")
	}
	if err != nil {
		return internalError(c, "failed to save the note", err)
	}
	return h.respondOrder(c, o)
}

// adminSettings fixes the settings' JSON key order.
type adminSettings struct {
	ShippingVATRateBP int    `json:"shipping_vat_rate_bp"`
	CODEnabled        bool   `json:"cod_enabled"`
	BankTransfer      bool   `json:"bank_transfer_enabled"`
	Currency          string `json:"currency"`
}

func toAdminSettings(s store.ShopSettings) adminSettings {
	return adminSettings{s.ShippingVATRateBP, s.CODEnabled, s.BankTransferEnabled, s.Currency}
}

// getSettings — GET /internal/admin/settings
func (h adminHandler) getSettings(c echo.Context) error {
	s, err := h.st.Settings(c.Request().Context())
	if err != nil {
		return internalError(c, "failed to load settings", err)
	}
	return c.JSON(http.StatusOK, toAdminSettings(s))
}

// putSettings — PUT /internal/admin/settings {"shipping_vat_rate_bp","cod_enabled",
// "bank_transfer_enabled"}. currency is read-only (it comes from the catalog)
// and ignored; a missing cod_enabled or bank_transfer_enabled keeps the
// current value.
func (h adminHandler) putSettings(c echo.Context) error {
	var body struct {
		ShippingVATRateBP *int  `json:"shipping_vat_rate_bp"`
		CODEnabled        *bool `json:"cod_enabled"`
		BankTransfer      *bool `json:"bank_transfer_enabled"`
	}
	if err := c.Bind(&body); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON", "invalid_json")
	}
	if body.ShippingVATRateBP == nil || *body.ShippingVATRateBP < 0 || *body.ShippingVATRateBP > 10000 {
		return respondError(c, http.StatusUnprocessableEntity,
			"shipping_vat_rate_bp must be between 0 and 10000", "invalid_rate")
	}
	ctx := c.Request().Context()
	cur, err := h.st.Settings(ctx)
	if err != nil {
		return internalError(c, "failed to save settings", err)
	}
	cod := cur.CODEnabled
	if body.CODEnabled != nil {
		cod = *body.CODEnabled
	}
	bank := cur.BankTransferEnabled
	if body.BankTransfer != nil {
		bank = *body.BankTransfer
	}
	s, err := h.st.UpdateSettings(ctx, *body.ShippingVATRateBP, cod, bank)
	if err != nil {
		return internalError(c, "failed to save settings", err)
	}
	return c.JSON(http.StatusOK, toAdminSettings(s))
}

// listZones — GET /internal/admin/zones
func (h adminHandler) listZones(c echo.Context) error {
	zs, err := h.st.Zones(c.Request().Context())
	if err != nil {
		return internalError(c, "failed to load zones", err)
	}
	return c.JSON(http.StatusOK, zs)
}

// validateZone trims the zone and returns the first invalid field and why,
// or "".
func validateZone(z *store.Zone) (field, msg string) {
	z.Name = strings.TrimSpace(z.Name)
	switch {
	case z.Name == "" || utf8.RuneCountInString(z.Name) > maxShortField:
		return "name", "name is required"
	case len(z.Countries) == 0:
		return "countries", "at least one country is required"
	case z.RateMinor < 0:
		return "rate_minor", "rate_minor cannot be negative"
	case z.FreeOverMinor != nil && *z.FreeOverMinor < 0:
		return "free_over_minor", "free_over_minor cannot be negative"
	}
	seen := map[string]bool{}
	for _, cc := range z.Countries {
		if !countryRe.MatchString(cc) {
			return "countries", "each country must be 2 uppercase letters"
		}
		if seen[cc] {
			return "countries", cc + " is listed twice"
		}
		seen[cc] = true
	}
	return "", ""
}

// zoneOverlap returns a message when one of z's countries already belongs to
// another zone, or "". Checkout uses the first zone that lists a country, so
// a second zone for it would silently never apply.
func zoneOverlap(zones []store.Zone, z store.Zone) string {
	for _, other := range zones {
		if other.ID == z.ID {
			continue
		}
		for _, cc := range z.Countries {
			for _, oc := range other.Countries {
				if cc == oc {
					return fmt.Sprintf("%s is already in the zone %q", cc, other.Name)
				}
			}
		}
	}
	return ""
}

// checkZoneOverlap answers 422 when z shares a country with another zone,
// and 404 when z is an update (ID set) of a zone that does not exist.
func (h adminHandler) checkZoneOverlap(c echo.Context, z store.Zone) (bool, error) {
	zs, err := h.st.Zones(c.Request().Context())
	if err != nil {
		return false, internalError(c, "failed to load zones", err)
	}
	if z.ID != 0 && !slices.ContainsFunc(zs, func(o store.Zone) bool { return o.ID == z.ID }) {
		return false, respondError(c, http.StatusNotFound, "zone not found", "not_found")
	}
	if msg := zoneOverlap(zs, z); msg != "" {
		return false, invalidField(c, "countries", msg)
	}
	return true, nil
}

// createZone — POST /internal/admin/zones
func (h adminHandler) createZone(c echo.Context) error {
	var z store.Zone
	if err := c.Bind(&z); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON", "invalid_json")
	}
	if field, msg := validateZone(&z); field != "" {
		return invalidField(c, field, msg)
	}
	if ok, err := h.checkZoneOverlap(c, z); !ok {
		return err
	}
	out, err := h.st.CreateZone(c.Request().Context(), z)
	if err != nil {
		return internalError(c, "failed to save the zone", err)
	}
	return c.JSON(http.StatusCreated, out)
}

// updateZone — PUT /internal/admin/zones/:id
func (h adminHandler) updateZone(c echo.Context) error {
	id, ok := pathID(c, "id")
	if !ok {
		return respondError(c, http.StatusBadRequest, "invalid zone id", "invalid_id")
	}
	var z store.Zone
	if err := c.Bind(&z); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON", "invalid_json")
	}
	if field, msg := validateZone(&z); field != "" {
		return invalidField(c, field, msg)
	}
	z.ID = id
	if ok, err := h.checkZoneOverlap(c, z); !ok {
		return err
	}
	out, err := h.st.UpdateZone(c.Request().Context(), z)
	if errors.Is(err, store.ErrNotFound) {
		return respondError(c, http.StatusNotFound, "zone not found", "not_found")
	}
	if err != nil {
		return internalError(c, "failed to save the zone", err)
	}
	return c.JSON(http.StatusOK, out)
}

// deleteZone — DELETE /internal/admin/zones/:id
func (h adminHandler) deleteZone(c echo.Context) error {
	id, ok := pathID(c, "id")
	if !ok {
		return respondError(c, http.StatusBadRequest, "invalid zone id", "invalid_id")
	}
	err := h.st.DeleteZone(c.Request().Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return respondError(c, http.StatusNotFound, "zone not found", "not_found")
	}
	if err != nil {
		return internalError(c, "failed to delete the zone", err)
	}
	return c.NoContent(http.StatusNoContent)
}
