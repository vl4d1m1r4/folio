# Block duplicate, block names and saved patterns

## Why

Sites built in the block editor repeat the same designs. On the DMA site every
project appears as a hero slide and as a card in its category's row, and adding
a project means rebuilding those trees by hand: a slide is a container holding
a cover image, a caption container, a kicker, a title, a lead and a button.
In Layers every row shows only the block type, so the DMA home page reads as a
column of "Container, Container, Container…" and finding the right slide is
guesswork.

Success: adding a project to the DMA home page is "duplicate the slide, change
the photo, the words and the link", the Layers panel reads as "Hero / Slide Куќа
R13 / Slide Concept / …", and designs that repeat across pages can be saved
once and inserted anywhere on the same site.

## Goals

1. **Duplicate a block** (with everything inside it) in any builder.
2. **Name a block.** The name is for the admin only and is shown wherever the
   editor identifies blocks.
3. **Save a block as a pattern** and insert it in any builder of the same site,
   with a live preview on hover.

## Non-goals

- Moving patterns between sites (export/import). Patterns hold links to this
  site's uploads; another site would not have the photos.
- Linked patterns: changing or deleting a pattern never changes blocks already
  inserted from it. Inserted blocks are plain copies.
- Editing a pattern's content in place. To change one: insert it, edit it,
  save it as a new pattern, delete the old one.
- Duplicating whole pages (a likely follow-up for new project pages, separate
  feature).
- Showing names on the public site.

## Anti-goals

- Saving a pattern must never make a builder's own save fail (409 "modified by
  someone else").
- The preview must not run outside the sandbox: never `allow-same-origin`.

## Constraints (from the code)

- Blocks are stored as raw JSON (`json.RawMessage` for page sections; settings
  values are stored verbatim), so a new top-level block field survives saves
  without backend changes.
- Settings writes are guarded by `settings_updated_at` = `MAX(updated_at)` over
  **all** `site_settings` rows (`SetSettingIfFresh`, `GetSettingsMaxUpdatedAt`).
- Text lives in `translations[lang]` in home, article and product mode and in
  `config` in page mode (`usesTranslations`, `blockText.ts`); `translatedField`
  falls back to `config`.
- New blocks get ids from `uniqueId(type)` (`blockUtils.ts`).
- Palette groups are filtered per builder (`articleOnly`, `productOnly`,
  `catalogOnly`, `commerceOnly` in `LeftSidebar.tsx`).
- The canvas renders with `buildSrcdoc` / `renderBlocksHtml`
  (`iframeRenderer.ts`) in a `sandbox="allow-scripts"` iframe.
- Every builder page resets its blocks from the `["admin", "settings"]` query
  whenever it refetches (e.g. `HomeBuilderPage.tsx`:
  `useEffect(() => setBlocks(settings.home_sections), [settings])`). Anything
  that refetches or invalidates that query mid-edit wipes unsaved work.

## Approaches considered (patterns storage)

- **A. A settings key `block_patterns` (chosen).** Stored and fetched through
  the existing settings API; no migration, no new endpoints. The whole list is
  written at once, which suits dozens of patterns.
- B. A `block_patterns` table with CRUD endpoints. Sturdier for hundreds of
  patterns or many concurrent editors; costs a migration, endpoints and tests
  the need does not justify.
- C. Browser `localStorage`. Patterns would exist on one computer only.
  Rejected.

Preview, decided with the user: **a live preview on hover** (one at a time),
drawn with the canvas renderer. Rejected: a live thumbnail on every card (slow
with many photo-heavy patterns) and an image captured at save time (the
sandboxed canvas cannot be captured from outside; goes stale; bloats the
setting).

## Design

### 1. Block names

