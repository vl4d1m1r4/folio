package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"folio-commerce/internal/booking"
	"folio-commerce/internal/store"

	"github.com/labstack/echo/v4"
)

// registerAdminAppointments adds the admin appointment list and actions and
// the admin availability (no min notice or max advance).
func registerAdminAppointments(g *echo.Group, h adminHandler) {
	g.GET("/admin/booking/appointments", h.listAppointments)
	g.POST("/admin/booking/appointments", h.createAppointment)
	g.GET("/admin/booking/appointments/:id", h.getAppointment)
	g.POST("/admin/booking/appointments/:id/move", h.moveAppointment)
	g.POST("/admin/booking/appointments/:id/cancel", h.cancelAppointment)
	g.POST("/admin/booking/appointments/:id/complete", h.completeAppointment)
	g.PUT("/admin/booking/appointments/:id/note", h.setAppointmentNote)
	g.POST("/admin/booking/appointments/:id/review/clear", h.clearAppointmentReview)
	g.GET("/admin/booking/availability", h.adminAvailability)
}

// queryID parses an optional positive id query parameter (0 when absent).
func queryID(c echo.Context, name string) (int64, bool) {
	raw := c.QueryParam(name)
	if raw == "" {
		return 0, true
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	return id, err == nil && id > 0
}

// listAppointments — GET /internal/admin/booking/appointments?from=&to=
// &product_id=&calendar_id=&status=&review=1&sort=start_asc|start_desc&page=&limit=
// from and to are local dates in the display zone, inclusive.
func (h adminHandler) listAppointments(c echo.Context) error {
	productID, ok1 := queryID(c, "product_id")
	calendarID, ok2 := queryID(c, "calendar_id")
	if !ok1 || !ok2 {
		return respondError(c, http.StatusBadRequest, "invalid id", "invalid_id")
	}
	review := c.QueryParam("review")
	page := queryInt(c, "page", 1)
	limit := min(queryInt(c, "limit", defaultPageSize), maxPageSize)
	items, total, err := h.st.ListAppointments(c.Request().Context(), store.AppointmentFilter{
		From: c.QueryParam("from"), To: c.QueryParam("to"), ProductID: productID, CalendarID: calendarID,
		Status: c.QueryParam("status"), Review: review == "1" || review == "true",
		Sort: c.QueryParam("sort"), Page: page, Limit: limit,
	})
	var fe *store.FieldError
	if errors.As(err, &fe) {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "invalid " + fe.Field, "code": "invalid_filter", "field": fe.Field})
	}
	if err != nil {
		return internalError(c, "failed to list appointments", err)
	}
	return c.JSON(http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "limit": limit})
}

// appointmentError answers the error of an appointment read or action.
func appointmentError(c echo.Context, err error, msg string) error {
	var te *store.AppointmentTransitionError
	var taken *store.SlotTakenError
	var fe *store.FieldError
	switch {
	case errors.Is(err, store.ErrNotFound):
		return respondError(c, http.StatusNotFound, "appointment not found", "not_found")
	case errors.As(err, &te):
		return respondError(c, http.StatusConflict, te.Error(), "invalid_transition")
	case errors.As(err, &taken):
		return respondError(c, http.StatusConflict, "this time is not free", "slot_taken")
	case errors.Is(err, store.ErrNotBookable):
		return respondError(c, http.StatusUnprocessableEntity,
			"this time is not open for the service on this calendar", "not_bookable")
	case errors.As(err, &fe):
		return invalidField(c, fe.Field, "invalid "+fe.Field)
	}
	return internalError(c, msg, err)
}

// appointmentID reads :id; ok is false once a response is written.
func appointmentID(c echo.Context) (int64, bool, error) {
	id, ok := pathID(c, "id")
	if !ok {
		return 0, false, respondError(c, http.StatusBadRequest, "invalid appointment id", "invalid_id")
	}
	return id, true, nil
}

// getAppointment — GET /internal/admin/booking/appointments/:id
func (h adminHandler) getAppointment(c echo.Context) error {
	id, ok, err := appointmentID(c)
	if !ok {
		return err
	}
	a, err := h.st.GetAppointment(c.Request().Context(), id)
	if err != nil {
		return appointmentError(c, err, "failed to load the appointment")
	}
	return c.JSON(http.StatusOK, a)
}

// createAppointment — POST /internal/admin/booking/appointments {"product_id",
// "calendar_id","start_utc","customer_name","customer_email","customer_phone",
// "note","order_id"} books a free start as confirmed (source "admin").
func (h adminHandler) createAppointment(c echo.Context) error {
	var body struct {
		ProductID     int64  `json:"product_id"`
		CalendarID    int64  `json:"calendar_id"`
		Start         string `json:"start_utc"`
		CustomerName  string `json:"customer_name"`
		CustomerEmail string `json:"customer_email"`
		CustomerPhone string `json:"customer_phone"`
		Note          string `json:"note"`
		OrderID       *int64 `json:"order_id"`
	}
	if err := c.Bind(&body); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON", "invalid_json")
	}
	name := strings.TrimSpace(body.CustomerName)
	email := strings.TrimSpace(body.CustomerEmail)
	phone := strings.TrimSpace(body.CustomerPhone)
	note := strings.TrimSpace(body.Note)
	start, perr := time.Parse(time.RFC3339, body.Start)
	short := func(v string) bool { return utf8.RuneCountInString(v) <= maxShortField }
	switch {
	case perr != nil:
		return invalidField(c, "start_utc", "start_utc must be an RFC 3339 time")
	case name == "" || !short(name):
		return invalidField(c, "customer_name", "customer_name is required")
	case email != "" && (!emailRe.MatchString(email) || !short(email)):
		return invalidField(c, "customer_email", "customer_email is not a valid address")
	case !short(phone):
		return invalidField(c, "customer_phone", "customer_phone is too long")
	case utf8.RuneCountInString(note) > maxInternalNote:
		return invalidField(c, "note", "note is too long")
	}
	a, err := h.st.CreateAppointment(c.Request().Context(), store.NewAppointment{
		ProductID: body.ProductID, CalendarID: body.CalendarID, Start: start,
		CustomerName: name, CustomerEmail: email, CustomerPhone: phone, Note: note, OrderID: body.OrderID,
	}, clock(h.cfg))
	if err != nil {
		return appointmentError(c, err, "failed to create the appointment")
	}
	return c.JSON(http.StatusCreated, a)
}

