package handlers

import (
	"net/http"

	"folio/internal/models"
	"folio/internal/services"

	"github.com/labstack/echo/v4"
)

// Staff profiles live on ProductsHandler: a profile's calendar and active flag
// decide which products are bookable with whom, so a change pushes those
// products to commerce through the same syncer as product saves.

// staffSaved writes the response for a stored staff profile: a 502 carrying
// the saved profile when the commerce push failed, like productSaved.
func staffSaved(c echo.Context, status int, s *models.Staff, warning string, syncErr *services.SyncError) error {
	type resp struct {
		*models.Staff
		RebuildWarning string `json:"rebuild_warning,omitempty"`
	}
	body := resp{Staff: s, RebuildWarning: warning}
	if syncErr != nil {
		return c.JSON(http.StatusBadGateway, struct {
			Error string `json:"error"`
			Staff resp   `json:"staff"`
		}{syncFailedMessage(syncErr.Err), body})
	}
	return c.JSON(status, body)
}

// respondStaffError answers a staff service error; staff_in_use keeps its code.
func respondStaffError(c echo.Context, err error, fallback string) error {
	if se, ok := services.AsError(err); ok && se.Code == services.StaffInUseCode {
		return c.JSON(se.Status, map[string]string{"error": se.Message, "code": se.Code})
	}
	return respondServiceError(c, err, fallback)
}

// ListStaff — GET /admin/staff
func (h *ProductsHandler) ListStaff(c echo.Context) error {
	items, err := h.core.ListStaff(c.Request().Context())
	if err != nil {
		return respondServiceError(c, err, "failed to load staff")
	}
	return c.JSON(http.StatusOK, items)
}

// GetStaff — GET /admin/staff/:id
func (h *ProductsHandler) GetStaff(c echo.Context) error {
	id, ok := parseID(c, "staff")
	if !ok {
		return nil
	}
	s, err := h.core.GetStaff(c.Request().Context(), id)
	if err != nil {
		return respondServiceError(c, err, "failed to load staff")
	}
	return c.JSON(http.StatusOK, s)
}

// CreateStaff — POST /admin/staff
func (h *ProductsHandler) CreateStaff(c echo.Context) error {
	var s models.Staff
	if err := c.Bind(&s); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}
	created, _, err := h.core.CreateStaff(adminContext(c), s)
	syncErr, err := catalogSyncError(err)
	if err != nil {
		return respondStaffError(c, err, "failed to create staff")
	}
	warning := h.rebuildAndWait()
	return staffSaved(c, http.StatusCreated, created, warning, syncErr)
}

// UpdateStaff — PUT /admin/staff/:id
func (h *ProductsHandler) UpdateStaff(c echo.Context) error {
	id, ok := parseID(c, "staff")
	if !ok {
		return nil
	}
	ctx := adminContext(c)
	if _, err := h.core.GetStaff(ctx, id); err != nil {
		return respondServiceError(c, err, "failed to load staff")
	}
	var s models.Staff
	if err := c.Bind(&s); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}
	s.ID = id
	updated, _, err := h.core.UpdateStaff(ctx, s)
	syncErr, err := catalogSyncError(err)
	if err != nil {
		return respondStaffError(c, err, "failed to update staff")
	}
	warning := h.rebuildAndWait()
	return staffSaved(c, http.StatusOK, updated, warning, syncErr)
}

// DeleteStaff — DELETE /admin/staff/:id
func (h *ProductsHandler) DeleteStaff(c echo.Context) error {
	id, ok := parseID(c, "staff")
	if !ok {
		return nil
	}
	_, err := h.core.DeleteStaff(adminContext(c), id)
	syncErr, err := catalogSyncError(err)
	if err != nil {
		return respondStaffError(c, err, "failed to delete staff")
	}
	warning := h.rebuildAndWait()
	if syncErr != nil {
		return respondError(c, http.StatusBadGateway, deleteSyncFailedMessage(syncErr.Err))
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
