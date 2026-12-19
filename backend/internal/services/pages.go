package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"folio/internal/actor"
	"folio/internal/blocks"
	"folio/internal/changes"
	"folio/internal/config"
	"folio/internal/models"
)

// StaleWriteMessage is the 409 message for a write based on an outdated copy.
const StaleWriteMessage = "This record was modified by someone else since you opened it. Reload to get the latest version."

// internalError is a 500 with the message REST has always sent; the cause is
// logged, not shown.
func internalError(msg string, err error) *Error {
	log.Printf("[services] %s: %v", msg, err)
	return &Error{Status: http.StatusInternalServerError, Code: "internal", Message: msg}
}

func (c *Core) registry() *blocks.Registry {
	if c.blocks != nil {
		return c.blocks
	}
	return blocks.Default()
}

// startBuild fills res with the build the write triggers (see rebuild).
func (c *Core) startBuild(ctx context.Context, res *WriteResult, legacy bool) {
	res.BuildID, res.build = c.rebuild(ctx, legacy)
}

// ── Languages ─────────────────────────────────────────────────────────────────

func (c *Core) languages(ctx context.Context) []config.Language {
	v, err := c.repo.GetSetting(ctx, "languages")
	if err != nil || v == "" || v == "null" {
		return nil
	}
	var langs []config.Language
	if json.Unmarshal([]byte(v), &langs) != nil {
		return nil
	}
	return langs
}

// DefaultLang returns the default language code from the "languages"
// setting: the one marked default, else the first, else "en".
func (c *Core) DefaultLang(ctx context.Context) string {
	langs := c.languages(ctx)
	for _, l := range langs {
		if l.Default {
			return l.Code
		}
	}
	if len(langs) > 0 {
		return langs[0].Code
	}
	return "en"
}

// Languages returns the configured language codes, or just the default
// language when none are configured.
func (c *Core) Languages(ctx context.Context) []string {
	var codes []string
	for _, l := range c.languages(ctx) {
		codes = append(codes, l.Code)
	}
	if len(codes) == 0 {
		codes = []string{c.DefaultLang(ctx)}
	}
	return codes
}

// ── Page entity ───────────────────────────────────────────────────────────────

// pageState is a page as change sets snapshot it: no timestamps.
type pageState struct {
	ID           int64                    `json:"id"`
	IsPublished  bool                     `json:"is_published"`
	Translations []models.PageTranslation `json:"translations"`
}

func pageRef(id int64) changes.Ref {
	return changes.Ref{Type: changes.Page, Key: strconv.FormatInt(id, 10)}
}

func parseEntityID(key string) (int64, error) {
	id, err := strconv.ParseInt(key, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid entity key %q", key)
	}
	return id, nil
}

func (c *Core) registerPages() {
	c.register(changes.Page, entityKind{
		state: func(ctx context.Context, r *models.Repository, key string) ([]byte, bool, error) {
			id, err := parseEntityID(key)
			if err != nil {
				return nil, false, err
			}
			p, err := r.GetPageByID(ctx, id)
			if err != nil || p == nil {
				return nil, false, err
			}
			b, err := json.Marshal(pageState{ID: p.ID, IsPublished: p.IsPublished, Translations: p.Translations})
			return b, err == nil, err
		},
		restore: func(ctx context.Context, r *models.Repository, key string, before []byte, exists bool) (string, error) {
			id, err := parseEntityID(key)
			if err != nil {
				return "", err
			}
			if !exists {
				return "", r.DeletePage(ctx, id)
			}
			var s pageState
			if err := json.Unmarshal(before, &s); err != nil {
				return "", fmt.Errorf("page %d snapshot: %w", id, err)
			}
			return "", r.RestorePage(ctx, models.Page{ID: id, IsPublished: s.IsPublished, Translations: s.Translations})
		},
	})
}

// ── Pages ─────────────────────────────────────────────────────────────────────

