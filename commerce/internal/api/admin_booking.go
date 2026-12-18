package api

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"folio-commerce/internal/booking"
	"folio-commerce/internal/store"

	"github.com/labstack/echo/v4"
)

// maxRules caps one calendar's rule list.
const maxRules = 500

func registerAdminBooking(g *echo.Group, h adminHandler) {
	g.GET("/admin/booking/calendars", h.listCalendars)
	g.POST("/admin/booking/calendars", h.createCalendar)
	g.PUT("/admin/booking/calendars/:id", h.updateCalendar)
	g.DELETE("/admin/booking/calendars/:id", h.deleteCalendar)
	g.GET("/admin/booking/calendars/:id/rules", h.getRules)
	g.PUT("/admin/booking/calendars/:id/rules", h.putRules)
	g.GET("/admin/booking/settings", h.getBookingSettings)
	g.PUT("/admin/booking/settings", h.putBookingSettings)
}

// listCalendars — GET /internal/admin/booking/calendars
func (h adminHandler) listCalendars(c echo.Context) error {
	cals, err := h.st.ListCalendars(c.Request().Context())
	if err != nil {
		return internalError(c, "failed to load calendars", err)
	}
	return c.JSON(http.StatusOK, cals)
}

type calendarBody struct {
	Name     string `json:"name"`
	TimeZone string `json:"time_zone"`
}

// bindCalendar reads and checks a calendar body; ok is false once a response
// has been written.
func bindCalendar(c echo.Context) (b calendarBody, ok bool, err error) {
	if err := c.Bind(&b); err != nil {
		return b, false, respondError(c, http.StatusBadRequest, "invalid JSON", "invalid_json")
	}
	b.Name = strings.TrimSpace(b.Name)
	if b.Name == "" || utf8.RuneCountInString(b.Name) > maxShortField {
		return b, false, invalidField(c, "name", "name is required")
	}
	return b, true, nil
}

// calendarError answers a store error of a calendar write.
func calendarError(c echo.Context, err error) error {
	switch {
	case errors.Is(err, store.ErrInvalidTimeZone):
		return invalidField(c, "time_zone", "unknown time zone")
	case errors.Is(err, store.ErrNotFound):
		return respondError(c, http.StatusNotFound, "calendar not found", "not_found")
	case errors.Is(err, store.ErrCalendarInUse):
		return respondError(c, http.StatusConflict, "the calendar has appointments", "calendar_in_use")
	}
	return internalError(c, "failed to save the calendar", err)
}

// createCalendar — POST /internal/admin/booking/calendars {"name","time_zone"}
func (h adminHandler) createCalendar(c echo.Context) error {
	b, ok, err := bindCalendar(c)
	if !ok {
		return err
	}
	cal, err := h.st.CreateCalendar(c.Request().Context(), b.Name, b.TimeZone)
	if err != nil {
		return calendarError(c, err)
	}
	return c.JSON(http.StatusCreated, cal)
}

// updateCalendar — PUT /internal/admin/booking/calendars/:id {"name","time_zone"}
// → the calendar plus "flagged": appointment ids a zone change left outside
// open time.
func (h adminHandler) updateCalendar(c echo.Context) error {
	id, ok := pathID(c, "id")
	if !ok {
		return respondError(c, http.StatusBadRequest, "invalid calendar id", "invalid_id")
	}
	b, ok, err := bindCalendar(c)
	if !ok {
		return err
	}
	cal, flagged, err := h.st.UpdateCalendar(c.Request().Context(), id, b.Name, b.TimeZone, clock(h.cfg))
	if err != nil {
		return calendarError(c, err)
	}
	return c.JSON(http.StatusOK, struct {
		store.Calendar
		Flagged []int64 `json:"flagged"`
	}{cal, flagged})
}