// moveAppointment — POST /internal/admin/booking/appointments/:id/move
// {"start_utc"}: same calendar and product; 409 slot_taken when another
// appointment is in the way, 422 not_bookable when the time is not open.
func (h adminHandler) moveAppointment(c echo.Context) error {
	id, ok, err := appointmentID(c)
	if !ok {
		return err
	}
	var body struct {
		Start string `json:"start_utc"`
	}
	if err := c.Bind(&body); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON", "invalid_json")
	}
	start, perr := time.Parse(time.RFC3339, body.Start)
	if perr != nil {
		return invalidField(c, "start_utc", "start_utc must be an RFC 3339 time")
	}
	a, err := h.st.MoveAppointment(c.Request().Context(), id, start, clock(h.cfg))
	if err != nil {
		return appointmentError(c, err, "failed to move the appointment")
	}
	return c.JSON(http.StatusOK, a)
}

// bindNote reads {"note"} trimmed and checked; ok is false once a response
// is written.
func bindNote(c echo.Context) (string, bool, error) {
	var body struct {
		Note string `json:"note"`
	}
	if err := c.Bind(&body); err != nil {
		return "", false, respondError(c, http.StatusBadRequest, "invalid JSON", "invalid_json")
	}
	note := strings.TrimSpace(body.Note)
	if utf8.RuneCountInString(note) > maxInternalNote {
		return "", false, invalidField(c, "note", "note is too long")
	}
	return note, true, nil
}

// cancelAppointment — POST /internal/admin/booking/appointments/:id/cancel
// {"note"}; the order is left as it is.
func (h adminHandler) cancelAppointment(c echo.Context) error {
	id, ok, err := appointmentID(c)
	if !ok {
		return err
	}
	note, ok, err := bindNote(c)
	if !ok {
		return err
	}
	a, err := h.st.CancelAppointment(c.Request().Context(), id, note, clock(h.cfg))
	if err != nil {
		return appointmentError(c, err, "failed to cancel the appointment")
	}
	return c.JSON(http.StatusOK, a)
}

// completeAppointment — POST /internal/admin/booking/appointments/:id/complete
func (h adminHandler) completeAppointment(c echo.Context) error {
	id, ok, err := appointmentID(c)
	if !ok {
		return err
	}
	a, err := h.st.CompleteAppointment(c.Request().Context(), id, clock(h.cfg))
	if err != nil {
		return appointmentError(c, err, "failed to complete the appointment")
	}
	return c.JSON(http.StatusOK, a)
}

// setAppointmentNote — PUT /internal/admin/booking/appointments/:id/note {"note"}
func (h adminHandler) setAppointmentNote(c echo.Context) error {
	id, ok, err := appointmentID(c)
	if !ok {
		return err
	}
	note, ok, err := bindNote(c)
	if !ok {
		return err
	}
	a, err := h.st.SetAppointmentNote(c.Request().Context(), id, note, clock(h.cfg))
	if err != nil {
		return appointmentError(c, err, "failed to save the note")
	}
	return c.JSON(http.StatusOK, a)
}

// clearAppointmentReview — POST /internal/admin/booking/appointments/:id/review/clear
func (h adminHandler) clearAppointmentReview(c echo.Context) error {
	id, ok, err := appointmentID(c)
	if !ok {
		return err
	}
	a, err := h.st.ClearReview(c.Request().Context(), id, clock(h.cfg))
	if err != nil {
		return appointmentError(c, err, "failed to clear the review")
	}
	return c.JSON(http.StatusOK, a)
}

// adminAvailability — GET /internal/admin/booking/availability?product=
// &calendar=&date=2026-12-16&tz=&exclude= → the date's booking.Day under the
// admin policy (no min notice, no max advance; never the past), leaving
// appointment exclude out of the busy time (a move). A missing tz is the
// display zone setting. Inactive calendar links are bookable for the admin.
func (h adminHandler) adminAvailability(c echo.Context) error {
	bh := bookingHandler{h.st, h.cfg}
	productID, calendarID, _, loc, ok, err := bh.bookingParams(c)
	if !ok {
		return err
	}
	exclude, ok := queryID(c, "exclude")
	if !ok {
		return respondError(c, http.StatusBadRequest, "invalid appointment id", "invalid_id")
	}
	date := c.QueryParam("date")
	day, ok := parseLocal("2006-01-02", date, loc)
	if !ok {
		return respondError(c, http.StatusUnprocessableEntity, "date must be YYYY-MM-DD", "invalid_date")
	}
	days, ok, err := bh.availability(c, store.AvailabilityQuery{
		ProductID: productID, CalendarID: calendarID,
		From: day.UTC(), To: day.AddDate(0, 0, 1).UTC(), Display: loc, Now: clock(h.cfg),
		Admin: true, ExcludeAppointmentID: exclude,
	})
	if !ok {
		return err
	}
	out := booking.Day{Date: date, Slots: []booking.Slot{}}
	for _, d := range days {
		if d.Date == date {
			out.Slots = append(out.Slots, d.Slots...)
		}
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, out)
}
