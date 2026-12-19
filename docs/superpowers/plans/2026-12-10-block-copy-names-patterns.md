# Block Duplicate, Names and Saved Patterns Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** In every block builder, blocks can be duplicated, named, and saved as patterns that are inserted from a "Saved" palette group with a live hover preview.

**Architecture:** Pure block-tree logic (clone, duplicate, insert preparation, usability) lives in a new dependency-free module tested with `node --test`. The editor shell (`WysiwygShell.tsx`), shared by every builder, wires it to Layers, the inspector, the canvas and the palette. Patterns are the settings key `block_patterns`, kept out of the settings concurrency stamp, read and written through their own query key.

**Tech Stack:** React 19 + TypeScript + TanStack Query (admin), Go + SQLite (backend), Node's built-in test runner with type stripping for the new admin tests.

**Spec:** `docs/superpowers/specs/2026-12-10-block-copy-names-patterns-design.md`

## Global Constraints

- Block names are a top-level optional `name: string` on a block; site templates ignore it.
- Settings key `block_patterns` = `[{ id, name, mode, created_at, block }]`, `mode` ∈ `"home" | "page" | "article" | "product"`; absent = no patterns.
- `block_patterns` never counts towards `settings_updated_at` (`MAX(updated_at)`), and pattern changes never refetch or invalidate `["admin", "settings"]`; patterns use `["admin", "block-patterns"]`.
- A copy named `X` is named `X copy`; unnamed stays unnamed. Copies get fresh ids for every block and lose `config.elementId`.
- The preview iframe is `sandbox="allow-scripts"`, never `allow-same-origin`, laid out 1280px wide, scaled to ~420px, at most ~320px tall shown, opened after ~250 ms of hover or focus, no pointer events.
- Conventional Commits; scopes `admin`, `backend`.

## Review Focus

1. Save a pattern, then "Save & Rebuild" the same builder: no 409, and unsaved edits made before the pattern save are still on the canvas. (Task 1 test; Task 5 verification.)
2. Duplicate a section that carries a menu anchor (`elementId`, e.g. `arhitektura`): the copy has no anchor, the original keeps it, and every id in the tree stays unique. (Task 2 test.)
3. A pattern saved in the Home builder (text in `translations.mk`) inserted into a page (text in `config`): the Macedonian text shows. (Task 2 test.)
4. Ctrl/Cmd+D while typing in an inspector field or editing text on the canvas: no duplicate, and the browser bookmark dialog never opens when a block is selected. (Task 4 verification.)
5. A pattern holding a `product-grid` with its `product-card` and `product-title` children: listed in the Home builder while the catalog is on, hidden while it is off. (Task 2 test; Task 6 verification.)

---

### Task 1: Keep `block_patterns` out of the settings stamp

**Files:**
- Modify: `backend/internal/models/repository.go:744-785` (`GetSettingsMaxUpdatedAt`, `SetSettingIfFresh`)
- Modify: `backend/internal/api/handlers/settings.go:37` (`settingsKeys`)
- Test: `backend/internal/models/repository_concurrency_test.go`

**Interfaces:**
- Produces: settings key `"block_patterns"` accepted by `PUT /admin/settings` and returned by `GET /admin/settings`; its writes never change `settings_updated_at`.

