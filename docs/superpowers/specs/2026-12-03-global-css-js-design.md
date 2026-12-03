# Global CSS & JavaScript — Design

Date: 2026-12-03
Status: Draft, awaiting approval

## Intent

Clients write raw HTML (with `class="..."`) inside text / rich-text blocks and need
small reusable styles and scripts for it. Today they hide a `<style>`/`<script>` in a
header block. That works on the public site but breaks the admin block editors: each
canvas renders only the tree being edited (a page, the home page, the article layout),
so the header's hidden stylesheet never loads and the preview diverges from the site.

Goal: one place in the admin to write global CSS and JS that applies identically on the
public site **and** in every block-editor canvas, so the hidden-div workaround can go.

## Goals

- A global stylesheet applied on the site and in every canvas (home, pages, header,
  footer, article layout).
- A global script for UI enhancements (accordions, tabs, counters…) that runs on the
  site and in the canvas, and keeps working as the canvas re-renders blocks.
- A "CSS classes" field on every block, so classes from the global stylesheet can be
  applied to whole blocks (containers, buttons, images…), not only to raw HTML in text.
- A site-only snippet for analytics / pixels / chat widgets that never runs in the canvas.
- Running client code in the canvas must not expose the admin session.

## Non-goals

- Keeping `class` attributes in **rich-text** (TipTap) blocks. TipTap strips unknown
  attributes on edit; clients put classed raw HTML in **text** blocks. Help text says so.
- Making arbitrary Tailwind classes work in the new class field (see "Block CSS classes").
- Client widgets being *interactive* inside the canvas. They render their initial state;
  clicks still select blocks. An "interact" preview toggle may come later.
- Moving the admin JWT from `localStorage` to an `HttpOnly` cookie. Agreed as a separate,
  later project (CSRF, `SameSite`, logout, 401 flow). The sandbox below is what makes this
  feature safe; the cookie is defense in depth.
- Per-page CSS/JS, versioning/history of the code, a syntax-highlighting editor, linting.

## Anti-goals

- The preview and the site getting the code by different paths (drift is the whole problem).
- Client code in the canvas being able to read the token or call `/api/v1/admin/*`.
- Client code breaking block selection, drag-and-drop or rich-text editing in the canvas.

## Approaches considered

- **A. Settings key, injected inline on both sides — chosen.** Stored in `site_settings`,
  served by a public endpoint, read by an Eleventy `_data` file, inlined by `base.njk`;
  the canvas receives the same strings. Same as every other setting, including rebuild.
- **B. Backend-served `/custom.css` / `/custom.js` files.** No rebuild on change and
  cacheable, but needs cache-busting and the canvas still needs inline injection for
  unsaved edits → two delivery paths, i.e. drift. Rejected.
- **C. Inside the theme JSON.** Least plumbing, but applying a bundled preset replaces the
  theme and would wipe the code; scripts aren't theme. Rejected.

## Design

### Data