func (c *Core) ListPages(ctx context.Context, limit, offset int) ([]models.Page, int, error) {
	return c.repo.ListAllPages(ctx, limit, offset)
}

// GetPage returns the page, or a not-found error.
func (c *Core) GetPage(ctx context.Context, id int64) (*models.Page, error) {
	p, err := c.repo.GetPageByID(ctx, id)
	if err != nil {
		return nil, internalError("failed to load page", err)
	}
	if p == nil {
		return nil, NotFound("page not found")
	}
	return p, nil
}

// checkPageTranslations applies the slug rules to every translation. Only
// the default language needs a slug and title; a translation without a
// slug is not stored, so it is not checked either.
func checkPageTranslations(ctx context.Context, r *models.Repository, p models.Page, defaultLang string) error {
	for _, t := range p.Translations {
		if t.LangCode == defaultLang && (t.Slug == "" || t.Title == "") {
			return Invalid(fmt.Sprintf("translation %q requires slug and title", t.LangCode))
		}
		if t.Slug == "" {
			continue
		}
		if msg := ReservedPageSlugError(t.Slug); msg != "" {
			return Invalid(msg)
		}
		conflict, err := r.PageSlugConflictExists(ctx, t.Slug, t.LangCode, p.ID)
		if err != nil {
			return internalError("failed to check slug", err)
		}
		if conflict {
			return Conflict(fmt.Sprintf("slug %q already used in language %q", t.Slug, t.LangCode))
		}
	}
	return nil
}

// checkPageSections validates the block tree of every stored translation and
// gives blocks without an id a new one (rewriting that translation's
// sections). Agents are strict on the blocks they add or change compared
// with stored (all blocks when stored is nil); everyone else is tolerant,
// and tolerated issues are logged. Issues a block already had in stored are
// tolerated for everyone, so stored content never blocks a save.
func (c *Core) checkPageSections(ctx context.Context, r *models.Repository, p *models.Page, stored *models.Page, langs []string) error {
	strict := actor.From(ctx).Strict()
	p.Translations = slices.Clone(p.Translations)
	for i := range p.Translations {
		t := &p.Translations[i]
		if t.Slug == "" || isEmptyJSON(t.Sections) {
			continue
		}
		root := fmt.Sprintf("translations[%s].sections", t.LangCode)
		var tree []blocks.Block
		if err := json.Unmarshal(t.Sections, &tree); err != nil {
			return Invalid(fmt.Sprintf("%s: %v", root, err))
		}
		fresh := blocks.AssignIDs(tree)
		opts := blocks.ValidateOptions{Mode: blocks.ModePage, RootPath: root, Langs: langs, Strict: strict,
			NoScript: noScript(ctx), RefExists: refExists(ctx, r)}
		var prevHTML map[string]string
		if stored != nil {
			prev := storedSections(stored, t.LangCode)
			prevHTML = blocks.HTMLValues(prev)
			if strict {
				opts.StrictIDs = changedBlocks(tree, prev)
			}
			opts.Baseline = c.registry().KnownIssues(prev, opts)
		}
		normalized, err := normalizeHTML(opts, tree, prevHTML)
		if err != nil {
			return err
		}
		tolerated, err := c.registry().ValidateTree(tree, opts)
		logTolerated(pageTreeLabel(p.ID, root), tolerated)
		if err != nil {
			return Invalid(err.Error())
		}
		if len(fresh) > 0 || normalized {
			b, err := json.Marshal(tree)
			if err != nil {
				return internalError("failed to encode sections", err)
			}
			t.Sections = b
		}
	}
	return nil
}

// pageTreeLabel names a page's tree in log lines: "page <id> <root>", or
// "new page <root>" before the page has an id.
func pageTreeLabel(id int64, root string) string {
	if id == 0 {
		return "new page " + root
	}
	return fmt.Sprintf("page %d %s", id, root)
}

func isEmptyJSON(raw json.RawMessage) bool {
	s := string(raw)
	return len(raw) == 0 || s == "null" || s == `""`
}

