package api

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"folio-commerce/internal/payments"
	"folio-commerce/internal/store"

	"github.com/labstack/echo/v4"
)

// Field length caps, in characters.
const (
	maxShortField = 200
	maxLangField  = 10
	maxNoteField  = 1000
)

var (
	emailRe   = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	countryRe = regexp.MustCompile(`^[A-Z]{2}$`)
)

// PublicLine and PublicOrder are the buyer-facing order shapes: no contact
// details, address, notes or internal ids.
type PublicLine struct {
	Title          string `json:"title"`
	SKU            string `json:"sku"`
	Qty            int    `json:"qty"`
	UnitPriceMinor int64  `json:"unit_price_minor"`
	LineTotalMinor int64  `json:"line_total_minor"`
	// Appointment is the buyer's own booked time on a booking line.
	Appointment *PublicAppointment `json:"appointment,omitempty"`
}

// PublicAppointment is the buyer-facing appointment of an order line: its
// calendar, times, status and pay-by time; no review reason or internal ids.
type PublicAppointment struct {
	CalendarID  int64   `json:"calendar_id"`
	Start       string  `json:"start_utc"`
	End         string  `json:"end_utc"`
	CalendarTZ  string  `json:"calendar_tz"`
	BuyerTZ     string  `json:"buyer_tz"`
	DurationMin int     `json:"duration_min"`
	Status      string  `json:"status"`
	PayBy       *string `json:"pay_by"`
}

type PublicOrder struct {
	Number        int64  `json:"number"`
	Token         string `json:"token"`
	Status        string `json:"status"`
	Lang          string `json:"lang"`
	Currency      string `json:"currency"`
	PaymentMethod string `json:"payment_method"`
	CreatedAt     string `json:"created_at"`
	// PaidAt: when the payment was recorded; null while unpaid.
	PaidAt *string `json:"paid_at"`
	// PayBy: end of a card order's payment window; null for other methods.
	PayBy         *string      `json:"pay_by"`
	NeedsShipping bool         `json:"needs_shipping"`
	Lines         []PublicLine `json:"lines"`
	Subtotal      int64        `json:"subtotal_minor"`
	Shipping      int64        `json:"shipping_minor"`
	VATTotal      int64        `json:"vat_total_minor"`
	Total         int64        `json:"total_minor"`
}

// NewPublicOrder builds the public shape of an order. The admin shape is the
// JSON of store.Order itself.
func NewPublicOrder(o store.Order) PublicOrder {
	p := PublicOrder{
		Number: o.Number, Token: o.Token, Status: o.Status, Lang: o.Lang, Currency: o.Currency,
		PaymentMethod: o.PaymentMethod, CreatedAt: o.CreatedAt, PaidAt: o.PaidAt, PayBy: o.PayBy, NeedsShipping: o.NeedsShipping, Lines: []PublicLine{},
		Subtotal: o.Subtotal, Shipping: o.Shipping, VATTotal: o.VATTotal, Total: o.Total,
	}
	for _, l := range o.Lines {
		pl := PublicLine{Title: l.Title, SKU: l.SKU, Qty: l.Qty, UnitPriceMinor: l.UnitPriceMinor, LineTotalMinor: l.LineTotalMinor}
		if a := l.Appointment; a != nil {
			pl.Appointment = &PublicAppointment{
				CalendarID: a.CalendarID, Start: a.Start, End: a.End, CalendarTZ: a.CalendarTZ, BuyerTZ: a.BuyerTZ,
				DurationMin: a.DurationMin, Status: a.Status, PayBy: a.PayBy,
			}
		}
		p.Lines = append(p.Lines, pl)
	}
	return p
}

type checkoutHandler struct {
	st  *store.Store
	cfg Config
}

func registerCheckout(g *echo.Group, st *store.Store, cfg Config) {
	h := checkoutHandler{st, cfg}
	g.GET("/checkout/options", h.options)
	g.POST("/checkout", h.checkout)
	g.GET("/orders/:token", h.order)
	g.POST("/orders/:token/pay", h.pay)
}

type optionsZone struct {
	ID            int64    `json:"id"`
	Name          string   `json:"name"`
	Countries     []string `json:"countries"`
	RateMinor     int64    `json:"rate_minor"`
	FreeOverMinor *int64   `json:"free_over_minor"`
}

// cartKind reports whether the request's cart has a booking line and whether
// it needs shipping (a line that is not a booking line; an empty or missing
// cart counts as needing it). It returns the cart id too (0: none).
func (h checkoutHandler) cartKind(c echo.Context) (cartID int64, hasBooking, needsShipping bool, err error) {
	cartID, _, err = CartFromRequest(c, h.st)
	if err != nil || cartID == 0 {
		return cartID, false, true, err
	}
	lines, err := h.st.CartLines(c.Request().Context(), cartID, clock(h.cfg))
	if err != nil {
		return 0, false, true, err
	}
	for _, l := range lines {
		if l.Booking != nil {
			hasBooking = true
		} else {
			needsShipping = true
		}
	}
	return cartID, hasBooking, needsShipping || len(lines) == 0, nil
}

