package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"folio/internal/changes"
	"folio/internal/models"
)

// ── Article entity ────────────────────────────────────────────────────────────

// articleState is an article as change sets snapshot it: no timestamps.
type articleState struct {
	ID             int64                       `json:"id"`
	IsFeatured     bool                        `json:"is_featured"`
	CoverImagePath string                      `json:"cover_image_path"`
	PublishedAt    *time.Time                  `json:"published_at"`
	Translations   []models.ArticleTranslation `json:"translations"`
}

func articleRef(id int64) changes.Ref {
	return changes.Ref{Type: changes.Article, Key: strconv.FormatInt(id, 10)}
}

func (c *Core) registerArticles() {
	c.register(changes.Article, entityKind{
		state: func(ctx context.Context, r *models.Repository, key string) ([]byte, bool, error) {
			id, err := parseEntityID(key)
			if err != nil {
				return nil, false, err
			}
			a, err := r.GetArticleByID(ctx, id)
			if err != nil || a == nil {
				return nil, false, err
			}
			b, err := json.Marshal(articleState{
				ID: a.ID, IsFeatured: a.IsFeatured, CoverImagePath: a.CoverImagePath,
				PublishedAt: a.PublishedAt, Translations: a.Translations,
			})
			return b, err == nil, err
		},
		restore: func(ctx context.Context, r *models.Repository, key string, before []byte, exists bool) (string, error) {
			id, err := parseEntityID(key)
			if err != nil {
				return "", err
			}
			if !exists {
				return "", r.DeleteArticle(ctx, id)
			}
			var s articleState
			if err := json.Unmarshal(before, &s); err != nil {
				return "", fmt.Errorf("article %d snapshot: %w", id, err)
			}
			return "", r.RestoreArticle(ctx, models.Article{
				ID: id, IsFeatured: s.IsFeatured, CoverImagePath: s.CoverImagePath,
				PublishedAt: s.PublishedAt, Translations: s.Translations,
			})
		},
	})
}

// ── Articles ──────────────────────────────────────────────────────────────────

func (c *Core) ListArticles(ctx context.Context, limit, offset int) ([]models.Article, int, error) {
	return c.repo.ListAllArticles(ctx, limit, offset)
}

// GetArticle returns the article, or a not-found error.
func (c *Core) GetArticle(ctx context.Context, id int64) (*models.Article, error) {
	a, err := c.repo.GetArticleByID(ctx, id)
	if err != nil {
		return nil, internalError("failed to load article", err)
	}
	if a == nil {
		return nil, NotFound("article not found")
	}
	return a, nil
}

// normalizeArticle normalizes, for an agent without the code scope, the
// article fields the site renders as HTML (body, excerpt, tag) that differ
// from existing (nil for a new article), then re-checks the result.
func normalizeArticle(ctx context.Context, a *models.Article, existing *models.Article) error {
	old := map[string]models.ArticleTranslation{}
	if existing != nil {
		for _, t := range existing.Translations {
			old[t.LangCode] = t
		}
	}
	a.Translations = slices.Clone(a.Translations)
	for i := range a.Translations {
		t, o := &a.Translations[i], old[a.Translations[i].LangCode]
		if err := normalizeFields(ctx, []*string{&t.Body, &t.Excerpt, &t.Tag}, []string{o.Body, o.Excerpt, o.Tag}); err != nil {
			return err
		}
	}
	var prev any
	if existing != nil {
		prev = existing
	}
	return checkNoScript(ctx, "article", a, prev)
}

// checkArticleTranslations requires a slug and title on every translation
// and applies the slug rules.
func checkArticleTranslations(ctx context.Context, r *models.Repository, a models.Article) error {
	for _, t := range a.Translations {
		if t.Slug == "" || t.Title == "" {
			return Invalid(fmt.Sprintf("translation %q requires slug and title", t.LangCode))
		}
		if msg := ReservedItemSlugError(t.Slug); msg != "" {
			return Invalid(msg)
		}
		conflict, err := r.SlugConflictExists(ctx, t.Slug, t.LangCode, a.ID)
		if err != nil {
			return internalError("failed to check slug uniqueness", err)
		}
		if conflict {
			return Conflict(fmt.Sprintf("slug %q already used in language %q", t.Slug, t.LangCode))
		}
	}
	return nil
}

