package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"folio/internal/actor"
	"folio/internal/blocks"
	"folio/internal/changes"
	"folio/internal/models"
)

// TreeRef addresses one block tree: a page's tree in one language
// (PageID and Lang), or a section setting (Section, a SectionModes key).
type TreeRef struct {
	PageID  int64  `json:"page_id,omitempty"`
	Lang    string `json:"lang,omitempty"`
	Section string `json:"section,omitempty"`
}

// Tree is a block tree as stored, with a hash of its content.
type Tree struct {
	Ref    TreeRef
	Mode   blocks.Mode
	Blocks []blocks.Block
	Hash   string
}

// IsPage reports whether ref addresses a page tree.
func (r TreeRef) IsPage() bool { return r.Section == "" }

// label names the tree in log lines: the section key, or "page <id> <lang>
// sections".
func (r TreeRef) label() string {
	if r.IsPage() {
		return fmt.Sprintf("page %d %s sections", r.PageID, r.Lang)
	}
	return r.Section
}

// check requires exactly one of page_id+lang or section, and a known section.
func (r TreeRef) check() error {
	page := r.PageID != 0 || r.Lang != ""
	switch {
	case page && r.Section != "":
		return Invalid("a tree is either {page_id, lang} or {section}, not both")
	case r.Section != "":
		if _, ok := SectionModes[r.Section]; !ok {
			return Invalid(fmt.Sprintf("%q is not a section tree (section trees: %s)", r.Section, strings.Join(sectionKeys(), ", ")))
		}
		return nil
	case r.PageID <= 0 || strings.TrimSpace(r.Lang) == "":
		return Invalid("a page tree needs both page_id and lang, e.g. {page_id: 3, lang: \"en\"}; a section tree needs {section: \"home_sections\"}")
	}
	return nil
}

