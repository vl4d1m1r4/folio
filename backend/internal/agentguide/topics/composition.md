# Composition: building layouts from blocks

Build pages from **Containers, Text, Image and Button**. Developers ask for
this so that the site's owner can later change every text, picture and link in
the admin, one block at a time. Don't put a design into one **Rich text**
block: it is one opaque lump in the editor, and its editor drops markup it
doesn't know (`get_guide("raw-html")`).

The fixed-design blocks (Hero, CTA band, Image + Text, Testimonials, …) have
layouts you can't change. Use them only when the design matches them.

## The pieces

- **Container**: a flexbox box. `direction` row or col, `wrap`, `justify`,
  `align`, `gapX`/`gapY`, padding, margin, `width` (`w-full`, `w-page` = centred
  `max-w-5xl`, a CSS length, …), `height`, background colour or image with
  `backgroundOverlay`. A Container's padding defaults to 6 steps (24 px) on
  every side and its gap to 4 (16 px). Set them to 0 for a bare wrapper.
- **Text**: one element (`tag` p, h1–h4, span, div, code or time) whose `content` is
  HTML, output as written.
- **Image**: one picture (`src` from `upload_media()`, `alt`, `aspectRatio`,
  `objectFit`). `linkUrl` makes the picture a link, named by its `alt` (the
  inspector's "Link" field), and `eager: true` loads the first big picture of
  a page at once (no admin field yet: tell the developer where you used it).
  For a card whose title links too, use the card recipe below instead, so the
  link isn't there twice.

```json
{"type": "image", "name": "Partner logo",
 "config": {"src": "/uploads/3f2b8c1e-0a5d-4f7e-9a41-2c6d8e7b9f10.webp", "alt": "Visit our partner's shop", "linkUrl": "https://example.com/", "width": "w-1/3"}}
```

- **Button**: a link (`label`, `href`, `variant` filled, outline or ghost).
- Every block's config takes `elementId` (an HTML id) and `customClass` (CSS
  classes); most also take `customStyle` (inline CSS). `get_block_schema()`
  says which element each lands on: on a Button the `<a>`, on an Image the
  `<img>`, on a Container its outer element.

## Links to the site's own pages: references

To link a page, article or product of this site, put a **reference** in the
link field instead of typing its URL: `folio:page/<id>`, `folio:article/<id>`
or `folio:product/<id>` (ids from `list_pages()`, `list_articles()`,
`list_products()`), optionally followed by `#fragment`. It works in a
Button's `href`, an Image's `linkUrl`, the Hero and CTA band `cta_url`, and
an `external` item of the link lists (`set_links()`).

```json
{"type": "button", "name": "About link", "config": {"label": "About us", "href": "folio:page/3#team"}}
```

- The build resolves it per language: `/en/about/` on the English site,
  `/mk/za-nas/` on the Macedonian one. A target without that language links
  to the default language's URL. So one shared `config.href` serves every
  language; no per-language override needed.
- It survives slug changes. If the target is deleted (or never published),
  the element renders without a link: a Button as plain text.
- Writes are checked: a reference to an id that does not exist is refused,
  and so is a reference in any other field (a Video `url`, an Image `src`,
  social links), where it would not resolve. In Text content, link with a
  URL.
- The owner sees it as "Page: About us" in the admin's link field. Prefer
  references over typed internal URLs (`/en/about/`); keep URLs for other
  sites, anchors (`#contact`) and built-in pages (`/en/contact/`).
- Link a file (a PDF menu) by its plain `/uploads/<filename>` URL from
  `list_media()`; upload filenames never change (`get_guide("media")`).

Spacing values are Tailwind steps: 1 step = 4 px, so `6` = 24 px.

## Recipe: a card whose whole area is a link

A Container holding an Image, a Text and a Button. CSS stretches the button's
link over the card.

```json
{
  "type": "container",
  "name": "Card — House R13",
  "config": {
    "direction": "col", "align": "stretch",
    "paddingTop": 0, "paddingBottom": 0, "paddingLeft": 0, "paddingRight": 0,
    "gapX": 0, "gapY": 0,
    "customClass": "x-card"
  },
  "children": [
    {"type": "image", "name": "Card photo",
     "config": {"src": "/uploads/3f2b8c1e-0a5d-4f7e-9a41-2c6d8e7b9f10.webp", "alt": "House R13", "aspectRatio": "3 / 2"}},
    {"type": "text", "name": "Card label",
     "config": {"tag": "p", "content": "Housing · 2025", "customClass": "x-card-sub"}},
    {"type": "button", "name": "Card link",
     "config": {"label": "House R13", "href": "/en/house-r13/", "variant": "ghost", "customClass": "x-card-link"}}
  ]
}
```

