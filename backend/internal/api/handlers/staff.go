package handlers

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"folio/internal/models"

	"github.com/labstack/echo/v4"
)

// Staff profiles live on ProductsHandler: a profile's calendar and active flag
// decide which products are bookable with whom, so a change pushes those
// products to commerce through the same syncer as product saves.

// validateStaff checks a staff payload; the error text is user-facing.
func validateStaff(s models.Staff, defaultLang string) error {
	if s.CalendarID <= 0 {
		return validationError("calendar_id is required")
	}
	hasName := false
	for _, t := range s.Translations {
		if t.LangCode == "" {
			return validationError("every translation needs a lang_code")
		}
		if t.LangCode == defaultLang && strings.TrimSpace(t.Name) != "" {
			hasName = true
		}
	}
	if !hasName {
		return validationError("a name in the default language (" + defaultLang + ") is required")
	}
	return nil
}

func trimStaff(s *models.Staff) {
	s.Image = strings.TrimSpace(s.Image)
	for i := range s.Translations {
		s.Translations[i].Name = strings.TrimSpace(s.Translations[i].Name)
		s.Translations[i].Description = strings.TrimSpace(s.Translations[i].Description)
	}
	if s.Translations == nil {
		s.Translations = []models.StaffTranslation{}
	}
}

// syncCalendarProducts pushes every product bookable with any of the given
// calendars, once each. It keeps going after a failure and returns the first.
func (h *ProductsHandler) syncCalendarProducts(ctx context.Context, calendarIDs ...int64) error {
	if h.syncer == nil {
		return nil
	}
	seen := map[int64]bool{}
	var first error
	for _, cal := range calendarIDs {
		ids, err := h.repo.ProductIDsUsingCalendar(ctx, cal)
		if err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		for _, id := range ids {
			if seen[id] {
				continue
			}
			seen[id] = true
			if err := h.syncProduct(ctx, id); err != nil && first == nil {
				first = err
			}
		}
	}
	return first
}

// staffSaved writes the response for a stored staff profile: a 502 carrying
// the saved profile when the commerce push failed, like productSaved.
func staffSaved(c echo.Context, status int, s *models.Staff, warning string, syncErr error) error {
	type resp struct {
		*models.Staff
		RebuildWarning string `json:"rebuild_warning,omitempty"`
	}
	body := resp{Staff: s, RebuildWarning: warning}
	if syncErr != nil {
		return c.JSON(http.StatusBadGateway, struct {
			Error string `json:"error"`
			Staff resp   `json:"staff"`
		}{syncFailedMessage(syncErr), body})
	}
	return c.JSON(status, body)
}

const duplicateStaffMessage = "this calendar already has a staff profile"

// ListStaff — GET /admin/staff
func (h *ProductsHandler) ListStaff(c echo.Context) error {
	items, err := h.repo.ListStaff(c.Request().Context())
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load staff")
	}
	return c.JSON(http.StatusOK, items)
}

// GetStaff — GET /admin/staff/:id
func (h *ProductsHandler) GetStaff(c echo.Context) error {
	id, ok := parseID(c, "staff")
	if !ok {
		return nil
	}
	s, err := h.repo.GetStaff(c.Request().Context(), id)
	if errors.Is(err, models.ErrNotFound) {
		return respondError(c, http.StatusNotFound, "staff not found")
	}
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load staff")
	}
	return c.JSON(http.StatusOK, s)
}

// CreateStaff — POST /admin/staff
func (h *ProductsHandler) CreateStaff(c echo.Context) error {
	var s models.Staff
	if err := c.Bind(&s); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}
	trimStaff(&s)
	ctx := c.Request().Context()
	_, def := h.languages(ctx)
	if err := validateStaff(s, def); err != nil {
		return respondError(c, http.StatusUnprocessableEntity, err.Error())
	}
	id, err := h.repo.CreateStaff(ctx, s)
	if errors.Is(err, models.ErrDuplicate) {
		return respondError(c, http.StatusConflict, duplicateStaffMessage)
	}
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to create staff")
	}
	created, err := h.repo.GetStaff(ctx, id)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load staff")
	}
	syncErr := h.syncCalendarProducts(ctx, created.CalendarID)
	warning := h.rebuildAndWait()
	return staffSaved(c, http.StatusCreated, created, warning, syncErr)
}