func sectionKeys() []string {
	keys := make([]string, 0, len(SectionModes))
	for k := range SectionModes {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func (r TreeRef) mode() blocks.Mode {
	if r.IsPage() {
		return blocks.ModePage
	}
	return SectionModes[r.Section]
}

// entity is the change-set entity that holds the tree.
func (r TreeRef) entity() changes.Ref {
	if r.IsPage() {
		return pageRef(r.PageID)
	}
	return settingRef(r.Section)
}

func missingTranslation(id int64, lang string) string {
	return fmt.Sprintf("page %d has no %s translation yet; create it with update_page_meta (slug and title)", id, lang)
}

// pageTranslation returns the page's translation in lang, or nil.
func pageTranslation(p *models.Page, lang string) *models.PageTranslation {
	for i := range p.Translations {
		if p.Translations[i].LangCode == lang {
			return &p.Translations[i]
		}
	}
	return nil
}

// loadPage reads page id, or fails with not found.
func loadPage(ctx context.Context, r *models.Repository, id int64) (*models.Page, error) {
	p, err := r.GetPageByID(ctx, id)
	if err != nil {
		return nil, internalError("failed to load page", err)
	}
	if p == nil {
		return nil, NotFound(fmt.Sprintf("page %d not found", id))
	}
	return p, nil
}

// parseTree decodes a stored tree; empty means no blocks.
func parseTree(raw json.RawMessage, what string) ([]blocks.Block, error) {
	tree := []blocks.Block{}
	if isEmptyJSON(raw) {
		return tree, nil
	}
	if err := json.Unmarshal(raw, &tree); err != nil {
		return nil, Invalid(fmt.Sprintf("stored %s: %v", what, err))
	}
	if tree == nil {
		tree = []blocks.Block{}
	}
	return tree, nil
}

// loadTree reads the tree ref addresses; for a page tree it also returns the
// page.
func loadTree(ctx context.Context, r *models.Repository, ref TreeRef) ([]blocks.Block, *models.Page, error) {
	if !ref.IsPage() {
		stored, err := storedSetting(ctx, r, ref.Section)
		if err != nil {
			return nil, nil, err
		}
		tree, err := parseTree(stored, ref.Section)
		return tree, nil, err
	}
	p, err := loadPage(ctx, r, ref.PageID)
	if err != nil {
		return nil, nil, err
	}
	t := pageTranslation(p, ref.Lang)
	if t == nil {
		return nil, nil, NotFound(missingTranslation(ref.PageID, ref.Lang))
	}
	tree, err := parseTree(t.Sections, fmt.Sprintf("page %d %s sections", ref.PageID, ref.Lang))
	return tree, p, err
}

// treeHash identifies a tree's content.
func treeHash(bs []blocks.Block) string {
	b, err := json.Marshal(bs)
	if err != nil {
		return ""
	}
	return changes.Hash(b, true)
}

func newTree(ref TreeRef, bs []blocks.Block) Tree {
	if bs == nil {
		bs = []blocks.Block{}
	}
	return Tree{Ref: ref, Mode: ref.mode(), Blocks: bs, Hash: treeHash(bs)}
}

// GetTree returns the tree ref addresses.
func (c *Core) GetTree(ctx context.Context, ref TreeRef) (Tree, error) {
	if err := ref.check(); err != nil {
		return Tree{}, err
	}
	bs, _, err := loadTree(ctx, c.repo, ref)
	if err != nil {
		return Tree{}, err
	}
	return newTree(ref, bs), nil
}

// treeOptions are the validation options of the tree ref addresses, before
// StrictIDs and Baseline.
func (c *Core) treeOptions(ctx context.Context, r *models.Repository, ref TreeRef) blocks.ValidateOptions {
	strict, langs := actor.From(ctx).Strict(), languageCodes(ctx, r)
	if ref.IsPage() {
		return blocks.ValidateOptions{Mode: blocks.ModePage, RootPath: "sections", Langs: langs, Strict: strict, NoScript: noScript(ctx),
			RefExists: refExists(ctx, r)}
	}
	o := sectionOptions(ref.Section, langs, strict, nil, nil)
	o.NoScript = noScript(ctx)
	o.RefExists = refExists(ctx, r)
	return o
}

// baseline returns the issues, hard and soft, each block of prev (the tree
// before the write) already has (see blocks.ValidateOptions.Baseline). Take
// it before the op runs, since an op may modify prev in place.
func (c *Core) baseline(opts blocks.ValidateOptions, prev []blocks.Block) map[string]map[string]bool {
	if len(prev) == 0 {
		return nil
	}
	return c.registry().KnownIssues(prev, opts)
}

// prepareTree gives blocks without an id a new one and validates the tree.
// For an agent, the blocks in touched and the new ones are checked strictly;
// the rest, and every block for the admin, tolerantly. A block with an entry
// in baseline (it existed before the write) is only rejected for issues,
// hard or soft, it did not already have, so moving or patching a legacy
// block, or editing next to one, does not fail on what was already stored;
// new blocks get no such tolerance. For an agent without the code scope the
// HTML fields the write changed (compared with prevHTML) are normalized.
func (c *Core) prepareTree(where string, opts blocks.ValidateOptions, baseline map[string]map[string]bool, prevHTML map[string]string, bs []blocks.Block, touched map[string]bool) error {
	strictIDs := make(map[string]bool, len(touched))
	for id, t := range touched {
		if t {
			strictIDs[id] = true
		}
	}
	for _, id := range blocks.AssignIDs(bs) {
		strictIDs[id] = true
	}
	opts.StrictIDs, opts.Baseline = strictIDs, baseline
	if _, err := normalizeHTML(opts, bs, prevHTML); err != nil {
		return err
	}
	tolerated, err := c.registry().ValidateTree(bs, opts)
	logTolerated(where, tolerated)
	if err != nil {
		return Invalid(err.Error())
	}
	return nil
}

// storeTree writes bs as the tree ref addresses. A page tree is saved
// through the page, so pages.updated_at moves on and an admin editor opened
// before gets the normal stale-write 409.
func storeTree(ctx context.Context, r *models.Repository, ref TreeRef, page *models.Page, bs []blocks.Block) error {
	val, err := encodeValue(bs)
	if err != nil {
		return err
	}
	if !ref.IsPage() {
		if err := r.SetSetting(ctx, ref.Section, string(val)); err != nil {
			return internalError("failed to save setting: "+ref.Section, err)
		}
		return nil
	}
	t := *pageTranslation(page, ref.Lang)
	t.Sections = val
	p := models.Page{ID: page.ID, IsPublished: page.IsPublished, Translations: []models.PageTranslation{t}}
	if err := r.UpdatePage(ctx, p, sqliteTime(page)); err != nil {
		if errors.Is(err, models.ErrStaleWrite) {
			return Conflict(StaleWriteMessage)
		}
		return internalError("failed to update page", err)
	}
	return nil
}

// sqliteTime is the page's updated_at in the layout the stale check compares.
func sqliteTime(p *models.Page) string {
	return p.UpdatedAt.UTC().Format("2006-01-02 15:04:05")
}

// opError keeps a service error from a tree op and turns any other into a 422.
func opError(err error) error {
	if _, ok := AsError(err); ok {
		return err
	}
	return Invalid(err.Error())
}

// EditTree runs op on the tree ref addresses and stores the result, in one
// transaction, so parallel edits of one tree all land. op returns the new
// tree and the ids of the blocks it changed. The tree's entity is tracked
// right after the read, before anything is written. Blocks without an id
// get one; for an agent, the changed and new blocks are checked strictly,
// the rest tolerantly. It triggers a build.
func (c *Core) EditTree(ctx context.Context, ref TreeRef, op func(bs []blocks.Block) ([]blocks.Block, map[string]bool, error)) (Tree, WriteResult, error) {
	if err := ref.check(); err != nil {
		return Tree{}, WriteResult{}, err
	}
	var out Tree
	res, err := c.write(ctx, func(w *Writer) error {
		cur, page, err := loadTree(ctx, w.Repo, ref)
		if err != nil {
			return err
		}
		if err := w.Track(ref.entity()); err != nil {
			return err
		}
		opts := c.treeOptions(ctx, w.Repo, ref)
		base := c.baseline(opts, cur)
		prevHTML := blocks.HTMLValues(cur)
		next, touched, err := op(cur)
		if err != nil {
			return opError(err)
		}
		if next == nil {
			next = []blocks.Block{}
		}
		if err := c.prepareTree(ref.label(), opts, base, prevHTML, next, touched); err != nil {
			return err
		}
		if err := storeTree(ctx, w.Repo, ref, page, next); err != nil {
			return err
		}
		out = newTree(ref, next)
		return nil
	})
	if err != nil {
		return Tree{}, WriteResult{}, err
	}
	c.startBuild(ctx, &res, true)
	return out, res, nil
}

// CopyPageTree copies page pageID's tree in from over its tree in to,
// keeping block ids (the admin's "copy blocks from another language"). The
// to translation must exist, and a non-empty target is only replaced with
// overwrite. The copied blocks are stored content, so they are checked
// tolerantly, with their own issues as the baseline; an agent without the
// code scope can't copy script-capable markup. It triggers a build.
func (c *Core) CopyPageTree(ctx context.Context, pageID int64, from, to string, overwrite bool) (Tree, WriteResult, error) {
	from, to = strings.TrimSpace(from), strings.TrimSpace(to)
	if pageID <= 0 || from == "" || to == "" {
		return Tree{}, WriteResult{}, Invalid("page_id, from_lang and to_lang are required")
	}
	if from == to {
		return Tree{}, WriteResult{}, Invalid("from_lang and to_lang must differ")
	}
	ref := TreeRef{PageID: pageID, Lang: to}
	var out Tree
	res, err := c.write(ctx, func(w *Writer) error {
		src, _, err := loadTree(ctx, w.Repo, TreeRef{PageID: pageID, Lang: from})
		if err != nil {
			return err
		}
		page, err := loadPage(ctx, w.Repo, pageID)
		if err != nil {
			return err
		}
		target := pageTranslation(page, to)
		if target == nil {
			return Invalid(missingTranslation(pageID, to))
		}
		if err := w.Track(ref.entity()); err != nil {
			return err
		}
		cur, err := parseTree(target.Sections, fmt.Sprintf("page %d %s sections", pageID, to))
		if err != nil && !overwrite {
			return err
		}
		if len(cur) > 0 && !overwrite {
			return Conflict(fmt.Sprintf("page %d already has %d blocks in %s; pass overwrite=true to replace them", pageID, len(cur), to))
		}
		opts := c.treeOptions(ctx, w.Repo, ref)
		if opts.NoScript {
			// The copy puts the blocks somewhere new, so none is exempt.
			if err := scriptError(blocks.TreeScriptHits(src, "sections")); err != nil {
				return err
			}
		}
		if err := c.prepareTree(ref.label(), opts, c.baseline(opts, src), blocks.HTMLValues(src), src, map[string]bool{}); err != nil {
			return err
		}
		if err := storeTree(ctx, w.Repo, ref, page, src); err != nil {
			return err
		}
		out = newTree(ref, src)
		return nil
	})
	if err != nil {
		return Tree{}, WriteResult{}, err
	}
	c.startBuild(ctx, &res, true)
	return out, res, nil
}
