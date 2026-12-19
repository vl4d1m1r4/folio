package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"folio/internal/actor"
	"folio/internal/blocks"
	"folio/internal/services"
)

// treeScopes are the scopes that list the tree tools: page trees need
// content, section trees design (checked per call by treeScope).
var treeScopes = []actor.Scope{actor.Content, actor.Design}

const treeHelp = ` A tree is {"page_id": 3, "lang": "en"} (one tree per page per language; text lives in config) or {"section": "home_sections"} (also header_sections, footer_sections, article_sections, product_sections, product_card; text per language in each block's translations). Page trees need the content scope, section trees the design scope.`

func addTreeTools(s *mcp.Server, d Deps, scopes actor.ScopeSet) {
	addToolAny(s, scopes, treeScopes, &mcp.Tool{
		Name:        "get_tree",
		Description: "Read a block tree: its blocks (with ids, config, translations and children) and its version (replace_tree's base_version)." + treeHelp,
		Annotations: readOnly,
	}, func(ctx context.Context, in getTreeIn) (getTreeOut, error) { return getTree(ctx, d, in) })

	addToolAny(s, scopes, treeScopes, &mcp.Tool{
		Name: "insert_block",
		Description: "Insert one block (with any children) under parent_id (omit or null for the top level) at index (omit to append). An id is generated when the block has none; the inserted block is returned. " +
			"New blocks are validated strictly: get_block_schema lists the keys. Parallel inserts into one tree all land. Pass change_set_id from begin_change." + treeHelp,
	}, func(ctx context.Context, in insertBlockIn) (treeWriteOut, error) { return insertBlock(ctx, d, in) })

	addToolAny(s, scopes, treeScopes, &mcp.Tool{
		Name: "update_block",
		Description: "Change one block with JSON merge patches (a null value deletes a key): config_patch for its config, translations_patch (section trees only) for its per-language text, e.g. {\"mk\": {\"content\": \"…\"}}. " +
			"The change is validated strictly; unknown keys the block already had are left alone. Pass change_set_id from begin_change." + treeHelp,
	}, func(ctx context.Context, in updateBlockIn) (treeWriteOut, error) { return updateBlock(ctx, d, in) })

	addToolAny(s, scopes, treeScopes, &mcp.Tool{
		Name:        "move_block",
		Description: "Move a block (with its children) under parent_id (omit or null for the top level) at index (omit to append). Pass change_set_id from begin_change." + treeHelp,
	}, func(ctx context.Context, in moveBlockIn) (treeWriteOut, error) { return moveBlock(ctx, d, in) })

	addToolAny(s, scopes, treeScopes, &mcp.Tool{
		Name:        "delete_block",
		Description: "Delete a block and its children; the removed block is returned. Pass change_set_id from begin_change." + treeHelp,
	}, func(ctx context.Context, in deleteBlockIn) (treeWriteOut, error) { return deleteBlock(ctx, d, in) })

	addToolAny(s, scopes, treeScopes, &mcp.Tool{
		Name: "replace_tree",
		Description: "Replace a whole tree with blocks, for building a page or section at once. Every block is validated strictly (a block kept from the current tree only for issues it did not already have); blocks without an id get one. " +
			"base_version is required: the version get_tree (or your last write of this tree) returned; when the tree changed since (e.g. the owner edited it in the admin), the write is refused: get_tree again, rebuild your blocks from its current state and retry. " +
			"Prefer insert_block/update_block for small edits: they apply to the current tree and need no version. Pass change_set_id from begin_change." + treeHelp,
	}, func(ctx context.Context, in replaceTreeIn) (treeWriteOut, error) { return replaceTree(ctx, d, in) })

	addTool(s, scopes, actor.Content, &mcp.Tool{
		Name: "copy_page_tree",
		Description: "Copy a page's tree from one language to another, keeping block ids, so you can build one language and then translate the copy's texts with update_block. " +
			"The target translation must exist (add it with update_page_meta first); a target that already has blocks is only replaced with overwrite: true. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in copyPageTreeIn) (treeWriteOut, error) { return copyPageTree(ctx, d, in) })
}

// ── Shared ────────────────────────────────────────────────────────────────────

type treeArg struct {
	PageID  int64  `json:"page_id,omitempty" jsonschema:"A page id (with lang) for a page tree"`
	Lang    string `json:"lang,omitempty" jsonschema:"The page tree's language code"`
	Section string `json:"section,omitempty" jsonschema:"A section tree: home_sections, header_sections, footer_sections, article_sections, product_sections or product_card"`
}

func (t treeArg) ref() services.TreeRef {
	return services.TreeRef{PageID: t.PageID, Lang: strings.TrimSpace(t.Lang), Section: strings.TrimSpace(t.Section)}
}

func toTreeArg(r services.TreeRef) treeArg {
	return treeArg{PageID: r.PageID, Lang: r.Lang, Section: r.Section}
}

// treeScope requires the scope of the tree's owner: content for a page,
// design for a section.
func treeScope(ctx context.Context, ref services.TreeRef) error {
	if ref.IsPage() {
		return requireScope(ctx, actor.Content)
	}
	return requireScope(ctx, actor.Design)
}

// blockJSON turns a block into plain JSON for a tool output.
func blockJSON(b blocks.Block) map[string]any {
	raw, err := json.Marshal(b)
	if err != nil {
		return nil
	}
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return m
}

func blocksJSON(bs []blocks.Block) []map[string]any {
	out := make([]map[string]any, 0, len(bs))
	for _, b := range bs {
		out = append(out, blockJSON(b))
	}
	return out
}

// parseBlock reads a block from tool input; path names it in errors.
func parseBlock(m map[string]any, path string) (blocks.Block, error) {
	raw, err := json.Marshal(m)
	if err != nil {
		return blocks.Block{}, services.Invalid(fmt.Sprintf("%s: %v", path, err))
	}
	var b blocks.Block
	if err := json.Unmarshal(raw, &b); err != nil {
		return blocks.Block{}, services.Invalid(fmt.Sprintf("%s: %v", path, err))
	}
	if strings.TrimSpace(b.Type) == "" {
		return blocks.Block{}, services.Invalid(path + ".type is required (list_block_types)")
	}
	return b, nil
}

// subtreeIDs adds the ids of b and its descendants to into.
func subtreeIDs(b blocks.Block, into map[string]bool) {
	if b.ID != "" {
		into[b.ID] = true
	}
	for _, c := range b.Children {
		subtreeIDs(c, into)
	}
}

func optString(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

func optIndex(p *int) int {
	if p == nil {
		return -1
	}
	return *p
}

type treeWriteOut struct {
	WriteMeta
	Tree       treeArg        `json:"tree"`
	Version    string         `json:"version" jsonschema:"The tree's version after the write: replace_tree's base_version"`
	BlockCount int            `json:"block_count" jsonschema:"Top-level blocks in the tree"`
	Block      map[string]any `json:"block,omitempty" jsonschema:"The inserted, changed, moved or removed block"`
}

// editTree checks the tree's scope, opens the change set and runs op on the
// tree. block, when set after op, picks the block to return.
func editTree(ctx context.Context, d Deps, arg ChangeArg, tool string, t treeArg,
	op func(bs []blocks.Block) ([]blocks.Block, map[string]bool, error), pick func(services.Tree) *blocks.Block) (treeWriteOut, error) {
	ref := t.ref()
	if err := treeScope(ctx, ref); err != nil {
		return treeWriteOut{}, err
	}
	ctx, done, err := withChangeSet(ctx, d, arg, tool)
	if err != nil {
		return treeWriteOut{}, err
	}
	defer done()
	tree, res, err := d.Core.EditTree(ctx, ref, op)
	if err != nil {
		return treeWriteOut{}, err
	}
	out := treeWriteOut{WriteMeta: writeMeta(res), Tree: toTreeArg(tree.Ref), Version: tree.Hash, BlockCount: len(tree.Blocks)}
	if pick != nil {
		if b := pick(tree); b != nil {
			out.Block = blockJSON(*b)
		}
	}
	return out, nil
}

// findIn picks block id from the written tree.
func findIn(id *string) func(services.Tree) *blocks.Block {
	return func(t services.Tree) *blocks.Block {
		b, _, _, _ := blocks.Find(t.Blocks, *id)
		return b
	}
}

// ── get_tree ──────────────────────────────────────────────────────────────────

type getTreeIn struct {
	Tree treeArg `json:"tree"`
}

type getTreeOut struct {
	Tree    treeArg          `json:"tree"`
	Mode    string           `json:"mode" jsonschema:"The block mode (home, page, article, product): list_block_types filters by it"`
	Version string           `json:"version" jsonschema:"The tree's version: pass it as replace_tree's base_version"`
	Blocks  []map[string]any `json:"blocks"`
}

func getTree(ctx context.Context, d Deps, in getTreeIn) (getTreeOut, error) {
	ref := in.Tree.ref()
	if err := treeScope(ctx, ref); err != nil {
		return getTreeOut{}, err
	}
	tree, err := d.Core.GetTree(ctx, ref)
	if err != nil {
		return getTreeOut{}, err
	}
	return getTreeOut{Tree: toTreeArg(tree.Ref), Mode: string(tree.Mode), Version: tree.Hash, Blocks: blocksJSON(tree.Blocks)}, nil
}

// ── insert_block ──────────────────────────────────────────────────────────────

type insertBlockIn struct {
	ChangeArg
	Tree     treeArg        `json:"tree"`
	ParentID *string        `json:"parent_id,omitempty" jsonschema:"The container to insert into; omit or null for the top level"`
	Index    *int           `json:"index,omitempty" jsonschema:"Position among the parent's children, from 0; omit to append"`
	Block    map[string]any `json:"block" jsonschema:"The block: {type, config, translations?, children?, visible?, name?, id?}"`
}

func insertBlock(ctx context.Context, d Deps, in insertBlockIn) (treeWriteOut, error) {
	b, err := parseBlock(in.Block, "block")
	if err != nil {
		return treeWriteOut{}, err
	}
	if b.ID == "" {
		b.ID = blocks.NewID(b.Type)
	}
	touched := map[string]bool{}
	subtreeIDs(b, touched)
	parent := optString(in.ParentID)
	if parent != "" {
		// The parent's "takes no children" issue is reported on the parent.
		touched[parent] = true
	}
	return editTree(ctx, d, in.ChangeArg, "insert_block", in.Tree, func(bs []blocks.Block) ([]blocks.Block, map[string]bool, error) {
		out, err := blocks.Insert(bs, parent, optIndex(in.Index), b)
		return out, touched, err
	}, findIn(&b.ID))
}

// ── update_block ──────────────────────────────────────────────────────────────

type updateBlockIn struct {
	ChangeArg
	Tree              treeArg        `json:"tree"`
	BlockID           string         `json:"block_id"`
	ConfigPatch       map[string]any `json:"config_patch,omitempty" jsonschema:"JSON merge patch for the block's config"`
	TranslationsPatch map[string]any `json:"translations_patch,omitempty" jsonschema:"Section trees only: JSON merge patch for translations, keyed by language"`
}

func updateBlock(ctx context.Context, d Deps, in updateBlockIn) (treeWriteOut, error) {
	id := strings.TrimSpace(in.BlockID)
	if in.TranslationsPatch != nil && in.Tree.ref().IsPage() {
		return treeWriteOut{}, services.Invalid("page trees keep text in config; use config_patch")
	}
	if in.ConfigPatch == nil && in.TranslationsPatch == nil {
		return treeWriteOut{}, services.Invalid("give config_patch or translations_patch")
	}
	return editTree(ctx, d, in.ChangeArg, "update_block", in.Tree, func(bs []blocks.Block) ([]blocks.Block, map[string]bool, error) {
		out, err := blocks.Update(bs, id, in.ConfigPatch, in.TranslationsPatch)
		return out, map[string]bool{id: true}, err
	}, findIn(&id))
}

// ── move_block ────────────────────────────────────────────────────────────────

type moveBlockIn struct {
	ChangeArg
	Tree     treeArg `json:"tree"`
	BlockID  string  `json:"block_id"`
	ParentID *string `json:"parent_id,omitempty" jsonschema:"The new parent container; omit or null for the top level"`
	Index    *int    `json:"index,omitempty" jsonschema:"Position among the new parent's children, from 0; omit to append"`
}

func moveBlock(ctx context.Context, d Deps, in moveBlockIn) (treeWriteOut, error) {
	id := strings.TrimSpace(in.BlockID)
	parent := optString(in.ParentID)
	// The moved block and its new parent count as changed, so a placement
	// the parent does not allow is refused. Soft issues they already had
	// before the move (e.g. a legacy unknown key) stay tolerated.
	touched := map[string]bool{id: true}
	if parent != "" {
		touched[parent] = true
	}
	return editTree(ctx, d, in.ChangeArg, "move_block", in.Tree, func(bs []blocks.Block) ([]blocks.Block, map[string]bool, error) {
		out, err := blocks.Move(bs, id, parent, optIndex(in.Index))
		return out, touched, err
	}, findIn(&id))
}

// ── delete_block ──────────────────────────────────────────────────────────────

type deleteBlockIn struct {
	ChangeArg
	Tree    treeArg `json:"tree"`
	BlockID string  `json:"block_id"`
}

func deleteBlock(ctx context.Context, d Deps, in deleteBlockIn) (treeWriteOut, error) {
	id := strings.TrimSpace(in.BlockID)
	var removed blocks.Block
	return editTree(ctx, d, in.ChangeArg, "delete_block", in.Tree, func(bs []blocks.Block) ([]blocks.Block, map[string]bool, error) {
		out, b, err := blocks.Delete(bs, id)
		removed = b
		return out, map[string]bool{}, err
	}, func(services.Tree) *blocks.Block { return &removed })
}

// ── replace_tree ──────────────────────────────────────────────────────────────

type replaceTreeIn struct {
	ChangeArg
	Tree        treeArg          `json:"tree"`
	BaseVersion string           `json:"base_version" jsonschema:"Required: the version get_tree (or your last write of this tree) returned; the write is refused when the tree changed since"`
	Blocks      []map[string]any `json:"blocks" jsonschema:"The whole tree: top-level blocks in order, each with its children"`
}

func replaceTree(ctx context.Context, d Deps, in replaceTreeIn) (treeWriteOut, error) {
	base, err := requireBaseVersion(in.BaseVersion, "get_tree")
	if err != nil {
		return treeWriteOut{}, err
	}
	next := make([]blocks.Block, 0, len(in.Blocks))
	touched := map[string]bool{}
	for i, m := range in.Blocks {
		b, err := parseBlock(m, fmt.Sprintf("blocks[%d]", i))
		if err != nil {
			return treeWriteOut{}, err
		}
		b.Order = i
		subtreeIDs(b, touched)
		next = append(next, b)
	}
	return editTree(ctx, d, in.ChangeArg, "replace_tree", in.Tree, func(cur []blocks.Block) ([]blocks.Block, map[string]bool, error) {
		// The op runs in the write's transaction, on the stored tree.
		if services.TreeVersion(cur) != base {
			return nil, nil, services.Conflict(services.StaleWriteMessage)
		}
		return next, touched, nil
	}, nil)
}

// ── copy_page_tree ────────────────────────────────────────────────────────────

type copyPageTreeIn struct {
	ChangeArg
	PageID    int64  `json:"page_id"`
	FromLang  string `json:"from_lang" jsonschema:"The language to copy from"`
	ToLang    string `json:"to_lang" jsonschema:"The language to copy to; the page must already have it (update_page_meta)"`
	Overwrite bool   `json:"overwrite,omitempty" jsonschema:"Replace a target tree that already has blocks (default false)"`
}

func copyPageTree(ctx context.Context, d Deps, in copyPageTreeIn) (treeWriteOut, error) {
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "copy_page_tree")
	if err != nil {
		return treeWriteOut{}, err
	}
	defer done()
	tree, res, err := d.Core.CopyPageTree(ctx, in.PageID, in.FromLang, in.ToLang, in.Overwrite)
	if err != nil {
		return treeWriteOut{}, err
	}
	return treeWriteOut{WriteMeta: writeMeta(res), Tree: toTreeArg(tree.Ref), Version: tree.Hash, BlockCount: len(tree.Blocks)}, nil
}