// storedSections returns the stored block tree of lang, or nil.
func storedSections(p *models.Page, lang string) []blocks.Block {
	for _, t := range p.Translations {
		if t.LangCode == lang {
			var tree []blocks.Block
			if json.Unmarshal(t.Sections, &tree) == nil {
				return tree
			}
		}
	}
	return nil
}

// changedBlocks returns the ids of the blocks in next that are new or differ
// from the block with the same id in prev. Children and order are not part
// of the comparison: a child is compared on its own, and renumbering is not
// an edit. The result is never nil, so an unchanged tree checks no block
// strictly.
func changedBlocks(next, prev []blocks.Block) map[string]bool {
	old := map[string]string{}
	var collect func(bs []blocks.Block)
	collect = func(bs []blocks.Block) {
		for _, b := range bs {
			old[b.ID] = blockSignature(b)
			collect(b.Children)
		}
	}
	collect(prev)
	changed := map[string]bool{}
	var walk func(bs []blocks.Block)
	walk = func(bs []blocks.Block) {
		for _, b := range bs {
			if sig, ok := old[b.ID]; !ok || sig != blockSignature(b) {
				changed[b.ID] = true
			}
			walk(b.Children)
		}
	}
	walk(next)
	return changed
}

func blockSignature(b blocks.Block) string {
	b.Children, b.Order = nil, 0
	s, err := json.Marshal(b)
	if err != nil {
		return ""
	}
	return string(s)
}

// CreatePage stores a new page. It rebuilds the site when the page is
// published (agents always rebuild).
func (c *Core) CreatePage(ctx context.Context, p models.Page) (*models.Page, WriteResult, error) {
	if len(p.Translations) == 0 {
		return nil, WriteResult{}, Invalid("at least one translation is required")
	}
	p.ID = 0
	defaultLang, langs := c.DefaultLang(ctx), c.Languages(ctx)
	res, err := c.write(ctx, func(w *Writer) error {
		if err := checkPageTranslations(ctx, w.Repo, p, defaultLang); err != nil {
			return err
		}
		if err := c.checkPageSections(ctx, w.Repo, &p, nil, langs); err != nil {
			return err
		}
		id, err := w.Repo.CreatePage(ctx, p)
		if err != nil {
			return internalError("failed to create page", err)
		}
		p.ID = id
		return w.Created(pageRef(id))
	})
	if err != nil {
		return nil, WriteResult{}, err
	}
	c.startBuild(ctx, &res, p.IsPublished)
	return &p, res, nil
}

// UpdatePage saves p over the stored page when knownUpdatedAt still matches
// (SQLite datetime layout), upserting the given translations. It always
// rebuilds the site.
func (c *Core) UpdatePage(ctx context.Context, p models.Page, knownUpdatedAt string) (*models.Page, WriteResult, error) {
	defaultLang, langs := c.DefaultLang(ctx), c.Languages(ctx)
	var updated *models.Page
	res, err := c.write(ctx, func(w *Writer) error {
		existing, err := w.Repo.GetPageByID(ctx, p.ID)
		if err != nil {
			return internalError("failed to load page", err)
		}
		if existing == nil {
			return NotFound("page not found")
		}
		if err := checkPageTranslations(ctx, w.Repo, p, defaultLang); err != nil {
			return err
		}
		if err := c.checkPageSections(ctx, w.Repo, &p, existing, langs); err != nil {
			return err
		}
		if err := w.Track(pageRef(p.ID)); err != nil {
			return err
		}
		if err := w.Repo.UpdatePage(ctx, p, knownUpdatedAt); err != nil {
			if errors.Is(err, models.ErrStaleWrite) {
				return Conflict(StaleWriteMessage)
			}
			return internalError("failed to update page", err)
		}
		updated, _ = w.Repo.GetPageByID(ctx, p.ID)
		return nil
	})
	if err != nil {
		return nil, WriteResult{}, err
	}
	if updated == nil {
		updated = &p
	}
	c.startBuild(ctx, &res, true)
	return updated, res, nil
}

