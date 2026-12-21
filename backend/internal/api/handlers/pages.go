package handlers

import (
	"net/http"
	"strconv"

	"folio/internal/config"
	"folio/internal/models"
	"folio/internal/services"

	"github.com/labstack/echo/v4"
)

// PagesHandler handles admin CRUD and public read for custom pages.
type PagesHandler struct {
	repo *models.Repository
	core *services.Core
}

// NewPagesHandler creates a new PagesHandler with its own service core;
// main.go replaces it with the shared one through SetCore.
func NewPagesHandler(repo *models.Repository, cfg *config.Config) *PagesHandler {
	return &PagesHandler{repo: repo, core: newDefaultCore(repo, "")}
}

// SetCore makes the handler use the shared service core.
func (h *PagesHandler) SetCore(core *services.Core) { h.core = core }

// ── Admin ─────────────────────────────────────────────────────────────────────

// ListPages — GET /api/v1/admin/pages
func (h *PagesHandler) ListPages(c echo.Context) error {
	limit, offset, page := paginationParams(c)
	items, total, err := h.core.ListPages(c.Request().Context(), limit, offset)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load pages")
	}
	if items == nil {
		items = []models.Page{}
	}
	return c.JSON(http.StatusOK, models.PaginatedPages{
		Items: items, Total: total, Page: page, Limit: limit,
	})
}

// GetPage — GET /api/v1/admin/pages/:id
func (h *PagesHandler) GetPage(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return respondError(c, http.StatusBadRequest, "invalid page id")
	}
	p, err := h.core.GetPage(c.Request().Context(), id)
	if err != nil {
		return respondServiceError(c, err, "failed to load page")
	}
	return c.JSON(http.StatusOK, p)
}

// CreatePage — POST /api/v1/admin/pages
func (h *PagesHandler) CreatePage(c echo.Context) error {
	var p models.Page
	if err := c.Bind(&p); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}
	created, res, err := h.core.CreatePage(adminContext(c), p)
	if err != nil {
		return respondServiceError(c, err, "failed to create page")
	}
	waitForRebuild(res)
	return c.JSON(http.StatusCreated, created)
}

// UpdatePage — PUT /api/v1/admin/pages/:id
func (h *PagesHandler) UpdatePage(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return respondError(c, http.StatusBadRequest, "invalid page id")
	}
	if _, err := h.core.GetPage(c.Request().Context(), id); err != nil {
		return respondServiceError(c, err, "failed to load page")
	}

	var p models.Page
	if err := c.Bind(&p); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}
	p.ID = id

	updated, res, err := h.core.UpdatePage(adminContext(c), p, p.UpdatedAt.UTC().Format("2006-01-02 15:04:05"))
	if err != nil {
		return respondServiceError(c, err, "failed to update page")
	}
	waitForRebuild(res)
	return c.JSON(http.StatusOK, updated)
}

// DeletePage — DELETE /api/v1/admin/pages/:id
func (h *PagesHandler) DeletePage(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return respondError(c, http.StatusBadRequest, "invalid page id")
	}
	// The service rebuilds so the deleted page leaves the static output.
	res, err := h.core.DeletePage(adminContext(c), id)
	if err != nil {
		return respondServiceError(c, err, "failed to delete page")
	}
	waitForRebuild(res)
	return c.NoContent(http.StatusNoContent)
}

// ── Public ────────────────────────────────────────────────────────────────────

// ListPublicPages — GET /api/v1/pages?lang=en
func (h *PagesHandler) ListPublicPages(c echo.Context) error {
	lang := c.QueryParam("lang")
	if lang == "" {
		lang = "en"
	}
	pages, err := h.repo.ListPublishedPages(c.Request().Context(), lang)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load pages")
	}
	if pages == nil {
		pages = []models.PublicPage{}
	}
	return c.JSON(http.StatusOK, pages)
}

// GetPublicPage — GET /api/v1/pages/:slug?lang=en
func (h *PagesHandler) GetPublicPage(c echo.Context) error {
	slug := c.Param("slug")
	lang := c.QueryParam("lang")
	if lang == "" {
		lang = "en"
	}
	p, err := h.repo.GetPublishedPageBySlug(c.Request().Context(), slug, lang)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load page")
	}
	if p == nil {
		return respondError(c, http.StatusNotFound, "not found")
	}
	return c.JSON(http.StatusOK, p)
}