- Blocks get an optional top-level `name: string` next to `id` and `type`
  (`HomeBlock`, `PageBlock` and the renderer's `RenderBlock` types). Empty or
  missing means unnamed.
- Shown in place of the type label in: the Layers row (the type stays visible
  as the icon and as a muted tooltip), the canvas selection label
  (`.wysiwyg-label`) and the inspector header.
- Edited in two places: double-click a Layers row's label to rename inline
  (Enter saves, Escape cancels, empty clears), and a "Name" field at the top of
  the inspector for every block type.
- The site templates ignore it.

### 2. Duplicate

- A "Duplicate" icon button on every Layers row (next to visibility and
  delete), and Ctrl/Cmd+D for the selected block (not while typing in an input
  or contenteditable; prevents the browser's bookmark shortcut).
- The copy is a deep clone with a fresh `uniqueId(type)` for the block and
  every descendant, inserted directly after the original under the same parent
  (a slide copy lands after the slide), orders renormalised, and selected.
- A named block's copy is named "<name> copy"; unnamed stays unnamed.
- `elementId` is cleared on the copy and its descendants: HTML ids must stay
  unique, and the DMA rows use them as menu anchors (`#arhitektura`).
- Everything else (config, translations, visibility, animation, custom
  classes) is copied as is.

### 3. Saved patterns

**Storage.** New settings key `block_patterns`, added to `settingsKeys`:

```json
[{ "id": "pat-…", "name": "Project slide", "mode": "home",
   "created_at": "2026-12-10T12:00:00Z", "block": { …one block tree… } }]
```

`mode` records the builder it was saved from (for text conversion, below).
Absent setting = no patterns. It is not exposed through any public
`/config/*` endpoint and saving it does not rebuild the site.

**Concurrency.** `block_patterns` is excluded from `MAX(updated_at)` in both
`GetSettingsMaxUpdatedAt` and `SetSettingIfFresh`, so a pattern save never
makes a builder stale, and the admin writes it without a stamp. Every pattern
change (save, rename, delete) re-fetches the settings, applies the change to
the fresh list and writes it, so two edits in different tabs do not drop each
other except in a near-simultaneous race (accepted). Add a repository test for
the exclusion.

Patterns are read and written through their own query key
(`["admin", "block-patterns"]`, fetching `/admin/settings` and keeping only
`block_patterns`) and their own fetch for the read-modify-write. A pattern
change must never refetch or invalidate `["admin", "settings"]`: the builders
reset their blocks from that query and would drop unsaved work.

**Saving.** "Save as pattern" from the Layers row (icon) and from the
inspector. It asks for a name, prefilled with the block's name or its type
label. The stored tree is a deep copy of the block as it is in the editor
(including unsaved edits).

**Palette.** A "Saved" group at the top of the Add tab, shown when there is at
least one pattern usable in this builder. A pattern is usable when every block
in its tree is allowed where it sits, in the current builder. Top-level blocks
and blocks inside containers or slideshows follow the palette group rules
(e.g. product-family blocks only in the Product Layout builder, `cart-icon`
only while selling). Blocks inside their own `article-grid`/`article-card` or
`product-grid`/`product-card` are allowed wherever that grid or card is (the
same nesting rules as `canReceive` in `WysiwygShell.tsx`); otherwise a grid or
card saved from the Home builder would never appear there. *(Builder's call,
confirmed in review.)* Each item shows the name; on hover, a rename
and a delete button (delete asks to confirm).

**Inserting.** Click or drag, like the other palette items: into the selected
container (or the container under the drop point) when it can receive the
block's type, otherwise at the end of the page. The inserted tree gets fresh
ids everywhere; `elementId`s that already exist in the current tree are
cleared. Text conversion: inserting into page mode a pattern saved in a
translations mode merges `translations[activeLang]` (falling back to the
default language, then to any language present) into `config` and drops
`translations`; the other direction needs nothing because `translatedField`
falls back to `config`.

**Hover preview.** Hovering or keyboard-focusing a saved item for about 250 ms
opens a panel beside the left sidebar. It holds a `sandbox="allow-scripts"`
iframe whose `srcdoc` is `buildSrcdoc` for just that pattern with the current
theme, language, nav snapshot and custom code. The page is laid out at 1280px
wide and scaled down to the panel width (about 420px); the panel shows at most
about 320px of height and clips the rest. `--folio-vh` is set from the
editor's visible height (same rule as the canvas), so a full-screen slide
previews as one screen. The iframe takes no pointer events. Leaving the item
closes it; only one preview exists at a time.

## Left to the builder

- Icons, exact wording, the name prompt's form (inline field or small dialog).
- Drag support for patterns extends the palette drag events with an optional
  pattern id; the exact message shape is the builder's choice.
- Where the preview's width and scale constants live.
