package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"folio/internal/config"
	"folio/internal/media"
	"folio/internal/models"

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
	}
}

// triggerSiteRebuild runs site/build.sh asynchronously and returns a channel
// that carries any error when the script finishes.
// rebuildMu serializes site rebuilds: build.sh deletes any leftover
// $SITE_DIST.tmp.* when it starts, so two concurrent runs break each other.
var rebuildMu sync.Mutex

// siteBuildScript is the path of site/build.sh: $SITE_BUILD_SCRIPT, or
// ../site/build.sh relative to backend/ in dev.
func siteBuildScript() string {
	if script := os.Getenv("SITE_BUILD_SCRIPT"); script != "" {
		return script
	}
	return filepath.Join("..", "site", "build.sh")
}

func triggerSiteRebuild() <-chan error {
	script := siteBuildScript()
	ch := make(chan error, 1)
	go func() {
		rebuildMu.Lock()
		defer rebuildMu.Unlock()
		cmd := exec.Command("bash", script)
		cmd.Env = os.Environ()
		out, err := cmd.CombinedOutput()
		if err != nil {
			log.Printf("[site rebuild] ERROR: %v\n%s", err, out)
			ch <- fmt.Errorf("%w: %s", err, out)
		} else {
			log.Printf("[site rebuild] OK: %s", out)
			ch <- nil
		}
	}()
	return ch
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
	items, total, err := h.repo.ListAllArticles(c.Request().Context(), limit, offset)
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
	a, err := h.repo.GetArticleByID(c.Request().Context(), id)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load article")
	}
	if a == nil {
		return respondError(c, http.StatusNotFound, "article not found")
	}
	return c.JSON(http.StatusOK, a)
}

// CreateArticle — POST /admin/articles
func (h *AdminHandler) CreateArticle(c echo.Context) error {
	var a models.Article
	if err := c.Bind(&a); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}
	if len(a.Translations) == 0 {
		return respondError(c, http.StatusUnprocessableEntity, "at least one translation is required")
	}

	// Validate each translation and check slug uniqueness.
	for _, t := range a.Translations {
		if t.Slug == "" || t.Title == "" {
			return respondError(c, http.StatusUnprocessableEntity,
				fmt.Sprintf("translation %q requires slug and title", t.LangCode))
		}
		if msg := reservedItemSlugError(t.Slug); msg != "" {
			return respondError(c, http.StatusUnprocessableEntity, msg)
		}
		conflict, err := h.repo.SlugConflictExists(c.Request().Context(), t.Slug, t.LangCode, 0)
		if err != nil {
			return respondError(c, http.StatusInternalServerError, "failed to check slug uniqueness")
		}
		if conflict {
			return respondError(c, http.StatusConflict,
				fmt.Sprintf("slug %q already used in language %q", t.Slug, t.LangCode))
		}
	}

	id, err := h.repo.CreateArticle(c.Request().Context(), a)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to create article")
	}
	a.ID = id

	var rebuildWarning string
	if a.PublishedAt != nil {
		select {
		case rebuildErr := <-triggerSiteRebuild():
			if rebuildErr != nil {
				rebuildWarning = "Site regeneration failed — check server logs."
			}
		case <-time.After(30 * time.Second):
			// Still running; don't block the response.
		}
	}

	type resp struct {
		models.Article
		RebuildWarning string `json:"rebuild_warning,omitempty"`
	}
	return c.JSON(http.StatusCreated, resp{Article: a, RebuildWarning: rebuildWarning})
}

// UpdateArticle — PUT /admin/articles/:id
func (h *AdminHandler) UpdateArticle(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return respondError(c, http.StatusBadRequest, "invalid article id")
	}

	existing, err := h.repo.GetArticleByID(c.Request().Context(), id)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load article")
	}
	if existing == nil {
		return respondError(c, http.StatusNotFound, "article not found")
	}

	var a models.Article
	if err := c.Bind(&a); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid JSON")
	}
	a.ID = id

	// Validate slug uniqueness for each provided translation.
	for _, t := range a.Translations {
		if t.Slug == "" || t.Title == "" {
			return respondError(c, http.StatusUnprocessableEntity,
				fmt.Sprintf("translation %q requires slug and title", t.LangCode))
		}
		if msg := reservedItemSlugError(t.Slug); msg != "" {
			return respondError(c, http.StatusUnprocessableEntity, msg)
		}
		conflict, err := h.repo.SlugConflictExists(c.Request().Context(), t.Slug, t.LangCode, id)
		if err != nil {
			return respondError(c, http.StatusInternalServerError, "failed to check slug uniqueness")
		}
		if conflict {
			return respondError(c, http.StatusConflict,
				fmt.Sprintf("slug %q already used in language %q", t.Slug, t.LangCode))
		}
	}

	wasPublished := existing.PublishedAt != nil
	if err := h.repo.UpdateArticle(c.Request().Context(), a, a.UpdatedAt.UTC().Format("2006-01-02 15:04:05")); err != nil {
		if errors.Is(err, models.ErrStaleWrite) {
			return respondError(c, http.StatusConflict, "This record was modified by someone else since you opened it. Reload to get the latest version.")
		}
		return respondError(c, http.StatusInternalServerError, "failed to update article")
	}

	updated, _ := h.repo.GetArticleByID(c.Request().Context(), id)

	var rebuildWarning string
	publishChanged := (a.PublishedAt != nil) != wasPublished
	if publishChanged || (a.PublishedAt != nil) {
		select {
		case rebuildErr := <-triggerSiteRebuild():
			if rebuildErr != nil {
				rebuildWarning = "Site regeneration failed — check server logs."
			}
		case <-time.After(30 * time.Second):
		}
	}

	type resp struct {
		*models.Article
		RebuildWarning string `json:"rebuild_warning,omitempty"`
	}
	return c.JSON(http.StatusOK, resp{Article: updated, RebuildWarning: rebuildWarning})
}

// DeleteArticle — DELETE /admin/articles/:id
func (h *AdminHandler) DeleteArticle(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return respondError(c, http.StatusBadRequest, "invalid article id")
	}
	if err := h.repo.DeleteArticle(c.Request().Context(), id); err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to delete article")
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

	existing, err := h.repo.GetArticleByID(c.Request().Context(), id)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to load article")
	}
	if existing == nil {
		return respondError(c, http.StatusNotFound, "article not found")
	}

	err = h.repo.SetArticlePublishedAt(c.Request().Context(), id, req.PublishedAt,
		req.UpdatedAt.UTC().Format("2006-01-02 15:04:05"))
	if errors.Is(err, models.ErrStaleWrite) {
		return respondError(c, http.StatusConflict, "This record was modified by someone else since you opened it. Reload to get the latest version.")
	}
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to update article")
	}

	updated, _ := h.repo.GetArticleByID(c.Request().Context(), id)

	var rebuildWarning string
	select {
	case rebuildErr := <-triggerSiteRebuild():
		if rebuildErr != nil {
			rebuildWarning = "Site regeneration failed — check server logs."
		}
	case <-time.After(30 * time.Second):
	}

	type resp struct {
		*models.Article
		RebuildWarning string `json:"rebuild_warning,omitempty"`
	}
	return c.JSON(http.StatusOK, resp{Article: updated, RebuildWarning: rebuildWarning})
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
