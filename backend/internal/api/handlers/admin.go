package handlers

import (
	"context"
	"encoding/json"
	"image"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"folio/internal/actor"
	"folio/internal/blocks"
	"folio/internal/builds"
	"folio/internal/config"
	"folio/internal/media"
	"folio/internal/models"
	"folio/internal/services"

	"github.com/labstack/echo/v4"
)

// AdminHandler handles all admin CRUD operations.
type AdminHandler struct {
	repo      *models.Repository
	cfg       *config.Config
	uploadDir string
	// optimize converts the main upload and webp encodes thumbnails (cwebp
	// in production). The handler's default core calls through them, so
	// tests can swap them; a shared core (SetCore) uses its own.
	optimize imageOptimizer
	webp     media.WebPEncoder
	core     *services.Core
}

// imageOptimizer and storageQuota are the service types, under the names
// the handler tests use.
type (
	imageOptimizer = services.ImageOptimizer
	storageQuota   = services.StorageQuota
)

// newStorageQuota is services.NewStorageQuota, for the handler tests.
func newStorageQuota(limitBytes int64, files []string, uploadDir string) *storageQuota {
	return services.NewStorageQuota(limitBytes, files, uploadDir)
}

// SetStorageQuota enables the storage limit for media uploads on the
// handler's current core.
func (h *AdminHandler) SetStorageQuota(q *storageQuota) { h.core.SetStorageQuota(q) }

// NewAdminHandler creates a new AdminHandler.
func NewAdminHandler(repo *models.Repository, cfg *config.Config, uploadDir string) *AdminHandler {
	h := &AdminHandler{
		repo:      repo,
		cfg:       cfg,
		uploadDir: uploadDir,
		optimize:  services.OptimizeImageWithCWebP,
		webp:      media.CWebP,
	}
	h.core = services.NewCore(services.CoreConfig{
		Repo:      repo,
		Blocks:    blocks.Default(),
		Builds:    builds.Default(),
		UploadDir: uploadDir,
		MediaOptimize: func(data []byte, dstPath string, width, height int, resize bool) error {
			return h.optimize(data, dstPath, width, height, resize)
		},
		MediaWebP: func(img image.Image, dstPath string, quality int) error {
			return h.webp(img, dstPath, quality)
		},
	})
	return h
}

// SetCore makes the handler use the shared service core.
func (h *AdminHandler) SetCore(core *services.Core) { h.core = core }

// siteBuildScript is the path of site/build.sh: $SITE_BUILD_SCRIPT, or
// ../site/build.sh relative to backend/ in dev.
func siteBuildScript() string {
	if script := os.Getenv("SITE_BUILD_SCRIPT"); script != "" {
		return script
	}
	return filepath.Join("..", "site", "build.sh")
}

// SiteBuildScript exposes siteBuildScript to the server's startup wiring.
func SiteBuildScript() string { return siteBuildScript() }

var installDefaultBuilds sync.Once

// triggerSiteRebuild queues a site rebuild on the default build manager and
// returns a channel that carries any error when that build finishes. Builds
// are serialized (build.sh deletes leftover $SITE_DIST.tmp.* on start) and
// triggers during a running build coalesce into one follow-up build.
func triggerSiteRebuild() <-chan error {
	ensureDefaultBuilds()
	_, ch := builds.Default().Trigger("admin")
	return ch
}

// ensureDefaultBuilds installs the script build manager as the default once,
// unless main.go has already set one.
func ensureDefaultBuilds() {
	installDefaultBuilds.Do(func() {
		if builds.Default() == nil {
			builds.SetDefault(builds.NewManager(builds.ScriptRunner(siteBuildScript()), 50))
		}
	})
}

// newDefaultCore builds the service core a handler uses until main.go hands
// it the shared one. Its builds fall back to the default manager.
func newDefaultCore(repo *models.Repository, uploadDir string) *services.Core {
	return services.NewCore(services.CoreConfig{
		Repo:      repo,
		Blocks:    blocks.Default(),
		Builds:    builds.Default(),
		UploadDir: uploadDir,
	})
}

// adminContext is the request context marked as an admin session, for
// service calls.
func adminContext(c echo.Context) context.Context {
	ensureDefaultBuilds()
	return actor.With(c.Request().Context(), actor.Actor{Kind: actor.Admin})
}

