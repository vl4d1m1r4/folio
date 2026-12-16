package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"folio-commerce/internal/booking"
	"folio-commerce/internal/store"

	"github.com/labstack/echo/v4"
)

// registerBooking adds the public availability routes. Folio's proxy answers
// shop_closed before these are reached while the shop is not selling.
func registerBooking(g *echo.Group, st *store.Store, cfg Config) {
	h := bookingHandler{st, cfg}
	g.GET("/booking/days", h.days)
	g.GET("/booking/times", h.times)
	g.POST("/booking/hold", h.hold)
}

type bookingHandler struct {
	st  *store.Store
	cfg Config
}

// bookingParams reads product, calendar and tz. A missing tz is the
// booking_display_time_zone setting; ok is false once a response is written.
func (h bookingHandler) bookingParams(c echo.Context) (productID, calendarID int64, tz string, loc *time.Location, ok bool, err error) {
	tz, loc, ok, err = h.zone(c, c.QueryParam("tz"))
	if !ok {
		return 0, 0, "", nil, false, err
	}
	productID, perr := strconv.ParseInt(c.QueryParam("product"), 10, 64)
	calendarID, cerr := strconv.ParseInt(c.QueryParam("calendar"), 10, 64)
	if perr != nil || cerr != nil || productID <= 0 || calendarID <= 0 {
		return 0, 0, "", nil, false, notBookable(c)
	}
	return productID, calendarID, tz, loc, true, nil
}

// zone resolves a requested zone; "" is the booking_display_time_zone
// setting. ok is false once a response is written.
func (h bookingHandler) zone(c echo.Context, tz string) (string, *time.Location, bool, error) {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		bs, err := h.st.BookingSettings(c.Request().Context())
		if err != nil {
			return "", nil, false, internalError(c, "failed to load availability", err)
		}
		tz = bs.DisplayTimeZone
	}
	if tz == "Local" {
		return "", nil, false, invalidTimeZone(c)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return "", nil, false, invalidTimeZone(c)
	}
	return tz, loc, true, nil
}

func invalidTimeZone(c echo.Context) error {
	return respondError(c, http.StatusUnprocessableEntity, "unknown time zone", "invalid_time_zone")
}

func notBookable(c echo.Context) error {
	return respondError(c, http.StatusNotFound, "this service cannot be booked", "not_bookable")
}

// parseLocal parses s in layout as a local time in loc; it must be canonical.
func parseLocal(layout, s string, loc *time.Location) (time.Time, bool) {
	t, err := time.ParseInLocation(layout, s, loc)
	if err != nil || t.Format(layout) != s {
		return time.Time{}, false
	}
	return t, true
}

// availability runs the query; ok is false once an error response is written.
func (h bookingHandler) availability(c echo.Context, q store.AvailabilityQuery) ([]booking.Day, bool, error) {
	days, err := h.st.Availability(c.Request().Context(), q)
	if errors.Is(err, store.ErrNotBookable) {
		return nil, false, notBookable(c)
	}
	if err != nil {
		return nil, false, internalError(c, "failed to load availability", err)
	}
	return days, true, nil
}

// days — GET /shop/api/booking/days?product=&calendar=&month=2026-12&tz=
// Local dates in tz of the month that have at least one free start.
func (h bookingHandler) days(c echo.Context) error {
	productID, calendarID, tz, loc, ok, err := h.bookingParams(c)
	if !ok {
		return err
	}
	month := c.QueryParam("month")
	first, ok := parseLocal("2006-01", month, loc)
	if !ok {
		return respondError(c, http.StatusUnprocessableEntity, "month must be YYYY-MM", "invalid_month")
	}
	days, ok, err := h.availability(c, store.AvailabilityQuery{
		ProductID: productID, CalendarID: calendarID,
		From: first.UTC(), To: first.AddDate(0, 1, 0).UTC(),
		Display: loc, Now: clock(h.cfg),
	})
	if !ok {
		return err
	}
	out := []string{}
	for _, d := range days {
		if strings.HasPrefix(d.Date, month+"-") && len(d.Slots) > 0 {
			out = append(out, d.Date)
		}
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, map[string]any{"month": month, "tz": tz, "days": out})
}