// options — GET /shop/api/checkout/options?lang=en. payment_methods leaves
// out cash on delivery when the cart has a booking line; needs_shipping says
// whether the address and zone are asked for.
func (h checkoutHandler) options(c echo.Context) error {
	ctx := c.Request().Context()
	_, hasBooking, needsShipping, err := h.cartKind(c)
	if err != nil {
		c.Logger().Errorf("checkout options: %v", err)
		return respondError(c, http.StatusInternalServerError, "failed to load checkout options", "internal")
	}
	set, err := h.st.Settings(ctx)
	if err != nil {
		c.Logger().Errorf("checkout options: %v", err)
		return respondError(c, http.StatusInternalServerError, "failed to load checkout options", "internal")
	}
	zones, err := h.st.Zones(ctx)
	if err != nil {
		c.Logger().Errorf("checkout options: %v", err)
		return respondError(c, http.StatusInternalServerError, "failed to load checkout options", "internal")
	}
	out := struct {
		Currency       string        `json:"currency"`
		Countries      []string      `json:"countries"`
		Zones          []optionsZone `json:"zones"`
		PaymentMethods []string      `json:"payment_methods"`
		NeedsShipping  bool          `json:"needs_shipping"`
	}{set.Currency, []string{}, []optionsZone{}, set.MethodsFor(hasBooking), needsShipping}
	seen := map[string]bool{}
	for _, z := range zones {
		out.Zones = append(out.Zones, optionsZone{z.ID, z.Name, z.Countries, z.RateMinor, z.FreeOverMinor})
		for _, cc := range z.Countries {
			if !seen[cc] {
				seen[cc] = true
				out.Countries = append(out.Countries, cc)
			}
		}
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, out)
}

type checkoutRequest struct {
	Lang               string        `json:"lang"`
	Buyer              store.Buyer   `json:"buyer"`
	Address            store.Address `json:"address"`
	Note               string        `json:"note"`
	PaymentMethod      string        `json:"payment_method"`
	ExpectedTotalMinor int64         `json:"expected_total_minor"`
}

// validate trims the request and returns the first invalid field, or "".
// Without needsShipping the address is not asked for and is cleared.
func (r *checkoutRequest) validate(needsShipping bool) string {
	if !needsShipping {
		r.Address = store.Address{}
	}
	for _, p := range []*string{&r.Lang, &r.Buyer.Name, &r.Buyer.Email, &r.Buyer.Phone, &r.Address.Line1,
		&r.Address.Line2, &r.Address.City, &r.Address.PostalCode, &r.Address.Country, &r.Note, &r.PaymentMethod} {
		*p = strings.TrimSpace(*p)
	}
	short := func(v string) bool { return utf8.RuneCountInString(v) <= maxShortField }
	switch {
	case r.Buyer.Name == "" || !short(r.Buyer.Name):
		return "name"
	case !emailRe.MatchString(r.Buyer.Email) || !short(r.Buyer.Email):
		return "email"
	case r.Buyer.Phone == "" || !short(r.Buyer.Phone):
		return "phone"
	case r.Lang == "" || utf8.RuneCountInString(r.Lang) > maxLangField:
		return "lang"
	case utf8.RuneCountInString(r.Note) > maxNoteField:
		return "note"
	case !needsShipping:
		return ""
	case r.Address.Line1 == "" || !short(r.Address.Line1):
		return "line1"
	case !short(r.Address.Line2):
		return "line2"
	case r.Address.City == "" || !short(r.Address.City):
		return "city"
	case r.Address.PostalCode == "" || !short(r.Address.PostalCode):
		return "postal_code"
	case !countryRe.MatchString(r.Address.Country):
		return "country"
	}
	return ""
}