// UpdateStaff — PUT /admin/staff/:id
func (h *ProductsHandler) UpdateStaff(c echo.Context) error {
	id, ok := parseID(c, "staff")
	if !ok {
		return nil
	}
	ctx := c.Request().Context()
	existing, err := h.repo.GetStaff(ctx, id)
	if errors.Is(err, models.ErrNotFound) {
		return respondError(c, http.StatusNotFound, "staff not found")
	}
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load staff")
	}
	var s models.Staff
	if err := c.Bind(&s); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}
	s.ID = id
	trimStaff(&s)
	_, def := h.languages(ctx)
	if err := validateStaff(s, def); err != nil {
		return respondError(c, http.StatusUnprocessableEntity, err.Error())
	}
	// Moving the profile off its calendar leaves that calendar without a
	// public face, which a person-step product may not offer (as on delete).
	if s.CalendarID != existing.CalendarID {
		inUse, err := h.repo.CalendarInPersonStepUse(ctx, existing.CalendarID)
		if err != nil {
			return respondError(c, http.StatusInternalServerError, "failed to update staff")
		}
		if inUse {
			return staffInUse(c)
		}
	}
	if err := h.repo.UpdateStaff(ctx, s); err != nil {
		switch {
		case errors.Is(err, models.ErrDuplicate):
			return respondError(c, http.StatusConflict, duplicateStaffMessage)
		case errors.Is(err, models.ErrNotFound):
			return respondError(c, http.StatusNotFound, "staff not found")
		}
		return respondError(c, http.StatusInternalServerError, "failed to update staff")
	}
	updated, err := h.repo.GetStaff(ctx, id)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load staff")
	}
	var syncErr error
	if existing.Active != updated.Active || existing.CalendarID != updated.CalendarID {
		syncErr = h.syncCalendarProducts(ctx, existing.CalendarID, updated.CalendarID)
	}
	warning := h.rebuildAndWait()
	return staffSaved(c, http.StatusOK, updated, warning, syncErr)
}

// staffInUse answers 409 staff_in_use: the profile's calendar is offered by
// a product that asks the customer to choose a person.
func staffInUse(c echo.Context) error {
	return c.JSON(http.StatusConflict, map[string]string{
		"error": "this person is offered by a product that asks the customer to choose a person; remove the calendar from that product first",
		"code":  "staff_in_use",
	})
}

// DeleteStaff — DELETE /admin/staff/:id
func (h *ProductsHandler) DeleteStaff(c echo.Context) error {
	id, ok := parseID(c, "staff")
	if !ok {
		return nil
	}
	ctx := c.Request().Context()
	existing, err := h.repo.GetStaff(ctx, id)
	if errors.Is(err, models.ErrNotFound) {
		return respondError(c, http.StatusNotFound, "staff not found")
	}
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load staff")
	}
	inUse, err := h.repo.CalendarInPersonStepUse(ctx, existing.CalendarID)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to delete staff")
	}
	if inUse {
		return staffInUse(c)
	}
	if err := h.repo.DeleteStaff(ctx, id); err != nil {
		if errors.Is(err, models.ErrNotFound) {
			return respondError(c, http.StatusNotFound, "staff not found")
		}
		return respondError(c, http.StatusInternalServerError, "failed to delete staff")
	}
	syncErr := h.syncCalendarProducts(ctx, existing.CalendarID)
	warning := h.rebuildAndWait()
	if syncErr != nil {
		return respondError(c, http.StatusBadGateway, deleteSyncFailedMessage(syncErr))
	}
	if warning != "" {
		return c.JSON(http.StatusOK, map[string]string{"rebuild_warning": warning})
	}
	return c.NoContent(http.StatusNoContent)
}

// PublicListStaff — GET /staff?lang=: the active staff profiles, public
// fields only; [] while the catalog is off.
func (h *ProductsHandler) PublicListStaff(c echo.Context) error {
	ctx := c.Request().Context()
	if !h.loadShop(ctx).CatalogEnabled {
		return c.JSON(http.StatusOK, []models.PublicStaff{})
	}
	// Same default language as the public product endpoints, so a staff
	// name falls back the same way here and in a product's booking.people.
	items, err := h.repo.ListPublicStaff(ctx, h.langParam(c), h.cfg.DefaultLanguage().Code)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load staff")
	}
	return c.JSON(http.StatusOK, items)
}
