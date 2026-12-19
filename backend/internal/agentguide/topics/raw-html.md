# Raw HTML: markup that blocks can't express

Some things have no block: an inline SVG logo, a map `<iframe>`, a line of
contact links with `tel:` and `mailto:`, spans styled one by one. Put such
markup in the `content` of a plain **Text** block. A Text block outputs its
`content` as written, both on the site and on the canvas.

**Never put it in Rich text.** Rich text shows the HTML too, but the moment the
owner opens that block in the admin's editor, the editor keeps only what its
toolbar knows (paragraphs, headings, lists, links, images, bold, italic,
colour, highlight) and drops SVG, iframes, classes and other unknown markup.

## How to write it

- The Text block wraps the content in its own element: `tag` `p` (the default),
  `h1`–`h4`, `span`, `div`, `code` or `time`. Use `"tag": "div"` for block markup
  (a `<div>`, `<ul>`, a map wrapper) and `"tag": "span"` for inline markup
  (`a`, `span`, `svg`, `iframe`, `img`, `br`, `strong`, `em`). A `<div>`, `<ul>`
  or heading inside a `<p>` breaks the page's markup: the browser closes the
  `<p>` early.
- Give the block a `name` that warns the owner, e.g.
  `"Logo (HTML, edit in the inspector)"`, and hook CSS to classes inside the
  markup or to the block's `customClass`.
- Don't put `<script>` in content. Scripts go in the custom code
  (`get_guide("custom-code")`).
- Page trees keep the content in `config.content`, one tree per language. In
  section trees, `translations[lang].content` is that language's markup and
  `config.content` serves every language without an entry. A language-neutral
  logo can therefore live in `config` alone.

```json
{
  "type": "text",
  "name": "Logo (HTML, edit in the inspector)",
  "config": {
    "tag": "span",
    "customClass": "x-logo",
    "content": "<a href=\"/en/\" aria-label=\"Radost home\"><svg viewBox=\"0 0 120 32\" width=\"120\" height=\"32\" aria-hidden=\"true\"><text x=\"0\" y=\"24\" font-size=\"24\">radost</text></svg></a>"
  }
}
```

A map in a home or footer section tree, titled per language:

```json
{
  "type": "text",
  "name": "Map (HTML, edit in the inspector)",
  "config": {"tag": "span", "customClass": "x-map"},
  "translations": {
    "en": {"content": "<iframe src=\"https://www.google.com/maps?q=41.0312,21.3332&amp;output=embed\" title=\"Map: Radost, Bitola\" loading=\"lazy\"></iframe>"},
    "mk": {"content": "<iframe src=\"https://www.google.com/maps?q=41.0312,21.3332&amp;output=embed\" title=\"Мапа: Радост, Битола\" loading=\"lazy\"></iframe>"}
  }
}
```

Use only coordinates and addresses the developer gave you.

## What is refused without the `code` scope

The site shares its address with the admin, so markup that runs script there
could act as the logged-in owner. Unless your connection holds the `code`
scope, a write that adds any of the following is refused with a 422 that names
the field and says "script-capable markup needs the code scope":

- `<script>`, `<object>`, `<embed>`, `<base>`, `<form>`, `<link>` or
  `<meta http-equiv>` elements (load fonts and stylesheets through the theme or
  the custom code instead);
- `<style>`, `<title>`, `<textarea>`, `<noscript>`, `<template>`, `<xmp>`,
  `<noembed>`, `<noframes>` and `<plaintext>` (also inside SVG: label an icon
  with `aria-label` instead of an SVG `<title>`; style it with `customClass` and
  the custom CSS);
- any `on…` event attribute (`onclick`, `onerror`, `onload`, …), `srcdoc`,
  `formaction` and `ping`;
- `javascript:`, `vbscript:` or `data:text/html` URLs, in markup or in a
  link, URL or image field;
- an `<iframe>` whose `src` isn't an `http://` or `https://` URL, or that has
  anything between `<iframe …>` and `</iframe>`;
- a tag left unclosed at the end of the value (`<img src="…"` without `>`);
- quotes, backslashes, `;`, `<`, `>`, `` ` ``, "javascript" or "expression" in a
  color field (`link_color`, `color`, …);
- `"`, `<` or `>` in `elementId`, `customClass` or `customStyle`, and
  `expression(` or `javascript:` in `customStyle` (use single quotes in CSS,
  e.g. `font-family: 'Inter'`);
- an `elementId` or `id` attribute the site's own scripts use: anything
  starting with `folio-`, `gallery-` or `unsubscribe-`, and `article-cover`;
- a fixed-position element: `position: fixed` in `customStyle` or a `style`
  attribute, or the `fixed` class (also `md:fixed`, `!fixed`) in
  `customClass` or a `class` attribute. Such an element can cover the whole
  page. `sticky` is allowed; a floating button or banner needs the custom code.

This holds for every block write (insert, update, replace, copied trees,
section trees, block patterns), article texts, product descriptions and
settings. Markup the owner already stored is left alone: you can edit other
fields of that block, but you can't change or copy that markup. Inline SVG,
`<iframe>` maps with an `https://` source, and `tel:`/`mailto:` links stay
allowed. If a feature really needs script, ask the developer for the `code`
scope or for the custom code to be added in the admin.

Without `code`, the HTML you send (Text and Rich text content, Image-text
bodies, article bodies, excerpts and tags, product descriptions) is stored
normalized: re-serialized with every element closed, comments removed and
attributes quoted. The write result shows the stored value.

## Tell the developer

Double-clicking a Text block on the admin canvas edits it in place. When the
editing ends, the canvas saves the HTML as the browser re-wrote it, which can
change or break hand-written markup. Tell the developer which blocks hold raw
HTML and that they should be changed only in the inspector's Content box, in
each language.