One new settings key, `custom_code`, a JSON object (my call: one key instead of three,
since settings values are already JSON and it's saved as one unit):

```json
{ "css": "", "js": "", "site_html": "" }
```

| Field       | Content                        | Site | Canvas |
|-------------|--------------------------------|------|--------|
| `css`       | Plain CSS                      | yes  | yes    |
| `js`        | Plain JavaScript (no tags)     | yes  | yes (sandboxed) |
| `site_html` | Raw HTML snippet (e.g. `<script async src=…>` from an analytics vendor) | yes | **no** |

`site_html` is HTML, not JS, because vendor snippets are pasted as HTML with `<script>`
tags (my call). Missing key ⇒ all empty; no seeding or migration needed.

### Backend

- Add `"custom_code"` to `settingsKeys` in `backend/internal/api/handlers/settings.go`, so
  the existing `GET/PUT /api/v1/admin/settings` (with `SetSettingIfFresh` / 409) handle it.
- New public `GET /api/v1/config/custom-code` returning `{css, js, site_html}` (empty
  strings when unset). Registered next to the other `/config/*` routes in `main.go`.

### Site

- New `site/src/_data/customCode.js` fetching `/api/v1/config/custom-code`, same pattern
  and fallback as the other `_data` files (empty strings if the backend fails).
- `<style id="folio-custom-css">` goes in `<head>` **after** `tailwind.css` and the
  `folio-theme` tag, so it can override Tailwind and use `var(--color-*)` etc. The theme
  tag is appended at `</head>` by the transform in `eleventy.config.js`, so the custom CSS
  is appended by that same transform, after the theme (my call), not written in `base.njk`.
- `base.njk`:
  - Before `</body>`, after the bundled `site-assets` scripts:
    1. `site_html`, verbatim.
    2. `js` in `<script id="folio-custom-js">`.
    3. A small bootstrap that dispatches `document.dispatchEvent(new Event('folio:render'))`
       once on `DOMContentLoaded` (or immediately if already loaded).
- Escaping: inject with `| safe`. In `css` replace `</style` → `<\/style`; in `js`
  replace `</script` → `<\/script`, so content can't close its own tag. `site_html` is raw
  by definition.

### Script contract (`folio:render`)

Client scripts are written as:

```js
document.addEventListener('folio:render', () => { /* (re)initialise widgets */ });
```

The event fires once on the site after load, and in the canvas after load **and after
every block update**. Same script, same behaviour in both. Init code should be idempotent
(the canvas replaces block HTML, so old nodes are gone; listeners on `document` must not
be re-added each time — documented in the admin help text).

### Canvas sandbox

The canvas iframe (`Canvas.tsx`) gets `sandbox="allow-scripts"` — **without**
`allow-same-origin`. It then has an opaque origin: no `localStorage`, no access to the
parent, no credentialed same-origin requests to the admin API. This is the security
boundary for running client JS in the editor.

Required changes so the editor keeps working:

- **Palette drop** (`Canvas.tsx` ~L298) reads `iframe.contentDocument.elementFromPoint`,
  which is no longer accessible. Replace with a message round-trip: parent posts
  `{type:'hitTest', x, y}`; the iframe script answers `{type:'hitTestResult', id}` with the
  closest `[data-wysiwyg-id]`; parent then calls `onPaletteDrop`.
- **Message handler** (`Canvas.tsx` `onMessage`): accept only messages where
  `e.source === iframeRef.current?.contentWindow`. With the sandbox, client code in the
  iframe can still post the editor's own message types (`deleteSelected`, `content`…);
  that only affects the draft being edited, which the admin then sees and can discard, so
  it's accepted as a known limit.
- **Everything else** already goes through `postMessage(…, "*")` and keeps working.
  Asset URLs in the srcdoc are already absolute (`location.origin/...`); relative
  `/uploads/...` URLs resolve against the parent's base URL. Builder must verify in the
  browser that stylesheets, images, Google fonts, `animations.js` and `slideshow.js` still
  load in the sandboxed frame, and that rich-text editing, selection, reorder and
  drag-into-container still work.

### Canvas injection

- `buildSrcdoc` takes the `custom_code` values:
  - `<style id="folio-custom-css">` placed after `tailwind.css` + theme
    (`wysiwyg-theme-vars` is appended late; keep custom CSS after it) but **before** the
    editor-chrome styles. The canvas's single `<style>` block today mixes editor chrome
    (selection outlines, drop hints) with site-mirroring rules (`.prose`, `.h-screen` cap,
    slideshow): split it so site-mirroring rules come before the client CSS and only the
    chrome comes after (my call), so client CSS can't hide editor chrome.
  - `js` in a `<script>` after the editor interaction script, wrapped in `try/catch`
    (errors go to the console; the editor script keeps running).
  - `site_html` is **not** injected.
- After the initial render and after each `updateBlocks` message, the iframe script
  dispatches `folio:render` (also wrapped so a throwing listener doesn't break updates).
- **Inline editing vs. client DOM changes.** Inline text editing saves `el.innerHTML` on
  blur, and client JS may have mutated that DOM (classes, wrappers, counter values). When
  a block enters inline editing, the iframe first restores that block's clean rendered
  HTML (from the last `updateBlocks` payload), then enables `contenteditable`, so only the
  user's edits are saved (my call).
- Source of the values: the canvas reads `custom_code` from the admin settings query
  (`["admin", "settings"]`), so all editors get it without a new fetch.
- Updates: a CSS change posts `{type:'updateCustomCss', css}` (swap the style tag's text);
  a JS change rebuilds the srcdoc (re-runs the script cleanly). In practice code is edited
  on the Settings page, so editors pick up the saved values when they open.

### Block CSS classes

- New block config field `customClass` (string, space-separated class names), edited in
  the shared **Advanced** section of `blockShared.tsx`, between Element ID and Custom CSS.
  Label "CSS classes", placeholder e.g. `card-soft highlight`.
- Applied to the block's **outermost element** (the same element that receives
  `elementId`), appended to its existing classes. That covers every template in
  `site/src/_includes/partials/blocks/*.njk` (both the `_inContainer` and standalone
  branches where a template has two) and every matching spot in `iframeRenderer.ts`.
  Partials that merge into another template (e.g. `article-tag`, `article-excerpt` →
  `text.njk`) inherit it through the merged config.
- Value is trimmed and escaped as an attribute (Nunjucks autoescape on the site, `escAttr`
  in the canvas). No other validation.
- **Tailwind caveat:** classes are not added to the Tailwind safelist. Only classes defined
  in the global CSS (or already in the built `tailwind.css`) take effect. Help text:
  "Use classes defined in Settings → Custom Code."

### Admin UI

- New Settings tab **"Custom Code"** (my call) with three monospace textareas:
  Global CSS, Global JavaScript (site + editor preview), Site-only HTML (analytics,
  tracking, widgets). Each with one line of help text; the JS field explains the
  `folio:render` contract with a 3-line example, and notes that widgets show their initial
  state in the editor and that classed HTML belongs in text blocks (rich-text drops
  classes). The JS and Site-only HTML fields carry a warning: "Runs on your public site
  with full access to the page. Only paste code you trust."
- Saves through the existing settings save flow (with `settings_updated_at`), and shows
  the same "applies after saving and rebuilding" note as other site settings.

## Known limits (accepted)

- **Site scripts share the admin's origin.** The public site and `/admin` are served from
  one origin, so `js` and `site_html` can read the `localStorage` token (and, after a
  cookie migration, could still make same-origin admin calls) when a logged-in admin
  visits the site. Hidden header scripts have the same exposure today. Accepted with the
  warning above; the real fix is serving the admin on a separate origin.
- Client code inside the canvas can post the editor's own message types; that only
  affects the open draft.

## What's left to the builder

- Exact help-text wording and textarea sizes.
- Whether the public endpoint lives in an existing handler or a new method.
- Test shape (backend test for the endpoint/key; manual browser check for the canvas).

## Follow-ups (separate work)

- Move the admin JWT to an `HttpOnly` cookie.
- Serve the admin on a separate origin (closes the site-script exposure above).
- Keep `class` attributes in rich-text blocks (TipTap extension).
- An "interact" mode for client widgets in the canvas.