// respondServiceError sends a service error with its status and message, and
// any other error as a 500 with fallback.
func respondServiceError(c echo.Context, err error, fallback string) error {
	if se, ok := services.AsError(err); ok {
		return respondError(c, se.Status, se.Error())
	}
	log.Printf("[services] %s: %v", fallback, err)
	return respondError(c, http.StatusInternalServerError, fallback)
}

const rebuildFailedWarning = "Site regeneration failed — check server logs."

// waitForRebuild waits up to 30 s for the write's site build and returns the
// rebuild_warning to send: non-empty only when the build finished and failed.
func waitForRebuild(res services.WriteResult) string {
	if err, done := res.WaitBuild(30 * time.Second); done && err != nil {
		return rebuildFailedWarning
	}
	return ""
}

func paginationParams(c echo.Context) (limit, offset, page int) {
	page, _ = strconv.Atoi(c.QueryParam("page"))
	limit, _ = strconv.Atoi(c.QueryParam("limit"))
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	offset = (page - 1) * limit
	return
}

// ── Articles ──────────────────────────────────────────────────────────────────

// ListArticles — GET /admin/articles
func (h *AdminHandler) ListArticles(c echo.Context) error {
	limit, offset, page := paginationParams(c)
	items, total, err := h.core.ListArticles(c.Request().Context(), limit, offset)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load articles")
	}
	if items == nil {
		items = []models.Article{}
	}
	return c.JSON(http.StatusOK, models.PaginatedArticles{
		Items: items, Total: total, Page: page, Limit: limit,
	})
}

// GetArticleByID — GET /admin/articles/:id
func (h *AdminHandler) GetArticleByID(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return respondError(c, http.StatusBadRequest, "invalid article id")
	}
	a, err := h.core.GetArticle(c.Request().Context(), id)
	if err != nil {
		return respondServiceError(c, err, "failed to load article")
	}
	return c.JSON(http.StatusOK, a)
}

// CreateArticle — POST /admin/articles
func (h *AdminHandler) CreateArticle(c echo.Context) error {
	var a models.Article
	if err := c.Bind(&a); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}
	created, res, err := h.core.CreateArticle(adminContext(c), a)
	if err != nil {
		return respondServiceError(c, err, "failed to create article")
	}

	type resp struct {
		models.Article
		RebuildWarning string `json:"rebuild_warning,omitempty"`
	}
	return c.JSON(http.StatusCreated, resp{Article: *created, RebuildWarning: waitForRebuild(res)})
}

// UpdateArticle — PUT /admin/articles/:id
func (h *AdminHandler) UpdateArticle(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return respondError(c, http.StatusBadRequest, "invalid article id")
	}
	if _, err := h.core.GetArticle(c.Request().Context(), id); err != nil {
		return respondServiceError(c, err, "failed to load article")
	}

	var a models.Article
	if err := c.Bind(&a); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}
	a.ID = id

	updated, res, err := h.core.UpdateArticle(adminContext(c), a, a.UpdatedAt.UTC().Format("2006-01-02 15:04:05"))
	if err != nil {
		return respondServiceError(c, err, "failed to update article")
	}

	type resp struct {
		*models.Article
		RebuildWarning string `json:"rebuild_warning,omitempty"`
	}
	return c.JSON(http.StatusOK, resp{Article: updated, RebuildWarning: waitForRebuild(res)})
}

// DeleteArticle — DELETE /admin/articles/:id
func (h *AdminHandler) DeleteArticle(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return respondError(c, http.StatusBadRequest, "invalid article id")
	}
	if _, err := h.core.DeleteArticle(adminContext(c), id); err != nil {
		return respondServiceError(c, err, "failed to delete article")
	}
	return c.NoContent(http.StatusNoContent)
}

// GetTags returns the configured tag list.
// GET /admin/tags
func (h *AdminHandler) GetTags(c echo.Context) error {
	// Prefer tags stored in the "site" setting (set via Settings page).
	all, err := h.repo.GetAllSettings(c.Request().Context())
	if err == nil {
		if raw, ok := all["site"]; ok && raw != "" {
			var site struct {
				Tags []string `json:"tags"`
			}
			if json.Unmarshal([]byte(raw), &site) == nil && len(site.Tags) > 0 {
				return c.JSON(http.StatusOK, site.Tags)
			}
		}
	}
	// Fall back to config.yaml
	return c.JSON(http.StatusOK, h.cfg.Tags)
}