// DeletePage deletes a page (a missing page is not an error) and rebuilds.
func (c *Core) DeletePage(ctx context.Context, id int64) (WriteResult, error) {
	res, err := c.write(ctx, func(w *Writer) error {
		if err := w.Track(pageRef(id)); err != nil {
			return err
		}
		if err := w.Repo.DeletePage(ctx, id); err != nil {
			return internalError("failed to delete page", err)
		}
		return nil
	})
	if err != nil {
		return WriteResult{}, err
	}
	c.startBuild(ctx, &res, true)
	return res, nil
}

// PageMeta is one language's metadata for UpdatePageMeta; a nil field keeps
// the stored value.
type PageMeta struct {
	Lang            string
	Slug            *string
	Title           *string
	MetaTitle       *string
	MetaDescription *string
}

// UpdatePageMeta merges metas over the page's translations (adding a
// translation that needs a slug and title) and sets is_published when
// given, in one transaction. Block trees are not touched, so no block is
// checked strictly. updated_at moves on as with UpdatePage, and the site
// rebuilds.
func (c *Core) UpdatePageMeta(ctx context.Context, id int64, isPublished *bool, metas []PageMeta) (*models.Page, WriteResult, error) {
	if isPublished == nil && len(metas) == 0 {
		return nil, WriteResult{}, Invalid("nothing to change: give is_published or translations")
	}
	defaultLang, langs := c.DefaultLang(ctx), c.Languages(ctx)
	seen := map[string]bool{}
	for _, m := range metas {
		if !slices.Contains(langs, m.Lang) {
			return nil, WriteResult{}, Invalid(fmt.Sprintf("unknown language %q (site languages: %s)", m.Lang, strings.Join(langs, ", ")))
		}
		if seen[m.Lang] {
			return nil, WriteResult{}, Invalid(fmt.Sprintf("language %q is given twice", m.Lang))
		}
		seen[m.Lang] = true
	}
	var updated *models.Page
	res, err := c.write(ctx, func(w *Writer) error {
		existing, err := loadPage(ctx, w.Repo, id)
		if err != nil {
			return err
		}
		p := models.Page{ID: id, IsPublished: existing.IsPublished}
		if isPublished != nil {
			p.IsPublished = *isPublished
		}
		for _, m := range metas {
			t := models.PageTranslation{PageID: id, LangCode: m.Lang}
			cur := pageTranslation(existing, m.Lang)
			if cur != nil {
				t = *cur
			} else if m.Slug == nil || m.Title == nil {
				return Invalid(fmt.Sprintf("page %d has no %s translation yet: give its slug and title", id, m.Lang))
			}
			for _, f := range []struct {
				dst *string
				src *string
			}{{&t.Slug, m.Slug}, {&t.Title, m.Title}, {&t.MetaTitle, m.MetaTitle}, {&t.MetaDescription, m.MetaDescription}} {
				if f.src != nil {
					*f.dst = strings.TrimSpace(*f.src)
				}
			}
			if t.Slug == "" || t.Title == "" {
				return Invalid(fmt.Sprintf("translation %q requires slug and title", m.Lang))
			}
			p.Translations = append(p.Translations, t)
		}
		if err := checkPageTranslations(ctx, w.Repo, p, defaultLang); err != nil {
			return err
		}
		if err := w.Track(pageRef(id)); err != nil {
			return err
		}
		if err := w.Repo.UpdatePage(ctx, p, sqliteTime(existing)); err != nil {
			if errors.Is(err, models.ErrStaleWrite) {
				return Conflict(StaleWriteMessage)
			}
			return internalError("failed to update page", err)
		}
		updated, err = w.Repo.GetPageByID(ctx, id)
		if err != nil {
			return internalError("failed to load page", err)
		}
		return nil
	})
	if err != nil {
		return nil, WriteResult{}, err
	}
	c.startBuild(ctx, &res, true)
	return updated, res, nil
}
