package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"folio-commerce/internal/store"

	"github.com/labstack/echo/v4"
)

const (
	cartCookieName = "folio_cart"
	cartCookieAge  = 30 * 24 * 60 * 60
	maxStockIDs    = 100
)

// CartLineJSON and CartResponse are the public cart shapes.
type CartLineJSON struct {
	LineID       int64  `json:"line_id"`
	VariantID    int64  `json:"variant_id"`
	ProductID    int64  `json:"product_id"`
	SKU          string `json:"sku"`
	Title        string `json:"title"`
	Qty          int    `json:"qty"`
	UnitPrice    int64  `json:"unit_price_minor"`
	RegularPrice int64  `json:"regular_price_minor"`
	LineTotal    int64  `json:"line_total_minor"`
	Available    bool   `json:"available"`
	MaxQty       *int64 `json:"max_qty"`
	Changed      bool   `json:"changed"`
	// Booking is the held appointment of a booking line, else null. The
	// line's prices include its fee.
	Booking *LineBookingJSON `json:"booking"`
}

// LineBookingJSON is a booking line's appointment; times are UTC.
type LineBookingJSON struct {
	AppointmentID int64      `json:"appointment_id"`
	CalendarID    int64      `json:"calendar_id"`
	Start         time.Time  `json:"start_utc"`
	End           time.Time  `json:"end_utc"`
	CalendarTZ    string     `json:"calendar_tz"`
	BuyerTZ       string     `json:"buyer_tz"`
	DurationMin   int        `json:"duration_min"`
	FeeMinor      int64      `json:"fee_minor"`
	ExpiresAt     *time.Time `json:"expires_at"`
	Live          bool       `json:"live"` // held and not expired
}

type CartResponse struct {
	Currency string `json:"currency"`
	Count    int    `json:"count"`
	Subtotal int64  `json:"subtotal_minor"`
	Changed  bool   `json:"changed"`
	// NeedsShipping: the cart has an ordinary line; HasBooking: a booking line.
	NeedsShipping bool           `json:"needs_shipping"`
	HasBooking    bool           `json:"has_booking"`
	Items         []CartLineJSON `json:"items"`
}

type cartHandler struct {
	st  *store.Store
	cfg Config
}

func registerCart(g *echo.Group, st *store.Store, cfg Config) {
	h := cartHandler{st, cfg}
	g.GET("/cart", h.get)
	g.POST("/cart/items", h.add)
	g.PATCH("/cart/items/:variant_id", h.patch)
	g.DELETE("/cart/items/:variant_id", h.remove)
	g.DELETE("/cart/lines/:line_id", h.removeLine)
	g.GET("/stock", h.stock)
}

func (h cartHandler) clock() time.Time { return clock(h.cfg) }

// BuildCartResponse builds the cart response for a cart and marks the
// reported price/availability changes as seen. A cartID of 0 is an empty cart.
func BuildCartResponse(c echo.Context, st *store.Store, cartID int64, lang string, at time.Time) (CartResponse, error) {
	ctx := c.Request().Context()
	cur, err := st.Currency(ctx)
	if err != nil {
		return CartResponse{}, err
	}
	resp := CartResponse{Currency: cur, Items: []CartLineJSON{}}
	if cartID == 0 {
		return resp, nil
	}
	lines, err := st.CartLines(ctx, cartID, at)
	if err != nil {
		return CartResponse{}, err
	}
	for _, l := range lines {
		avail := l.Available()
		changed := avail != l.SeenAvailable || (l.InCatalog && l.UnitPriceMinor != l.SeenPriceMinor)
		j := CartLineJSON{
			LineID: l.LineID, VariantID: l.VariantID, ProductID: l.ProductID, SKU: l.SKU,
			Title: store.PickTitle(l.Titles, lang), Qty: l.Qty,
			UnitPrice: l.UnitPriceMinor, RegularPrice: l.PriceMinor,
			Available: avail, MaxQty: l.MaxQty(), Changed: changed,
		}
		if !l.InCatalog {
			j.UnitPrice, j.RegularPrice = l.SeenPriceMinor, l.SeenPriceMinor
		}
		if b := l.Booking; b != nil {
			j.Booking = &LineBookingJSON{
				AppointmentID: b.AppointmentID, CalendarID: b.CalendarID, Start: b.Start, End: b.End,
				CalendarTZ: b.CalendarTZ, BuyerTZ: b.BuyerTZ, DurationMin: b.DurationMin,
				FeeMinor: b.FeeMinor, ExpiresAt: b.ExpiresAt, Live: b.Live,
			}
			resp.HasBooking = true
		} else {
			resp.NeedsShipping = true
		}
		if avail {
			j.LineTotal = j.UnitPrice * int64(l.Qty)
			resp.Count += l.Qty
			resp.Subtotal += j.LineTotal
		}
		resp.Changed = resp.Changed || changed
		resp.Items = append(resp.Items, j)
	}
	if err := st.MarkCartSeen(ctx, cartID, lines); err != nil {
		return CartResponse{}, err
	}
	return resp, nil
}

