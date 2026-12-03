# Global CSS & JavaScript Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Admin-editable global CSS, global JS and a site-only HTML snippet that apply identically on the public site and in every block-editor canvas, plus a per-block "CSS classes" field.

**Architecture:** One `custom_code` settings key (`{css, js, site_html}`) served by a new public endpoint. The site reads it through a `_data` file and injects CSS via an Eleventy transform (after the theme) and JS/HTML at the end of `base.njk`. The canvas iframe is sandboxed (`allow-scripts` only), gets the same CSS/JS from the `["admin","settings"]` query, and fires a `folio:render` event after each render.

**Tech Stack:** Go/Echo/SQLite (backend), Eleventy 3 + Nunjucks (site), React 19 + TanStack Query (admin).

**Spec:** `docs/superpowers/specs/2026-12-03-global-css-js-design.md`

## Global Constraints

- Settings key name: `custom_code`; value shape exactly `{"css": string, "js": string, "site_html": string}`.
- Public endpoint: `GET /api/v1/config/custom-code`, always returns all three fields as strings (empty when unset/invalid).
- DOM ids: `folio-custom-css` (style), `folio-custom-js` (script). Event name: `folio:render` (dispatched on `document`).
- Escaping: in CSS replace `</style` → `<\/style` (case-insensitive); in JS replace `</script` → `<\/script` (case-insensitive). `site_html` is injected raw, site only, never in the canvas.
- Canvas iframe: `sandbox="allow-scripts"` and **never** `allow-same-origin`.
- Block field name: `customClass` (string). Applied wherever `elementId` is applied today, on the same element.
- Settings tab label: `Custom Code`. Warning copy (JS and Site-only HTML fields): "Runs on your public site with full access to the page. Only paste code you trust." Class-field help: "Use classes defined in Settings → Custom Code."
- No new npm or Go dependencies. Commits follow Conventional Commits with scopes `backend` / `site` / `admin`.
- Work on a feature branch (`feat/global-custom-code`), not `main`.

## Review Focus

1. **Code containing `</style>` / `</script>`** must not break out of its tag on the site or in the canvas — tested in Task 2 (node test) and checked in Task 5.
2. **Missing, `null`, non-JSON or partial `custom_code` in the DB** must yield empty strings, never a 500 or a broken build — Go test in Task 1; `_data` fallback in Task 2.
3. **Client JS that throws** must not stop the editor (selection, drag, inline edit) or the site's bundled scripts — try/catch wrapping in Task 5, manual check listed there.
4. **Client JS mutating a text block before inline edit** must not leak into saved content — clean-restore step in Task 5, manual check listed there.
5. **Theme change in the canvas after load** must keep custom CSS winning over theme vars and Tailwind — `updateTheme` insertion order in Task 5, manual check listed there.

---

### Task 1: Backend — `custom_code` setting and public endpoint

**Files:**
- Modify: `backend/internal/api/handlers/settings.go:29-41` (add key)
- Modify: `backend/internal/api/handlers/public.go` (new method next to `GetThemeConfig`)
- Modify: `backend/cmd/server/main.go:~283` (route)
- Create: `backend/internal/api/handlers/public_custom_code_test.go`

**Interfaces:**
- Produces: `func (h *PublicHandler) GetCustomCode(c echo.Context) error` → JSON `{"css":"","js":"","site_html":""}`; `"custom_code"` accepted by `GET/PUT /api/v1/admin/settings`.

- [ ] **Step 0: Create branch and commit the spec + plan**

```bash
git checkout -b feat/global-custom-code
git add docs/superpowers/specs/2026-12-03-global-css-js-design.md docs/superpowers/plans/2026-12-03-global-css-js.md
git commit -m "docs: add global css/js design and plan"
```

- [ ] **Step 1: Write the failing tests** in `public_custom_code_test.go` (setup: `db.Open(":memory:")`, `models.NewRepository`, `NewPublicHandler(repo, &config.Config{})`, `httptest` GET):