- [ ] **Step 1: Write the failing test** `TestSettingsStamp_IgnoresBlockPatterns` in `repository_concurrency_test.go`: write `home_sections` with `SetSettingIfFresh(ctx, "home_sections", "[]", "")`, read `stamp, _ := repo.GetSettingsMaxUpdatedAt(ctx)`, then set `block_patterns` with an `updated_at` of `'2999-01-01 00:00:00'` through `repo.db.ExecContext` (an `INSERT … ON CONFLICT` like the repository's). Assert `GetSettingsMaxUpdatedAt` still returns `stamp`, and `SetSettingIfFresh(ctx, "home_sections", "[1]", stamp)` returns `nil`.
- [ ] **Step 2: Run it and see it fail**
  Run: `cd backend && go test ./internal/models -run TestSettingsStamp_IgnoresBlockPatterns`
  Expected: FAIL (the stamp is `2999-01-01 00:00:00`, or `ErrStaleWrite`).
- [ ] **Step 3: Implement.** Add `const blockPatternsKey = "block_patterns"` in `repository.go` (doc comment: patterns are editor data, saved mid-edit; they must not make a builder's save stale), and make both `MAX(updated_at)` queries `… FROM site_settings WHERE key <> ?` with that key. Add `"block_patterns"` to `settingsKeys`.
- [ ] **Step 4: Run the backend tests**
  Run: `cd backend && go vet ./... && go test ./...`
  Expected: all `ok`.
- [ ] **Step 5: Commit** `feat(backend): accept block_patterns and keep it out of the settings stamp`

### Task 2: Block-tree logic and the admin test runner

**Files:**
- Create: `admin/src/components/admin/wysiwyg/blockTree.ts` (only `import type`; no React, no runtime imports, so Node can run it)
- Create: `admin/tests/blockTree.test.ts`
- Modify: `admin/package.json` (`"test": "node --test tests/"`)
- Modify: `.github/workflows/ci.yml` (Admin job: `npm test` after `npm ci`)
- Modify: `CLAUDE.md` (Commands: admin `npm test` runs `node --test` on `admin/tests/`; drop "there are no admin tests")

**Interfaces:**
- Produces (all exported from `blockTree.ts`):
  - `interface TreeBlock { id: string; type: string; name?: string; visible?: boolean; order?: number; config: Record<string, unknown>; translations?: Record<string, Record<string, unknown>>; children?: TreeBlock[] }`
  - `type NewId = (type: string) => string`
  - `cloneWithFreshIds<T extends TreeBlock>(block: T, newId: NewId, keepElementId?: (id: string) => boolean): T` — deep copy; every block gets `newId(type)`; `config.elementId` removed unless `keepElementId(id)` is true.
  - `duplicateInTree<T extends TreeBlock>(blocks: T[], id: string, newId: NewId): { blocks: T[]; copyId: string } | null` — copy inserted right after the original under the same parent, `order` renumbered 0..n-1 among those siblings, name `"<name> copy"`; `null` when `id` is not found.
  - `collectElementIds(blocks: TreeBlock[]): Set<string>`
  - `toPageText<T extends TreeBlock>(block: T, lang: string, defaultLang: string): T` — per block, merges `translations[lang]`, else `translations[defaultLang]`, else the first language present, over `config`; drops `translations`; recursive.
  - `prepareForInsert<T extends TreeBlock>(block: T, opts: { targetMode: BuilderMode; lang: string; defaultLang: string; existing: TreeBlock[]; newId: NewId }): T` — `cloneWithFreshIds` keeping elementIds absent from `existing`, then `toPageText` when `targetMode === "page"`.
  - `isPatternUsable(block: TreeBlock, allowedAtTop: (type: string) => boolean): boolean` — the root and blocks under `container`/`slideshow` must pass `allowedAtTop`; children of `article-grid`/`article-card` may be `article-card` or `article-*`, children of `product-grid`/`product-card` may be `product-card` or `product-*`, and their own children follow the same rule.
- Consumes: `BuilderMode` from `./blockText` (type import).

- [ ] **Step 1: Write the failing tests** in `admin/tests/blockTree.test.ts` (import from `../src/components/admin/wysiwyg/blockTree.ts`; ids from a counter `newId = (t) => \`${t}-n${++i}\``):
  - `cloneWithFreshIds gives every block a new id and drops elementId`: a container `{id:"c", config:{elementId:"arhitektura"}}` with two text children → no id equals an original, all ids distinct, no `config.elementId` anywhere, child count and child `config.content` unchanged.
  - `duplicateInTree inserts the copy after the original among its siblings`: a slideshow with slides `a, b, c` (orders 0,1,2) → duplicating `b` gives slide types/ids order `a, b, <copy>, c`, orders `0,1,2,3`, `copyId` is the third slide's id; the root array is unchanged in length.
  - `duplicateInTree names copies`: `name: "Slide Куќа R13"` → copy `name === "Slide Куќа R13 copy"`; an unnamed block's copy has no `name`.
  - `duplicateInTree returns null for an unknown id`.
  - `toPageText moves the active language's text into config`: `{config:{tag:"h2"}, translations:{mk:{content:"Куќа R13"}, en:{content:"House"}}}` with `lang "mk"` → `config` equals `{tag:"h2", content:"Куќа R13"}` and `translations` is absent; with `lang "de"`, `defaultLang "en"` → `content === "House"`.
  - `prepareForInsert keeps an elementId only if it is unused`: pattern root `elementId "konkursi"`, `existing` containing a block with `elementId "konkursi"` → cleared; with empty `existing` → kept.
  - `isPatternUsable follows the palette rules at the top and nesting inside grids`: `allowedAtTop` = everything except `product-*` and `article-*` family types → a `product-grid` > `product-card` > `product-title` tree is usable; a `container` > `product-title` tree is not; with `allowedAtTop` rejecting `product-grid` the grid tree is not usable.
- [ ] **Step 2: Run them and see them fail**
  Run: `cd admin && node --test tests/`
  Expected: FAIL (module not found).
- [ ] **Step 3: Implement `blockTree.ts`** to the signatures above. Never mutate inputs.
- [ ] **Step 4: Run the tests and the type check**
  Run: `cd admin && npm test && npm run build`
  Expected: all tests pass; build succeeds.
- [ ] **Step 5: Commit** `feat(admin): block-tree helpers for duplicate and patterns, with node tests`

### Task 3: Block names

**Files:**
- Modify: `admin/src/api/types.ts` (`PageBlock`, `HomeBlock`: `name?: string`)
- Modify: `admin/src/components/admin/wysiwyg/blockUtils.ts` (`AnyBlock`: `name?: string`; export `uniqueId`)
- Modify: `admin/src/components/admin/wysiwyg/iframeRenderer.ts` (`RenderBlock.name`; in `blockToHtml`, a named block's first `<span class="wysiwyg-label">…</span>` shows the escaped name)
- Modify: `admin/src/components/admin/wysiwyg/LeftSidebar.tsx` (`LayerRow`: shows `block.name` if set, else the type label; the type label becomes the row's `title`; double-click the label → inline input, Enter saves, Escape cancels, blur saves, empty clears; new prop `onRename(id, name)` through `LayersTab` and `LeftSidebar`)
- Modify: `admin/src/components/admin/wysiwyg/InspectorPanel.tsx` (header shows the name when set; a "Name" text field at the top for every block, placeholder = type label; new prop `onRename`)
- Modify: `admin/src/components/admin/wysiwyg/WysiwygShell.tsx` (`renameBlock(id: string, name: string)`: trims, `""` removes the field, commits via `patchBlocks`)

**Interfaces:**
- Produces: `renameBlock(id, name)` in the shell; `onRename: (id: string, name: string) => void` props on `LeftSidebar` and `InspectorPanel`; exported `uniqueId(type: BlockType): string` from `blockUtils.ts`.

- [ ] **Step 1: Implement the changes above.** The canvas label replacement only touches the first label in the block's own HTML (its children render after it); check that on a container and on a slideshow.
- [ ] **Step 2: Type check**
  Run: `cd admin && npm test && npm run build` — Expected: pass.
- [ ] **Step 3: Verify on the DMA instance** (`FOLIO_LOCAL_DIR=.local-dma FOLIO_LOCAL_PORT=18180 FOLIO_LOCAL_COMMERCE=0 scripts/local-instance.sh start`, admin `/admin/home-builder`, login `admin`/`local-admin`) with Playwright: rename the first hero slide in Layers to "Slide Куќа R13" by double-click + typing + Enter → the Layers row, the canvas label of the selected slide and the inspector header show it; clear it in the inspector's Name field → the row shows "Container" again; "Save & Rebuild", reload → the name persists; the built `/mk/` HTML contains no "Slide Куќа R13".
- [ ] **Step 4: Commit** `feat(admin): name blocks in Layers and the inspector`

### Task 4: Duplicate

**Files:**
- Modify: `admin/src/components/admin/wysiwyg/WysiwygShell.tsx` (`duplicateBlock(id)` using `duplicateInTree(anyBlocks(), id, uniqueId)`, commit, select `copyId`; Ctrl/Cmd+D in the existing keydown handler, with the same input/contenteditable guard, `preventDefault` whenever a block is selected)
- Modify: `admin/src/components/admin/wysiwyg/LeftSidebar.tsx` (a "Duplicate" icon button on every row, next to visibility and delete, `title="Duplicate (Ctrl+D)"`; prop `onDuplicate(id)`)

**Interfaces:**
- Consumes: `duplicateInTree`, `NewId` (Task 2); `uniqueId` (Task 3).
- Produces: `duplicateBlock(id: string)` in the shell.

- [ ] **Step 1: Implement.** The canvas's own keydown (inside the iframe) must also forward Ctrl/Cmd+D like it forwards Delete (`deleteSelected`): add a `duplicateSelected` message, ignored while a text block is being edited.
- [ ] **Step 2: Type check** — `cd admin && npm test && npm run build`, pass.
- [ ] **Step 3: Verify on the DMA instance** with Playwright: select hero slide 1, press Ctrl+D (focus on the canvas, then on Layers) → 7 slides, the copy is slide 2 and selected, the canvas shows it; Duplicate button on the "arhitektura" section row → the copy exists and the built page after "Save & Rebuild" has exactly one `id="arhitektura"`; with the cursor in the inspector's Name field, Ctrl+D adds nothing. Restore the home layout afterwards (rerun `.local-dma/build/build_dma.py`).
- [ ] **Step 4: Commit** `feat(admin): duplicate blocks from Layers or with Ctrl+D`

### Task 5: Pattern storage in the admin

**Files:**
- Create: `admin/src/api/blockPatterns.ts`
- Modify: `admin/src/api/types.ts` (`BlockPattern { id: string; name: string; mode: BuilderMode; created_at: string; block: HomeBlock | PageBlock }`; `AllSettings.block_patterns?: BlockPattern[] | null`)

**Interfaces:**
- Produces (from `blockPatterns.ts`):
  - `BLOCK_PATTERNS_KEY = ["admin", "block-patterns"] as const`
  - `useBlockPatterns(): { patterns: BlockPattern[]; save(name: string, mode: BuilderMode, block: AnyBlock): Promise<void>; rename(id: string, name: string): Promise<void>; remove(id: string): Promise<void> }`
  - Each mutation: `adminApi.getSettings()` → change the fresh `block_patterns` list → `adminApi.saveSettings({ block_patterns })` with no `settings_updated_at` → `queryClient.setQueryData(BLOCK_PATTERNS_KEY, list)`. Never touches `["admin", "settings"]`. `save` deep-copies the block; ids `pat-<random>`; `created_at` ISO time.

- [ ] **Step 1: Implement.**
- [ ] **Step 2: Type check** — `cd admin && npm test && npm run build`, pass.
- [ ] **Step 3: Commit** `feat(admin): store saved block patterns in their own query`

(Verified end to end in Task 6.)

### Task 6: Save, list and insert patterns

**Files:**
- Modify: `admin/src/components/admin/wysiwyg/LeftSidebar.tsx` (Layers row "Save as pattern" icon; Add tab "Saved" group first, listing `patterns.filter(p => isPatternUsable(p.block, allowedAtTop))`, items click-insert and drag like palette items, hover buttons rename (inline) and delete (confirm); `PalettePointDetail` gains `patternId?: string`)
- Modify: `admin/src/components/admin/wysiwyg/InspectorPanel.tsx` (a "Save as pattern" button at the bottom)
- Modify: `admin/src/components/admin/wysiwyg/WysiwygShell.tsx` (`insertPattern(pattern, targetId | null)`: `prepareForInsert` with the shell's mode, active and default language, current tree and `uniqueId`; into the target when it can receive the root type (reuse the `canReceive` rule from `addBlock`, extracted to a function), else at the end; select the inserted root; the drop handler routes `patternId` here)
- Modify: `admin/src/components/admin/wysiwyg/Canvas.tsx` only if the hit-test message needs the pattern id passed through.

**Interfaces:**
- Consumes: `useBlockPatterns` (Task 5); `prepareForInsert`, `isPatternUsable` (Task 2); `uniqueId` (Task 3).
- Produces: `allowedAtTop(type)` in `LeftSidebar.tsx`, the predicate behind the palette group filter (`articleOnly`/`productOnly`/`catalogOnly`/`commerceOnly`), also used by the preview (Task 7) and nothing else.
- The save prompt: a small inline form (name field prefilled with the block name or type label, Save/Cancel); empty name disables Save.

- [ ] **Step 1: Implement.**
- [ ] **Step 2: Type check** — `cd admin && npm test && npm run build`, pass.
- [ ] **Step 3: Verify on the DMA instance** with Playwright:
  - In the Home builder, change a slide title on the canvas (do not save), save hero slide 1 as pattern "Project slide" → the "Saved" group lists it, the unsaved title change is still on the canvas, then "Save & Rebuild" succeeds (no 409).
  - Click "Project slide" with the hero slideshow selected → a new slide at the end, selected; drag it onto the canvas → inserted at the drop target.
  - Open a project page (`/admin/pages/1`): "Project slide" is listed; insert it → the Macedonian title "КУЌА R13" shows on the canvas.
  - Save a category row (`product`-free container) and confirm it is listed in the Header builder too; rename a pattern, reload → renamed; delete it (confirm) → gone.
  - Catalog check: with Settings → Shop catalog off, a pattern saved from a `product-grid` (create one temporarily in the Product Layout builder or via a `block_patterns` write) is not listed in the Home builder; with the catalog on it is.
  - Restore the instance's home layout and catalog setting afterwards.
- [ ] **Step 4: Commit** `feat(admin): save blocks as patterns and insert them from the palette`

### Task 7: Hover preview

**Files:**
- Create: `admin/src/components/admin/wysiwyg/PatternPreview.tsx`
- Modify: `admin/src/components/admin/wysiwyg/LeftSidebar.tsx` (hover/focus on a Saved item for 250 ms opens `<PatternPreview>` beside the sidebar; leaving or blurring closes it; one at a time)
- Modify: `admin/src/components/admin/wysiwyg/WysiwygShell.tsx` (pass what the preview needs: theme vars, custom code, nav snapshot, active language, mode, shop currency, category names; the same values it gives `Canvas`)

**Interfaces:**
- Consumes: `buildSrcdoc` (existing, `iframeRenderer.ts`); `prepareForInsert` (Task 2) so the preview shows the text the insert would.
- Produces: `PatternPreview({ pattern, anchorRect, viewportHeight, ...renderInputs })`.

- [ ] **Step 1: Implement.** The iframe is `sandbox="allow-scripts"`, 1280px wide, `transform: scale(420/1280)` with `transform-origin: top left`, inside a ~420×320 clipped panel, `pointer-events: none`; after it loads, post `{ type: "viewport", height }` with the editor's visible height (as `Canvas.tsx` does) so `vh` content previews as one screen.
- [ ] **Step 2: Type check** — `cd admin && npm test && npm run build`, pass.
- [ ] **Step 3: Verify on the DMA instance** with Playwright: hover "Project slide" → after ~250 ms a panel shows the slide with its photo, kicker, title and button in the DMA styles, one screen tall scaled; moving to another item replaces it; leaving closes it; Tab-focusing an item opens it; the panel's iframe has `sandbox="allow-scripts"` and no `allow-same-origin`.
- [ ] **Step 4: Commit** `feat(admin): preview saved patterns on hover`

### Task 8: Docs and full check

**Files:**
- Modify: `CLAUDE.md` (Block system paragraph: block `name` is admin-only; duplicate; `block_patterns` setting, excluded from `settings_updated_at`, `["admin","block-patterns"]` query, never invalidate `["admin","settings"]` from the editor)

- [ ] **Step 1: Update CLAUDE.md.**
- [ ] **Step 2: Full check**
  Run: `cd backend && go vet ./... && go test ./...`; `cd admin && npm test && npm run build`; `cd site && npm test`
  Expected: all pass.
- [ ] **Step 3: Commit** `docs: describe block names, duplicate and saved patterns`