// checkout — POST /shop/api/checkout
func (h checkoutHandler) checkout(c echo.Context) error {
	var req checkoutRequest
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON", "invalid_json")
	}
	cartID, _, needsShipping, err := h.cartKind(c)
	if err != nil {
		c.Logger().Errorf("checkout: %v", err)
		return respondError(c, http.StatusInternalServerError, "failed to place the order", "internal")
	}
	if field := req.validate(needsShipping); field != "" {
		return c.JSON(http.StatusUnprocessableEntity, map[string]string{
			"error": field + " is missing or invalid", "code": "invalid_field", "field": field})
	}
	at := clock(h.cfg)
	order, err := h.st.PlaceOrder(c.Request().Context(), cartID, store.CheckoutInput{
		Lang: req.Lang, Buyer: req.Buyer, Address: req.Address, Note: req.Note,
		PaymentMethod: req.PaymentMethod, ExpectedTotalMinor: req.ExpectedTotalMinor, Now: at,
	})
	c.Response().Header().Set("Cache-Control", "no-store")
	if err == nil {
		out := map[string]any{"kind": "done", "order": NewPublicOrder(order)}
		if order.PaymentMethod == store.PaymentMethodCard {
			_, form, err := h.st.NewAttempt(c.Request().Context(), order.ID, h.cfg.PublicURL, at)
			if err != nil {
				c.Logger().Errorf("checkout payment: %v", err)
				return respondError(c, http.StatusInternalServerError, "failed to start the payment", "internal")
			}
			out["payment"] = paymentForm{form.URL, form.Fields}
		}
		return c.JSON(http.StatusCreated, out)
	}
	var stock *store.InsufficientStockError
	var taken *store.SlotTakenError
	switch {
	case errors.Is(err, store.ErrShopClosed):
		return respondError(c, http.StatusUnprocessableEntity, "the shop is not taking orders", "shop_closed")
	case errors.Is(err, store.ErrMethodUnavailable):
		return respondError(c, http.StatusUnprocessableEntity, "this payment method is not available", "method_unavailable")
	case errors.Is(err, store.ErrNoShipping):
		return respondError(c, http.StatusUnprocessableEntity, "we do not ship to this country", "no_shipping")
	case errors.Is(err, store.ErrCartEmpty):
		return respondError(c, http.StatusUnprocessableEntity, "the cart is empty", "cart_empty")
	case errors.Is(err, store.ErrUnavailable):
		return respondError(c, http.StatusConflict, "an item in the cart is no longer available", "unavailable")
	case errors.As(err, &stock):
		return c.JSON(http.StatusConflict, map[string]any{"error": "not enough stock", "code": "insufficient_stock",
			"variant_id": stock.VariantID, "available": stock.Available})
	case errors.As(err, &taken), errors.Is(err, store.ErrCartChanged):
		cart, cerr := BuildCartResponse(c, h.st, cartID, req.Lang, at)
		if cerr != nil {
			c.Logger().Errorf("checkout cart: %v", cerr)
			return respondError(c, http.StatusInternalServerError, "failed to load cart", "internal")
		}
		if taken != nil {
			return c.JSON(http.StatusConflict, map[string]any{"error": "the booked time is no longer free",
				"code": "slot_taken", "line_id": taken.LineID, "cart": cart})
		}
		return c.JSON(http.StatusConflict, map[string]any{"error": "the cart has changed", "code": "cart_changed", "cart": cart})
	}
	c.Logger().Errorf("checkout: %v", err)
	return respondError(c, http.StatusInternalServerError, "failed to place the order", "internal")
}

// order — GET /shop/api/orders/:token
func (h checkoutHandler) order(c echo.Context) error {
	o, err := h.st.OrderByToken(c.Request().Context(), c.Param("token"))
	if errors.Is(err, store.ErrNotFound) {
		return respondError(c, http.StatusNotFound, "order not found", "not_found")
	}
	if err != nil {
		c.Logger().Errorf("order: %v", err)
		return respondError(c, http.StatusInternalServerError, "failed to load order", "internal")
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, NewPublicOrder(o))
}

// paymentForm is the gateway form the site posts to send the buyer to pay.
type paymentForm struct {
	URL    string            `json:"url"`
	Fields map[string]string `json:"fields"`
}

// pay — POST /shop/api/orders/:token/pay: a new payment attempt for an unpaid
// card order. 409 already_paid; 410 pay_expired (cancelled or past pay_by).
func (h checkoutHandler) pay(c echo.Context) error {
	ctx := c.Request().Context()
	c.Response().Header().Set("Cache-Control", "no-store")
	o, err := h.st.OrderByToken(ctx, c.Param("token"))
	if err == nil {
		var form payments.Form
		if _, form, err = h.st.NewAttempt(ctx, o.ID, h.cfg.PublicURL, clock(h.cfg)); err == nil {
			return c.JSON(http.StatusOK, map[string]any{"payment": paymentForm{form.URL, form.Fields}})
		}
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		return respondError(c, http.StatusNotFound, "order not found", "not_found")
	case errors.Is(err, store.ErrAlreadyPaid):
		return respondError(c, http.StatusConflict, "the order is already paid", "already_paid")
	case errors.Is(err, store.ErrPayExpired):
		return respondError(c, http.StatusGone, "the order can no longer be paid", "pay_expired")
	case errors.Is(err, store.ErrMethodUnavailable):
		return respondError(c, http.StatusUnprocessableEntity, "this payment method is not available", "method_unavailable")
	}
	c.Logger().Errorf("pay: %v", err)
	return respondError(c, http.StatusInternalServerError, "failed to start the payment", "internal")
}