```go
func TestGetCustomCode_Unset(t *testing.T)        // body == {"css":"","js":"","site_html":""}
func TestGetCustomCode_Stored(t *testing.T)       // SetSetting("custom_code", `{"css":"a{}","js":"x()","site_html":"<b>"}`) → same three values
func TestGetCustomCode_Partial(t *testing.T)      // `{"css":"a{}"}` → css "a{}", js "", site_html ""
func TestGetCustomCode_Invalid(t *testing.T)      // "not json" and "null" → all three "" with 200
func TestGetCustomCode_DropsUnknown(t *testing.T) // `{"css":"a","evil":1}` → response has exactly keys css, js, site_html
func TestSettingsKeys_IncludesCustomCode(t *testing.T) // slices.Contains(settingsKeys, "custom_code")
```

Decode the response into `map[string]any` and assert exact keys/values; assert `rec.Code == 200` in every case.

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd backend && go test ./internal/api/handlers -run 'CustomCode' -v`
Expected: FAIL (`h.GetCustomCode undefined`).

- [ ] **Step 3: Implement**
  - Add `"custom_code"` to `settingsKeys`.
  - `GetCustomCode`: read the setting, unmarshal into `struct{ CSS string \`json:"css"\`; JS string \`json:"js"\`; SiteHTML string \`json:"site_html"\` }`; on read error → `respondError(500)`; on empty/invalid JSON → zero struct; always `c.JSON(200, s)`.
  - Register `api.GET("/config/custom-code", publicH.GetCustomCode)` with the other `/config/*` routes.

- [ ] **Step 4: Run tests and vet**

Run: `cd backend && go test ./... && go vet ./...`
Expected: PASS, no vet output.

- [ ] **Step 5: Commit**

```bash
git add backend/
git commit -m "feat(backend): add custom_code setting and public endpoint"
```

---

### Task 2: Site — inject global CSS, JS and site-only HTML

**Files:**
- Create: `site/lib/customCode.js` (pure helpers)
- Create: `site/lib/customCode.test.js` (`node:test`, no deps)
- Create: `site/src/_data/customCode.js`
- Modify: `site/eleventy.config.js` (new transform registered **after** `theme-inject`)
- Modify: `site/src/_includes/layouts/base.njk:35-43`

**Interfaces:**
- Consumes: `GET /api/v1/config/custom-code` (Task 1).
- Produces:
  - `site/lib/customCode.js`: `export function escapeStyleContent(css: string): string`, `export function escapeScriptContent(js: string): string`, `export async function fetchCustomCode(backendUrl: string): Promise<{css, js, site_html}>` (returns empty strings on any failure, logs a `[folio]` warning like other `_data` files).
  - `_data/customCode.js` default export → `fetchCustomCode(BACKEND_URL)` with JS already passed through `escapeScriptContent`.
  - Global template data `customCode` = `{css, js, site_html}`.

- [ ] **Step 1: Write the failing tests** (`site/lib/customCode.test.js`):

```js
test("escapeStyleContent neutralises closing style tag", () => {
  assert.equal(escapeStyleContent("a{}</style><script>x</script>"), "a{}<\\/style><script>x</script>");
  assert.equal(escapeStyleContent("</STYLE>"), "<\\/STYLE>");
});
test("escapeScriptContent neutralises closing script tag", () => {
  assert.equal(escapeScriptContent('s="</script>"'), 's="<\\/script>"');
  assert.equal(escapeScriptContent("</ScRiPt"), "<\\/ScRiPt");
});
test("escape helpers pass ordinary code through", () => {
  assert.equal(escapeStyleContent(".a>.b{color:red}"), ".a>.b{color:red}");
  assert.equal(escapeScriptContent("if(a<b){}"), "if(a<b){}");
});
test("fetchCustomCode returns empty strings when backend is unreachable", async () => {
  assert.deepEqual(await fetchCustomCode("http://127.0.0.1:1"), { css: "", js: "", site_html: "" });
});
```

- [ ] **Step 2: Run to verify failure**

Run: `cd site && node --test lib/`
Expected: FAIL (module not found).

- [ ] **Step 3: Implement the helpers and `_data/customCode.js`.** Coerce non-string fields to `""`.

- [ ] **Step 4: Run tests**

Run: `cd site && node --test lib/`
Expected: 4 passing.

- [ ] **Step 5: Wire the site output**
  - `eleventy.config.js`: add transform `"custom-css-inject"` registered after `theme-inject`. For `.html` outputs, fetch once (cached like `_cachedTheme`) via `fetchCustomCode`, and if `css` is non-empty insert `<style id="folio-custom-css">${escapeStyleContent(css)}</style>` immediately before `</head>`. Because it runs after `theme-inject`, it lands after `#folio-theme`.
  - `base.njk`, after `gallery.js` and before `{% block scripts %}`:
    1. `{{ customCode.site_html | safe }}`
    2. if `customCode.js`: `<script id="folio-custom-js">{{ customCode.js | safe }}</script>` (already escaped by the `_data` file)
    3. an inline bootstrap dispatching `folio:render` once: on `DOMContentLoaded`, or immediately if `document.readyState !== "loading"`.

- [ ] **Step 6: Verify against a running backend**

```bash
# backend running on :8080, admin token in $T
curl -s -X PUT localhost:8080/api/v1/admin/settings -H "Authorization: Bearer $T" -H 'Content-Type: application/json' \
  -d '{"custom_code":{"css":".zz-test{color:red}</style>","js":"window.__zz=1;\"</script>\"","site_html":"<meta name=zz-test>"}}'
cd site && npm run build
grep -o '<style id="folio-theme">' dist/index.html; grep -o '<style id="folio-custom-css">.zz-test{color:red}<\\/style>' dist/index.html
grep -c 'folio-custom-js' dist/index.html; grep -c 'name=zz-test' dist/index.html; grep -c 'folio:render' dist/index.html
```

Expected: theme tag found **before** the custom-css tag (check with `grep -n` offsets); each count ≥ 1; the build does not fail. Then clear the setting with `{"custom_code":{"css":"","js":"","site_html":""}}` and rebuild: no `folio-custom-css` / `folio-custom-js` tags.

- [ ] **Step 7: Commit**

```bash
git add site/lib site/src/_data/customCode.js site/eleventy.config.js site/src/_includes/layouts/base.njk
git commit -m "feat(site): inject global custom css, js and site-only html"
```

---

### Task 3: Admin — "Custom Code" settings tab

**Files:**
- Modify: `admin/src/api/types.ts:257-272` (`AllSettings`)
- Modify: `admin/src/pages/admin/SettingsPage.tsx` (`TABS`, local state, sync effect, `handleSave`, new `CustomCodeTab`)

**Interfaces:**
- Produces: `export interface CustomCode { css: string; js: string; site_html: string }` in `types.ts`; `AllSettings.custom_code: CustomCode | null`.

- [ ] **Step 1: Add the type** and `custom_code` to `AllSettings`.
- [ ] **Step 2: Add the tab.** Append `"Custom Code"` to `TABS`. Add `const [customCode, setCustomCode] = useState<CustomCode>({css:"",js:"",site_html:""})`, sync it in the existing `useEffect` when `settings.custom_code` is non-null, and send `custom_code: customCode` in `handleSave` (the existing Save & Rebuild flow, `settings_updated_at` included).
- [ ] **Step 3: Implement `function CustomCodeTab({ value, onChange }: { value: CustomCode; onChange: (v: CustomCode) => void })`**: three monospace `<textarea>`s (`spellCheck={false}`), styled like existing settings inputs:
  - **Global CSS** — help: applies to the site and every editor preview; loads after the theme so it can override it and use `var(--color-accent)` etc. Classed HTML belongs in text blocks (rich-text blocks drop classes).
  - **Global JavaScript** — help: runs on the site and in editor previews; widgets show their initial state in the editor. Example:
    ```js
    document.addEventListener("folio:render", () => {
      document.querySelectorAll(".my-widget").forEach(init);
    });
    ```
  - **Site-only HTML** — help: analytics, tracking pixels, chat widgets; pasted as-is before `</body>`; never runs in the editor.
  - The warning copy from Global Constraints under the JS and Site-only HTML fields.
- [ ] **Step 4: Verify**

Run: `cd admin && npm run build` → exit 0.
Manual: open Settings → Custom Code, type in each field, Save & Rebuild, reload: values persist; `GET /api/v1/config/custom-code` returns them.

- [ ] **Step 5: Commit**

```bash
git add admin/src/api/types.ts admin/src/pages/admin/SettingsPage.tsx
git commit -m "feat(admin): add custom code settings tab"
```

---

### Task 4: Admin — sandbox the canvas iframe

**Files:**
- Modify: `admin/src/components/admin/wysiwyg/Canvas.tsx` (iframe attrs ~L348, `onMessage` ~L187, `handlePaletteDrop` ~L289-313)
- Modify: `admin/src/components/admin/wysiwyg/iframeRenderer.ts` (`buildInteractionScript` message listener ~L1794)

**Interfaces:**
- Produces messages: parent → iframe `{type:"hitTest", x:number, y:number, dropType:string}`; iframe → parent `{type:"hitTestResult", id:string|null, dropType:string}`.

- [ ] **Step 1: Sandbox.** Add `sandbox="allow-scripts"` to the `<iframe>`.
- [ ] **Step 2: Source check.** At the top of `onMessage`: `if (e.source !== iframeRef.current?.contentWindow) return;`.
- [ ] **Step 3: Replace the `contentDocument` hit test.** `handlePaletteDrop` posts `hitTest` with iframe-relative `x`, `y` and the current `paletteDragType`; the iframe answers with the closest `[data-wysiwyg-id]` at `elementFromPoint(x, y)`; `onMessage` handles `hitTestResult` by calling `onPaletteDrop(msg.dropType, msg.id)`. No remaining `contentDocument` use in `Canvas.tsx` (`grep -n contentDocument` → nothing).
- [ ] **Step 4: Verify**

Run: `cd admin && npm run build` → exit 0.
Manual, in each of Home, Page, Header, Footer and Article-layout builders: tailwind styles, theme colors, Google fonts, uploaded images, slideshow and animations render; click-select, drag reorder, drag into container, palette drop onto a block and onto empty space, text inline edit, rich-text overlay and Delete all work. In devtools console inside the iframe: `localStorage` throws a `SecurityError`; `fetch('/api/v1/admin/settings')` does not return settings.

- [ ] **Step 5: Commit**

```bash
git add admin/src/components/admin/wysiwyg/Canvas.tsx admin/src/components/admin/wysiwyg/iframeRenderer.ts
git commit -m "fix(admin): sandbox the block editor canvas iframe"
```

---

### Task 5: Admin — custom CSS/JS in the canvas

**Files:**
- Modify: `admin/src/components/admin/wysiwyg/iframeRenderer.ts` (`buildSrcdoc`, `<style>` block L73-140, `buildInteractionScript`)
- Modify: `admin/src/components/admin/wysiwyg/Canvas.tsx` (new prop, effects)
- Modify: `admin/src/components/admin/wysiwyg/WysiwygShell.tsx` (pass-through prop)
- Modify: `admin/src/pages/admin/{HomeBuilderPage,PageEditPage,HeaderBuilderPage,FooterBuilderPage,ArticleBuilderPage}.tsx` (pass `settings?.custom_code`)

**Interfaces:**
- Consumes: `CustomCode` (Task 3), sandboxed iframe (Task 4).
- Produces: `buildSrcdoc(blocks, themeVars, activeLang, mode, navSnapshot, articleCtx, customCode?: CustomCode)`; `CanvasProps.customCode?: CustomCode`; `WysiwygShellProps.customCode?: CustomCode`; message `{type:"updateCustomCss", css:string}`.

- [ ] **Step 1: Split the canvas styles.** In `buildSrcdoc` replace the single `<style>` with three tags, in order: `<style id="wysiwyg-site-mirror">` (theme vars, `body`, `.prose*`, contact/gallery grids, `.h-screen` cap, all `.slideshow-*`, the `.anim-child` rule), then `<style id="folio-custom-css">` (escaped CSS, may be empty), then `<style id="wysiwyg-chrome">` (every `[data-wysiwyg-id]`, `.wysiwyg-*`, `[contenteditable]`, `[data-wysiwyg-content-id]`, `#wysiwyg-root-dropzone`, `.block-placeholder*`, and the `a,button { pointer-events:none }` / slideshow `pointer-events:auto` pair). Add a local `escapeStyleContent` / `escapeScriptContent` with the same behaviour as `site/lib/customCode.js`.
- [ ] **Step 2: Fix `updateTheme` ordering.** When the iframe creates `#wysiwyg-theme-vars`, insert it **before** `#folio-custom-css` (`document.head.insertBefore`) instead of appending.
- [ ] **Step 3: Client JS + `folio:render`.** After the interaction `<script>`, add `<script id="folio-custom-js">try{…escaped js…}catch(e){console.error('[folio custom js]',e)}</script>` (omit when `js` is empty), then a script that dispatches `folio:render`. In the `updateBlocks` handler, after `bindInteractions()` and the anim/slideshow re-inits, dispatch `folio:render` inside try/catch. `site_html` is never used in the canvas.
- [ ] **Step 4: Clean restore before inline edit.** In `bindInteractions`, for each `[data-wysiwyg-content-id]` store `el.__folioClean = el.innerHTML` **before** `folio:render` fires; in its `dblclick` handler set `el.innerHTML = el.__folioClean` before `contenteditable="true"` (then place the caret as today). After `setContent` updates an element, refresh its `__folioClean`.
- [ ] **Step 5: Plumb the prop.** Pages pass `customCode={settings?.custom_code ?? undefined}` → `WysiwygShell` → `Canvas` → `buildSrcdoc`. In `Canvas`: an effect on `customCode?.css` posts `updateCustomCss` (iframe sets `#folio-custom-css` textContent, creating it before `#wysiwyg-chrome` if missing); an effect on `customCode?.js` (skip the first run) rebuilds the srcdoc (reset `initialSrcdocRef` and force the iframe to reload) so the script re-runs from scratch.
- [ ] **Step 6: Verify**

Run: `cd admin && npm run build` → exit 0.
Manual (set via Settings → Custom Code, then open each builder):
  - CSS `.zz{color:red}` + text block `<p class="zz">x</p>` → red in canvas and on the built site.
  - CSS `[data-wysiwyg-id]{outline:none!important}` → selection outline still visible (chrome wins).
  - Change a theme color in Settings, reopen a builder → a custom-CSS rule overriding `--color-accent` still wins.
  - JS `throw new Error("boom")` → console shows `[folio custom js]`, editor fully works.
  - JS `document.addEventListener('folio:render',()=>document.querySelectorAll('.zz').forEach(e=>e.dataset.n=(+e.dataset.n||0)+1))` → `data-n` increments on each block edit; double-click edit that text and blur → saved content has no `data-n`.
  - CSS `</style><h1>broken</h1>` → no stray heading in canvas.
  - Site-only HTML `<script>console.log('site-only')</script>` → not logged in the canvas.

- [ ] **Step 7: Commit**

```bash
git add admin/src
git commit -m "feat(admin): apply global custom css and js in the block editor canvas"
```

---

### Task 6: Block "CSS classes" field

**Files:**
- Modify: `admin/src/components/admin/wysiwyg/InspectorShared.tsx` (new `CustomClassSection` after `ElementIdSection`)
- Modify: every inspector rendering `<ElementIdSection>` (`ImageInspector`, `ContactFormInspector`, `TextInspector`, `ButtonInspector`, `ArticleFieldInspector`, `TemplateInspector`) — render `<CustomClassSection>` right after it
- Modify: `admin/src/components/admin/blockShared.tsx:~1172-1200` (container Advanced section: field between Element ID and Custom CSS)
- Modify: `admin/src/components/admin/wysiwyg/iframeRenderer.ts` (every place `idAttr`/`elementId` is built)
- Modify: every `site/src/_includes/partials/blocks/*.njk` that reads `elementId` (both `_inContainer` and standalone branches)

**Interfaces:**
- Produces: `export function CustomClassSection({ config, onChange }: { config: Record<string, unknown>; onChange: (key: string, value: unknown) => void })` editing `config.customClass`.

- [ ] **Step 1: Admin field.** `CustomClassSection`: label "CSS classes", placeholder `card-soft highlight`, help text from Global Constraints, monospace input, stores `value.trim()` or `null` when empty. Add it to the listed inspectors and to the container Advanced section.
- [ ] **Step 2: Canvas render.** Wherever `iframeRenderer.ts` puts `idAttr` on an element, append `escAttr(customClass)` to that same element's `class` (create the attribute if the element has none). Read as `((c.customClass as string) || "").trim()`.
- [ ] **Step 3: Site render.** In each template, on the element carrying `id="{{ … elementId }}"`, append `{{ ' ' + b.config.customClass if b.config.customClass }}` (use `cc.` where the template uses `cc` for config, as in `article-body.njk`) inside its `class` attribute, or add `class="{{ … }}"` where the element has none. Rely on Nunjucks autoescape; no `| safe`.
- [ ] **Step 4: Coverage check**

```bash
grep -l "elementId" site/src/_includes/partials/blocks/*.njk | xargs grep -L "customClass"   # expect no output
grep -c "customClass" admin/src/components/admin/wysiwyg/iframeRenderer.ts                    # ≥ number of idAttr sites
```

- [ ] **Step 5: Verify**

Run: `cd admin && npm run build` → exit 0; then `cd site && npm run build` against a backend.
Manual: with CSS `.zz-card{outline:3px solid red}`, set `zz-card` on a container, image, button, text and a hero template block → red outline on each, in canvas and in `site/dist` HTML (`grep -c zz-card site/dist/index.html` ≥ 5). A value `a" onclick="x` renders as an escaped attribute (no `onclick` attribute in output).

- [ ] **Step 6: Commit**

```bash
git add admin/src site/src/_includes/partials/blocks
git commit -m "feat: add css classes field to blocks"
```

---

### Task 7: Docs and full CI check

**Files:**
- Modify: `CLAUDE.md` (Architecture: one bullet each for `custom_code`/`folio:render` and the canvas sandbox rule "never add `allow-same-origin`"; Block system: mention `customClass` alongside `elementId`). `CLAUDE.md` is currently untracked; ask the user before committing it.

- [ ] **Step 1: Update `CLAUDE.md`** with those three points.
- [ ] **Step 2: Run the CI equivalent**

```bash
cd backend && go vet ./... && go build ./... && go test ./...
cd ../admin && npm run build
cd ../site && node --test lib/ && npm run build   # backend running
```

Expected: all exit 0.

- [ ] **Step 3: Commit** (only `CLAUDE.md` if the user agreed to track it)

```bash
git commit -m "docs: document global custom code and canvas sandbox"
```