// CreateArticle stores a new article. It rebuilds the site when the article
// has a publish date (agents always rebuild).
func (c *Core) CreateArticle(ctx context.Context, a models.Article) (*models.Article, WriteResult, error) {
	if len(a.Translations) == 0 {
		return nil, WriteResult{}, Invalid("at least one translation is required")
	}
	a.ID = 0
	if err := checkNoScript(ctx, "article", a, nil); err != nil {
		return nil, WriteResult{}, err
	}
	if err := normalizeArticle(ctx, &a, nil); err != nil {
		return nil, WriteResult{}, err
	}
	res, err := c.write(ctx, func(w *Writer) error {
		if err := checkArticleTranslations(ctx, w.Repo, a); err != nil {
			return err
		}
		id, err := w.Repo.CreateArticle(ctx, a)
		if err != nil {
			return internalError("failed to create article", err)
		}
		a.ID = id
		return w.Created(articleRef(id))
	})
	if err != nil {
		return nil, WriteResult{}, err
	}
	c.startBuild(ctx, &res, a.PublishedAt != nil)
	return &a, res, nil
}

// UpdateArticle saves a over the stored article when knownUpdatedAt still
// matches (SQLite datetime layout), upserting the given translations. It
// rebuilds when the article is or was published (agents always rebuild).
func (c *Core) UpdateArticle(ctx context.Context, a models.Article, knownUpdatedAt string) (*models.Article, WriteResult, error) {
	return c.updateArticle(ctx, a, knownUpdatedAt, "")
}

// updateArticle is UpdateArticle; with baseVersion set (UpdateArticleFrom)
// it checks the stored article's version instead of knownUpdatedAt.
func (c *Core) updateArticle(ctx context.Context, a models.Article, knownUpdatedAt, baseVersion string) (*models.Article, WriteResult, error) {
	var updated *models.Article
	var wasPublished bool
	res, err := c.write(ctx, func(w *Writer) error {
		existing, err := w.Repo.GetArticleByID(ctx, a.ID)
		if err != nil {
			return internalError("failed to load article", err)
		}
		if existing == nil {
			return NotFound("article not found")
		}
		if baseVersion != "" {
			if err := staleUnless(ArticleVersion(existing), baseVersion); err != nil {
				return err
			}
			knownUpdatedAt = existing.UpdatedAt.UTC().Format(sqliteLayout)
		}
		wasPublished = existing.PublishedAt != nil
		if err := checkNoScript(ctx, "article", a, existing); err != nil {
			return err
		}
		if err := normalizeArticle(ctx, &a, existing); err != nil {
			return err
		}
		if err := checkArticleTranslations(ctx, w.Repo, a); err != nil {
			return err
		}
		if err := w.Track(articleRef(a.ID)); err != nil {
			return err
		}
		if err := w.Repo.UpdateArticle(ctx, a, knownUpdatedAt); err != nil {
			if errors.Is(err, models.ErrStaleWrite) {
				return Conflict(StaleWriteMessage)
			}
			return internalError("failed to update article", err)
		}
		updated, _ = w.Repo.GetArticleByID(ctx, a.ID)
		return nil
	})
	if err != nil {
		return nil, WriteResult{}, err
	}
	c.startBuild(ctx, &res, wasPublished || a.PublishedAt != nil)
	return updated, res, nil
}

// SetArticlePublished changes only the publish date (nil = draft) and
// rebuilds the site.
func (c *Core) SetArticlePublished(ctx context.Context, id int64, publishedAt *time.Time, knownUpdatedAt string) (*models.Article, WriteResult, error) {
	var updated *models.Article
	res, err := c.write(ctx, func(w *Writer) error {
		existing, err := w.Repo.GetArticleByID(ctx, id)
		if err != nil {
			return internalError("failed to load article", err)
		}
		if existing == nil {
			return NotFound("article not found")
		}
		if err := w.Track(articleRef(id)); err != nil {
			return err
		}
		if err := w.Repo.SetArticlePublishedAt(ctx, id, publishedAt, knownUpdatedAt); err != nil {
			if errors.Is(err, models.ErrStaleWrite) {
				return Conflict(StaleWriteMessage)
			}
			return internalError("failed to update article", err)
		}
		updated, _ = w.Repo.GetArticleByID(ctx, id)
		return nil
	})
	if err != nil {
		return nil, WriteResult{}, err
	}
	c.startBuild(ctx, &res, true)
	return updated, res, nil
}

// DeleteArticle deletes an article (a missing one is not an error). REST
// has never rebuilt here; agents do.
func (c *Core) DeleteArticle(ctx context.Context, id int64) (WriteResult, error) {
	res, err := c.write(ctx, func(w *Writer) error {
		if err := w.Track(articleRef(id)); err != nil {
			return err
		}
		if err := w.Repo.DeleteArticle(ctx, id); err != nil {
			return internalError("failed to delete article", err)
		}
		return nil
	})
	if err != nil {
		return WriteResult{}, err
	}
	c.startBuild(ctx, &res, false)
	return res, nil
}