// CartFromRequest returns the cart id for the request's cookie token and the
// token, or 0 when there is no known cart.
func CartFromRequest(c echo.Context, st *store.Store) (int64, string, error) {
	ck, err := c.Cookie(cartCookieName)
	if err != nil || ck.Value == "" {
		return 0, "", nil
	}
	id, err := st.CartByToken(c.Request().Context(), ck.Value)
	if errors.Is(err, store.ErrNotFound) {
		return 0, "", nil
	}
	return id, ck.Value, err
}

func (h cartHandler) setCookie(c echo.Context, token string) { setCartCookie(c, h.cfg, token) }

// setCartCookie sets (or renews) the cart cookie.
func setCartCookie(c echo.Context, cfg Config, token string) {
	c.SetCookie(&http.Cookie{
		Name: cartCookieName, Value: token, Path: "/shop", MaxAge: cartCookieAge,
		Expires:  clock(cfg).Add(cartCookieAge * time.Second),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: cfg.SecureCookies,
	})
}

// respond writes the cart response, renewing the cookie when the request has
// a cart.
func (h cartHandler) respond(c echo.Context, cartID int64, token string) error {
	resp, err := BuildCartResponse(c, h.st, cartID, c.QueryParam("lang"), h.clock())
	if err != nil {
		c.Logger().Errorf("cart: %v", err)
		return respondError(c, http.StatusInternalServerError, "failed to load cart", "internal")
	}
	if cartID != 0 {
		// The cookie is renewed, so the cart's age is too (see
		// store.CartSweeper); a failed touch only shortens its life.
		if err := h.st.TouchCart(c.Request().Context(), cartID, h.clock()); err != nil {
			c.Logger().Errorf("cart: touch: %v", err)
		}
		h.setCookie(c, token)
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, resp)
}

// cartError maps store errors to API errors.
func cartError(c echo.Context, err error) error {
	var stock *store.InsufficientStockError
	switch {
	case errors.Is(err, store.ErrInvalidQuantity):
		return respondError(c, http.StatusUnprocessableEntity, "quantity must be between 1 and 99", "invalid_quantity")
	case errors.Is(err, store.ErrUnavailable):
		return respondError(c, http.StatusUnprocessableEntity, "this item is not available", "unavailable")
	case errors.Is(err, store.ErrBookingRequired):
		return respondError(c, http.StatusUnprocessableEntity, "choose a time to book this service", "booking_required")
	case errors.Is(err, store.ErrNotInCart):
		return respondError(c, http.StatusNotFound, "item is not in the cart", "not_in_cart")
	case errors.As(err, &stock):
		return c.JSON(http.StatusConflict, map[string]any{
			"error": "not enough stock", "code": "insufficient_stock", "available": stock.Available})
	}
	c.Logger().Errorf("cart: %v", err)
	return respondError(c, http.StatusInternalServerError, "failed to update cart", "internal")
}

func (h cartHandler) get(c echo.Context) error {
	id, token, err := CartFromRequest(c, h.st)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load cart", "internal")
	}
	return h.respond(c, id, token)
}