// SetArticlePublished — PUT /admin/articles/:id/publish
// Changes only the publish date (null = draft). Used by the articles list
// toggle, which doesn't hold the full article.
func (h *AdminHandler) SetArticlePublished(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return respondError(c, http.StatusBadRequest, "invalid article id")
	}
	var req struct {
		PublishedAt *time.Time `json:"published_at"`
		UpdatedAt   time.Time  `json:"updated_at"`
	}
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}

	updated, res, err := h.core.SetArticlePublished(adminContext(c), id, req.PublishedAt,
		req.UpdatedAt.UTC().Format("2006-01-02 15:04:05"))
	if err != nil {
		return respondServiceError(c, err, "failed to update article")
	}

	type resp struct {
		*models.Article
		RebuildWarning string `json:"rebuild_warning,omitempty"`
	}
	return c.JSON(http.StatusOK, resp{Article: updated, RebuildWarning: waitForRebuild(res)})
}

// TriggerRebuild manually triggers a site rebuild.
// POST /admin/rebuild
func (h *AdminHandler) TriggerRebuild(c echo.Context) error {
	select {
	case err := <-triggerSiteRebuild():
		if err != nil {
			return respondError(c, http.StatusInternalServerError, err.Error())
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
	case <-time.After(60 * time.Second):
		return c.JSON(http.StatusAccepted, map[string]string{"status": "building"})
	}
}

// ── Media ─────────────────────────────────────────────────────────────────────

// ListMedia — GET /admin/media[?q=] (q: part of the original or stored file name)
func (h *AdminHandler) ListMedia(c echo.Context) error {
	limit, offset, page := paginationParams(c)
	items, total, err := h.core.ListMedia(adminContext(c), c.QueryParam("q"), limit, offset)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to list media")
	}
	if items == nil {
		items = []models.MediaFile{}
	}
	return c.JSON(http.StatusOK, models.PaginatedMediaFiles{
		Items: items, Total: total, Page: page, Limit: limit,
	})
}

// UploadMedia — POST /admin/media
func (h *AdminHandler) UploadMedia(c echo.Context) error {
	file, err := c.FormFile("file")
	if err != nil {
		return respondError(c, http.StatusBadRequest, "file is required")
	}
	src, err := file.Open()
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to open upload")
	}
	defer src.Close()

	mf, _, _, err := h.core.UploadMedia(adminContext(c), src, file.Size, file.Filename, "")
	if err != nil {
		return respondServiceError(c, err, "failed to save file")
	}
	return c.JSON(http.StatusCreated, mf)
}

// DeleteMedia — DELETE /admin/media/:id
func (h *AdminHandler) DeleteMedia(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return respondError(c, http.StatusBadRequest, "invalid media id")
	}
	if err := h.core.DeleteMedia(adminContext(c), id); err != nil {
		return respondServiceError(c, err, "failed to delete media")
	}
	return c.NoContent(http.StatusNoContent)
}

// ── Contacts ──────────────────────────────────────────────────────────────────

// ListContacts — GET /admin/contacts
func (h *AdminHandler) ListContacts(c echo.Context) error {
	limit, offset, page := paginationParams(c)
	items, total, err := h.repo.ListContactSubmissions(c.Request().Context(), limit, offset)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to list contacts")
	}
	if items == nil {
		items = []models.ContactSubmission{}
	}
	return c.JSON(http.StatusOK, models.PaginatedContacts{
		Items: items, Total: total, Page: page, Limit: limit,
	})
}

// DeleteContact — DELETE /admin/contacts/:id
func (h *AdminHandler) DeleteContact(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return respondError(c, http.StatusBadRequest, "invalid contact id")
	}
	found, err := h.repo.DeleteContactSubmission(c.Request().Context(), id)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to delete contact")
	}
	if !found {
		return respondError(c, http.StatusNotFound, "contact not found")
	}
	return c.NoContent(http.StatusNoContent)
}

// ── Newsletter ────────────────────────────────────────────────────────────────

// ListNewsletter — GET /admin/newsletter
func (h *AdminHandler) ListNewsletter(c echo.Context) error {
	limit, offset, page := paginationParams(c)
	items, total, err := h.repo.ListNewsletterSubscribers(c.Request().Context(), limit, offset)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to list subscribers")
	}
	if items == nil {
		items = []models.NewsletterSubscriber{}
	}
	return c.JSON(http.StatusOK, models.PaginatedSubscribers{
		Items: items, Total: total, Page: page, Limit: limit,
	})
}