// times — GET /shop/api/booking/times?product=&calendar=&date=2026-12-16&tz=
// The free slots of one local date in tz, with the appointment's price.
func (h bookingHandler) times(c echo.Context) error {
	productID, calendarID, tz, loc, ok, err := h.bookingParams(c)
	if !ok {
		return err
	}
	date := c.QueryParam("date")
	day, ok := parseLocal("2006-01-02", date, loc)
	if !ok {
		return respondError(c, http.StatusUnprocessableEntity, "date must be YYYY-MM-DD", "invalid_date")
	}
	ctx := c.Request().Context()
	now := clock(h.cfg)
	slots, ok, err := h.daySlots(c, productID, calendarID, day, loc, now)
	if !ok {
		return err
	}
	quote, err := h.st.BookingQuote(ctx, productID, calendarID, now)
	if errors.Is(err, store.ErrNotBookable) {
		return notBookable(c)
	}
	if err != nil {
		return internalError(c, "failed to load availability", err)
	}
	currency, err := h.st.Currency(ctx)
	if err != nil {
		return internalError(c, "failed to load availability", err)
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, map[string]any{
		"date": date, "tz": tz, "slots": slots, "price": quote, "currency": currency,
	})
}

// daySlots returns the free slots of the local date that starts at day (a
// midnight in loc). ok is false once an error response is written.
func (h bookingHandler) daySlots(c echo.Context, productID, calendarID int64, day time.Time, loc *time.Location, now time.Time) ([]booking.Slot, bool, error) {
	days, ok, err := h.availability(c, store.AvailabilityQuery{
		ProductID: productID, CalendarID: calendarID,
		From: day.UTC(), To: day.AddDate(0, 0, 1).UTC(),
		Display: loc, Now: now,
	})
	if !ok {
		return nil, false, err
	}
	date := day.Format("2006-01-02")
	slots := []booking.Slot{}
	for _, d := range days {
		if d.Date == date {
			slots = append(slots, d.Slots...)
		}
	}
	return slots, true, nil
}

// hold — POST /shop/api/booking/hold {product, calendar, start_utc, tz, client_key}
// Holds the start as its own cart line (creating the cart and its cookie when
// the request has none). The server re-checks the start against the same
// availability the times endpoint offers; the client sends no price.
// 409 slot_taken carries the fresh slots of that date in tz.
func (h bookingHandler) hold(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	var body struct {
		Product   int64  `json:"product"`
		Calendar  int64  `json:"calendar"`
		Start     string `json:"start_utc"`
		TZ        string `json:"tz"`
		ClientKey string `json:"client_key"`
	}
	if err := c.Bind(&body); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON", "invalid_json")
	}
	tz, loc, ok, err := h.zone(c, body.TZ)
	if !ok {
		return err
	}
	if body.Product <= 0 || body.Calendar <= 0 {
		return notBookable(c)
	}
	if n := len(body.ClientKey); n < 8 || n > 64 {
		return invalidField(c, "client_key", "client_key must be 8 to 64 characters")
	}
	start, perr := time.Parse(time.RFC3339, body.Start)
	if perr != nil {
		return invalidField(c, "start_utc", "start_utc must be an RFC 3339 time")
	}
	ctx := c.Request().Context()
	cartID, token, err := CartFromRequest(c, h.st)
	if err != nil {
		return internalError(c, "failed to hold the time", err)
	}
	now := clock(h.cfg)
	hold, err := h.st.HoldSlot(ctx, store.HoldInput{
		CartID: cartID, ProductID: body.Product, CalendarID: body.Calendar,
		Start: start, BuyerTZ: tz, ClientKey: body.ClientKey, Now: now,
	})
	var taken *store.SlotTakenError
	var fe *store.FieldError
	switch {
	case errors.Is(err, store.ErrNotBookable):
		return notBookable(c)
	case errors.As(err, &taken):
		l := start.In(loc)
		day := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
		slots, ok, err := h.daySlots(c, body.Product, body.Calendar, day, loc, now)
		if !ok {
			return err
		}
		return c.JSON(http.StatusConflict, map[string]any{
			"error": "this time is no longer available", "code": "slot_taken",
			"date": day.Format("2006-01-02"), "tz": tz, "slots": slots,
		})
	case errors.As(err, &fe):
		return invalidField(c, fe.Field, fe.Field+" is invalid")
	case err != nil:
		return internalError(c, "failed to hold the time", err)
	}
	if hold.CartToken != "" {
		token = hold.CartToken
	}
	setCartCookie(c, h.cfg, token)
	cart, err := BuildCartResponse(c, h.st, hold.CartID, c.QueryParam("lang"), now)
	if err != nil {
		return internalError(c, "failed to load cart", err)
	}
	return c.JSON(http.StatusCreated, map[string]any{
		"line_id": hold.LineID, "appointment_id": hold.AppointmentID,
		"start_utc": hold.Start, "end_utc": hold.End, "expires_at": hold.ExpiresAt,
		"price": store.BookingQuote{BaseMinor: hold.BaseMinor, FeeMinor: hold.FeeMinor, TotalMinor: hold.BaseMinor + hold.FeeMinor},
		"cart":  cart,
	})
}