```css
.x-card-link::after { content: ""; position: absolute; inset: 0; }
.x-card:hover img { opacity: .9; }
```

Both of a Container's elements are `position: relative`, so the `::after`
covers the card. Don't give that Button a slide or scale animation: a
transformed wrapper would become the `::after`'s box instead.

## Recipe: a full-bleed hero or slide

If the picture is decoration, use one Container with `backgroundImage`,
`backgroundOverlay` (e.g. `"#00000066"`) and a `height`. If the picture must
be a real Image (alt text, editable on its own), layer an image Container
under a body Container:

```json
{
  "type": "container",
  "name": "Hero",
  "config": {
    "direction": "col", "justify": "end", "align": "start", "height": "h-screen",
    "paddingTop": 0, "paddingBottom": 0, "paddingLeft": 0, "paddingRight": 0,
    "customClass": "x-hero"
  },
  "children": [
    {"type": "container", "name": "Hero picture",
     "config": {"paddingTop": 0, "paddingBottom": 0, "paddingLeft": 0, "paddingRight": 0, "customClass": "x-hero-media"},
     "children": [
       {"type": "image", "name": "Hero photo",
        "config": {"src": "/uploads/3f2b8c1e-0a5d-4f7e-9a41-2c6d8e7b9f10.webp", "alt": "The studio at dusk", "eager": true}}
     ]},
    {"type": "container", "name": "Hero text",
     "config": {"direction": "col", "align": "start", "customClass": "x-hero-body"},
     "children": [
       {"type": "text", "name": "Hero title", "config": {"tag": "h1", "content": "Architecture in Bitola"}},
       {"type": "button", "name": "Hero link", "config": {"label": "See the projects", "href": "#projects"}}
     ]}
  ]
}
```

```css
.x-hero > div { position: static !important; }
.x-hero-media { position: absolute !important; inset: 0; }
.x-hero-media div, .x-hero-media img { width: 100%; height: 100% !important; }
.x-hero-media img { object-fit: cover; }
.x-hero-body { z-index: 1; }
```

The `!important`s are there for the admin canvas, where Folio's editor styles
set `position` and the inner div's layout inline (`get_guide("styling")`).
Inside a Slideshow, build each slide the same way with `height: "h-full"`.

## Recipe: grids and rails

Put the items in a Container with a `customClass` and lay them out in CSS. The
items' parent is the Container's **inner** div:

```css
.x-grid > div { display: grid !important; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 24px !important; }
@media (max-width: 900px) { .x-grid > div { grid-template-columns: 1fr 1fr; } }
@media (max-width: 560px) { .x-grid > div { grid-template-columns: 1fr; } }

.x-rail > div { flex-wrap: nowrap !important; overflow-x: auto; scroll-snap-type: x mandatory; }
.x-rail > div > * { flex: 0 0 min(80vw, 320px); scroll-snap-align: start; }
```

Make each grid or rail item a Container (a card). On the admin canvas some
blocks, a Text for one, sit in an extra wrapper element, so a rule aimed at a
bare Text item hits a different element there. A Container is the same
element in both places.

For a simple grid without CSS, use `direction: "row"`, `wrap: "wrap"`, `gapX: 0`
and give each item Container a `width` such as `w-1/3`. With a gap, three
thirds plus the gaps overflow the row and wrap early. Such widths stay the
same on phones, so use CSS for a responsive grid.

## Recipe: in-page anchors

Give the target block an `elementId` and link to it:

```json
{"type": "button", "name": "To contact", "config": {"label": "Get in touch", "href": "#contact"}}
```

```json
{"type": "container", "name": "Contact", "config": {"elementId": "contact", "direction": "col"}}
```

An `elementId` must be unique on the page, and the header and footer are on
every page.

## Recipe: a hook around a block

Every block type takes `customClass` itself. Wrap blocks in a Container with
`customClass` when the CSS needs one box around several blocks, or a box
around an element whose own class lands on an inner element (for example a
Social links `<ul>` inside a styled panel).
