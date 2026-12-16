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
}

type bookingHandler struct {
	st  *store.Store
	cfg Config
}

// bookingParams reads product, calendar and tz. A missing tz is the
// booking_display_time_zone setting; ok is false once a response is written.
func (h bookingHandler) bookingParams(c echo.Context) (productID, calendarID int64, tz string, loc *time.Location, ok bool, err error) {
	tz = strings.TrimSpace(c.QueryParam("tz"))
	if tz == "" {
		bs, err := h.st.BookingSettings(c.Request().Context())
		if err != nil {
			return 0, 0, "", nil, false, internalError(c, "failed to load availability", err)
		}
		tz = bs.DisplayTimeZone
	}
	if tz == "Local" {
		return 0, 0, "", nil, false, invalidTimeZone(c)
	}
	loc, lerr := time.LoadLocation(tz)
	if lerr != nil {
		return 0, 0, "", nil, false, invalidTimeZone(c)
	}
	productID, perr := strconv.ParseInt(c.QueryParam("product"), 10, 64)
	calendarID, cerr := strconv.ParseInt(c.QueryParam("calendar"), 10, 64)
	if perr != nil || cerr != nil || productID <= 0 || calendarID <= 0 {
		return 0, 0, "", nil, false, notBookable(c)
	}
	return productID, calendarID, tz, loc, true, nil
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
	days, ok, err := h.availability(c, store.AvailabilityQuery{
		ProductID: productID, CalendarID: calendarID,
		From: day.UTC(), To: day.AddDate(0, 0, 1).UTC(),
		Display: loc, Now: now,
	})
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
	slots := []booking.Slot{}
	for _, d := range days {
		if d.Date == date {
			slots = append(slots, d.Slots...)
		}
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, map[string]any{
		"date": date, "tz": tz, "slots": slots, "price": quote, "currency": currency,
	})
}