func (h cartHandler) add(c echo.Context) error {
	var body struct {
		VariantID int64 `json:"variant_id"`
		Qty       int   `json:"qty"`
	}
	if err := c.Bind(&body); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON", "invalid_json")
	}
	if body.Qty < 1 || body.Qty > store.MaxLineQty {
		return cartError(c, store.ErrInvalidQuantity)
	}
	ctx := c.Request().Context()
	id, token, err := CartFromRequest(c, h.st)
	if err != nil {
		return cartError(c, err)
	}
	if id != 0 {
		err = h.st.AddToCart(ctx, id, body.VariantID, body.Qty, h.clock())
		if errors.Is(err, store.ErrNotFound) {
			id = 0 // swept since the cookie was read: start a new cart
		} else if err != nil {
			return cartError(c, err)
		}
	}
	if id == 0 {
		// The cart is created with its first line, so a rejected add leaves none.
		if id, token, err = h.st.AddToNewCart(ctx, body.VariantID, body.Qty, h.clock()); err != nil {
			return cartError(c, err)
		}
	}
	return h.respond(c, id, token)
}

func (h cartHandler) patch(c echo.Context) error {
	vid, ok := pathID(c, "variant_id")
	if !ok {
		return respondError(c, http.StatusBadRequest, "invalid variant id", "invalid_id")
	}
	var body struct {
		Qty int `json:"qty"`
	}
	if err := c.Bind(&body); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON", "invalid_json")
	}
	id, token, err := CartFromRequest(c, h.st)
	if err != nil {
		return cartError(c, err)
	}
	if id == 0 {
		if body.Qty < 0 || body.Qty > store.MaxLineQty {
			return cartError(c, store.ErrInvalidQuantity)
		}
		if body.Qty == 0 {
			return h.respond(c, 0, "")
		}
		return cartError(c, store.ErrNotInCart)
	}
	if err := h.st.SetCartQty(c.Request().Context(), id, vid, body.Qty, h.clock()); err != nil {
		return cartError(c, err)
	}
	return h.respond(c, id, token)
}

func (h cartHandler) remove(c echo.Context) error {
	vid, ok := pathID(c, "variant_id")
	if !ok {
		return respondError(c, http.StatusBadRequest, "invalid variant id", "invalid_id")
	}
	id, token, err := CartFromRequest(c, h.st)
	if err != nil {
		return cartError(c, err)
	}
	if id != 0 {
		if err := h.st.SetCartQty(c.Request().Context(), id, vid, 0, h.clock()); err != nil {
			return cartError(c, err)
		}
	}
	return h.respond(c, id, token)
}

// removeLine — DELETE /shop/api/cart/lines/:line_id removes a line by id
// (the way to remove a booking line, which also releases its hold). A line
// that is already gone answers with the cart, like removing by variant.
func (h cartHandler) removeLine(c echo.Context) error {
	lid, ok := pathID(c, "line_id")
	if !ok {
		return respondError(c, http.StatusBadRequest, "invalid line id", "invalid_id")
	}
	id, token, err := CartFromRequest(c, h.st)
	if err != nil {
		return cartError(c, err)
	}
	if id != 0 {
		err := h.st.RemoveCartLine(c.Request().Context(), id, lid, h.clock())
		if err != nil && !errors.Is(err, store.ErrNotInCart) {
			return cartError(c, err)
		}
	}
	return h.respond(c, id, token)
}

type stockEntry struct {
	Available bool   `json:"available"`
	Qty       *int64 `json:"qty"`
}

// stock — GET /shop/api/stock?variants=40,41
func (h cartHandler) stock(c echo.Context) error {
	var ids []string
	for _, s := range strings.Split(c.QueryParam("variants"), ",") {
		if s = strings.TrimSpace(s); s != "" {
			ids = append(ids, s)
		}
	}
	if len(ids) > maxStockIDs {
		return respondError(c, http.StatusUnprocessableEntity, "at most 100 variants per request", "too_many_variants")
	}
	out := map[string]stockEntry{}
	for _, s := range ids {
		id, err := strconv.ParseInt(s, 10, 64)
		if err != nil || id <= 0 {
			return respondError(c, http.StatusUnprocessableEntity, "invalid variant id", "invalid_id")
		}
		vs, err := h.st.VariantStateByID(c.Request().Context(), id, h.clock())
		if err != nil {
			return respondError(c, http.StatusInternalServerError, "failed to read stock", "internal")
		}
		e := stockEntry{Available: vs.Available(), Qty: vs.MaxQty()}
		if !vs.InCatalog || !vs.Sellable {
			e.Available = false
		}
		out[strconv.FormatInt(id, 10)] = e
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, out)
}