// deleteCalendar — DELETE /internal/admin/booking/calendars/:id; 409
// calendar_in_use while appointments reference it.
func (h adminHandler) deleteCalendar(c echo.Context) error {
	id, ok := pathID(c, "id")
	if !ok {
		return respondError(c, http.StatusBadRequest, "invalid calendar id", "invalid_id")
	}
	if err := h.st.DeleteCalendar(c.Request().Context(), id); err != nil {
		return calendarError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

// getRules — GET /internal/admin/booking/calendars/:id/rules → {"rules": [...]}
func (h adminHandler) getRules(c echo.Context) error {
	id, ok := pathID(c, "id")
	if !ok {
		return respondError(c, http.StatusBadRequest, "invalid calendar id", "invalid_id")
	}
	rules, err := h.st.CalendarRules(c.Request().Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return respondError(c, http.StatusNotFound, "calendar not found", "not_found")
	}
	if err != nil {
		return internalError(c, "failed to load rules", err)
	}
	return c.JSON(http.StatusOK, map[string]any{"rules": rules})
}

// ruleIn is a submitted rule. Its Priority shadows the embedded one so a rule
// without "priority" gets the default 10 while an explicit 0 is kept.
type ruleIn struct {
	booking.Rule
	Priority *int `json:"priority"`
}

const defaultRulePriority = 10

// putRules — PUT /internal/admin/booking/calendars/:id/rules {"rules": [...]}
// → {"rules": [...], "flagged": [appointment ids now outside open time]}.
// Ids and positions in the body are ignored: the list order is the order.
func (h adminHandler) putRules(c echo.Context) error {
	id, ok := pathID(c, "id")
	if !ok {
		return respondError(c, http.StatusBadRequest, "invalid calendar id", "invalid_id")
	}
	var body struct {
		Rules []ruleIn `json:"rules"`
	}
	if err := c.Bind(&body); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON", "invalid_json")
	}
	if len(body.Rules) > maxRules {
		return invalidField(c, "rules", "too many rules")
	}
	rules := make([]booking.Rule, len(body.Rules))
	for i, in := range body.Rules {
		r := in.Rule
		r.ID, r.Position = 0, i
		r.Title = strings.TrimSpace(r.Title)
		r.Priority = defaultRulePriority
		if in.Priority != nil {
			r.Priority = *in.Priority
		}
		rules[i] = r
	}
	ctx := c.Request().Context()
	flagged, err := h.st.ReplaceRules(ctx, id, rules, clock(h.cfg))
	var re *store.RuleError
	switch {
	case errors.As(err, &re):
		return c.JSON(http.StatusUnprocessableEntity, map[string]any{
			"error": re.Error(), "code": "invalid_rule", "index": re.Index, "field": re.Field})
	case errors.Is(err, store.ErrNotFound):
		return respondError(c, http.StatusNotFound, "calendar not found", "not_found")
	case err != nil:
		return internalError(c, "failed to save rules", err)
	}
	saved, err := h.st.CalendarRules(ctx, id)
	if err != nil {
		return internalError(c, "failed to load rules", err)
	}
	return c.JSON(http.StatusOK, map[string]any{"rules": saved, "flagged": flagged})
}

// getBookingSettings — GET /internal/admin/booking/settings
func (h adminHandler) getBookingSettings(c echo.Context) error {
	b, err := h.st.BookingSettings(c.Request().Context())
	if err != nil {
		return internalError(c, "failed to load booking settings", err)
	}
	return c.JSON(http.StatusOK, b)
}

// putBookingSettings — PUT /internal/admin/booking/settings; a missing key
// keeps its current value.
func (h adminHandler) putBookingSettings(c echo.Context) error {
	ctx := c.Request().Context()
	b, err := h.st.BookingSettings(ctx)
	if err != nil {
		return internalError(c, "failed to load booking settings", err)
	}
	if err := c.Bind(&b); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON", "invalid_json")
	}
	out, err := h.st.UpdateBookingSettings(ctx, b)
	var fe *store.FieldError
	if errors.As(err, &fe) {
		return invalidField(c, fe.Field, "invalid "+fe.Field)
	}
	if err != nil {
		return internalError(c, "failed to save booking settings", err)
	}
	return c.JSON(http.StatusOK, out)
}
