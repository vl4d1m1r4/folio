package handlers

import (
	"context"
	"encoding/json"
	"errors"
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
	// optimize converts the main upload (cwebp in production).
	optimize imageOptimizer
	// webp encodes generated thumbnails (cwebp in production).
	webp media.WebPEncoder
	// quota refuses uploads past the storage limit; nil means unlimited.
	quota *storageQuota
	core  *services.Core
}

// SetStorageQuota enables the storage limit for media uploads.
func (h *AdminHandler) SetStorageQuota(q *storageQuota) { h.quota = q }

// NewAdminHandler creates a new AdminHandler.
func NewAdminHandler(repo *models.Repository, cfg *config.Config, uploadDir string) *AdminHandler {
	return &AdminHandler{
		repo:      repo,
		cfg:       cfg,
		uploadDir: uploadDir,
		optimize:  optimizeImageWithCWebP,
		webp:      media.CWebP,
		core:      newDefaultCore(repo, uploadDir),
	}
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

// ListMedia — GET /admin/media
func (h *AdminHandler) ListMedia(c echo.Context) error {
	limit, offset, page := paginationParams(c)
	items, total, err := h.repo.ListMediaFiles(c.Request().Context(), limit, offset)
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

	if file.Size > maxUploadSize {
		return respondError(c, http.StatusRequestEntityTooLarge, "file exceeds 20 MB limit")
	}

	reserve := &quotaReservation{}

	if h.quota != nil {
		// The reservation is held until the handler returns: a failed
		// upload releases it, a successful one Invalidates first so the
		// re-measure takes over from it.
		res, ok, err := h.quota.Reserve(file.Size)
		defer res.Release()
		reserve = res
		if err != nil {
			// Never block an upload on a measuring failure.
			log.Printf("[media] storage quota check failed, allowing upload: %v", err)
		} else if !ok {
			return respondError(c, http.StatusRequestEntityTooLarge, "Storage limit reached. Delete media or buy more storage.")
		}
	}

	src, err := file.Open()
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to open upload")
	}
	defer src.Close()

	stored, err := storeMediaUpload(src, file.Filename, h.uploadDir, h.optimize)
	if err != nil {
		switch {
		case errors.Is(err, errUploadTooLarge):
			return respondError(c, http.StatusRequestEntityTooLarge, err.Error())
		case errors.Is(err, errInvalidImage), errors.Is(err, errImageTooLarge):
			return respondError(c, http.StatusUnsupportedMediaType, err.Error())
		default:
			log.Printf("[media] failed to store %q: %v", file.Filename, err)
			return respondError(c, http.StatusInternalServerError, "failed to save file")
		}
	}

	// Variants are best-effort: a failure here never fails the upload.
	variants, err := media.Process(h.uploadDir, stored.Filename, h.webp)
	if err != nil {
		log.Printf("[media] variants for %q: %v", stored.Filename, err)
	}
	// Count what was written beyond the reserved input size (a larger
	// re-encode, the thumbnail and OG variants) until the re-measure.
	reserve.Add(stored.Size - file.Size + fileSizes(h.uploadDir, variants.ThumbFilename, variants.OGFilename))

	mf := models.MediaFile{
		Filename:      stored.Filename,
		OriginalName:  file.Filename,
		MimeType:      stored.MimeType,
		SizeBytes:     stored.Size,
		Width:         variants.Width,
		Height:        variants.Height,
		ThumbFilename: variants.ThumbFilename,
		OGFilename:    variants.OGFilename,
	}
	id, err := h.repo.CreateMediaFile(c.Request().Context(), mf)
	if err != nil {
		media.RemoveFiles(h.uploadDir, stored.Filename, variants.ThumbFilename, variants.OGFilename)
		return respondError(c, http.StatusInternalServerError, "failed to record media")
	}
	mf.ID = id
	if h.quota != nil {
		h.quota.Invalidate()
	}
	return c.JSON(http.StatusCreated, mf)
}

// fileSizes sums the sizes of the named files in dir, skipping empty names
// and files that can't be read.
func fileSizes(dir string, names ...string) int64 {
	var total int64
	for _, n := range names {
		if n == "" {
			continue
		}
		if info, err := os.Stat(filepath.Join(dir, filepath.Base(n))); err == nil {
			total += info.Size()
		}
	}
	return total
}

// DeleteMedia — DELETE /admin/media/:id
func (h *AdminHandler) DeleteMedia(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return respondError(c, http.StatusBadRequest, "invalid media id")
	}
	mf, err := h.repo.GetMediaFile(c.Request().Context(), id)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to find media")
	}
	if mf == nil {
		return respondError(c, http.StatusNotFound, "not found")
	}
	// Delete the row first so a failed file removal never leaves a row
	// pointing at missing files; leftover files are only logged.
	if err := h.repo.DeleteMediaFile(c.Request().Context(), id); err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to delete media")
	}
	media.RemoveFiles(h.uploadDir, mf.Filename, mf.ThumbFilename, mf.OGFilename)
	if h.quota != nil {
		h.quota.Invalidate()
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
