# Translations: the two tree models

Folio keeps text per language in two different ways. Use the one the tree
has; there is no migration between them.

## Page trees: one tree per page per language

A custom page has a complete, separate block tree for each language,
addressed as `{"page_id": 3, "lang": "mk"}`. Text, links and alt texts all live
in `config`, and `translations` is refused there. The languages' trees can
differ, but usually they mirror each other.

Build the default language first, then copy it:

1. `create_page()` with a slug and title for **every** language and
   `"is_published": true` (or add a language, or publish, later with
   `update_page_meta()`); a draft page is left out of the site. The copy needs the target
   language to exist on the page.
2. Build the default-language tree (`replace_tree()` or `insert_block()`).
3. `copy_page_tree({"page_id": 3, "from_lang": "mk", "to_lang": "en"})`. The
   copy keeps the block ids, so a block has the same id in both trees. A target
   that already has blocks is replaced only with `"overwrite": true`. The copy
   changes only the blocks, never the title, slug or meta fields.
4. Translate the copy block by block with `update_block()`: texts, alt texts,
   button labels and links.

```json
{"tree": {"page_id": 3, "lang": "en"}, "block_id": "text-1766000020000-t1x2y",
 "config_patch": {"content": "Our story"}}
```

## Section trees: one tree, text per language

`home_sections`, `header_sections`, `footer_sections`, `article_sections`,
`product_sections` and `product_card` are one tree for all languages. A block
keeps its per-language text in `translations`, keyed by language code and then
by config key:

```json
{
  "type": "button",
  "name": "Hero link",
  "config": {"label": "Projects", "href": "projects/", "variant": "outline"},
  "translations": {
    "en": {"label": "Projects"},
    "mk": {"label": "Проекти"}
  }
}
```

- **A language's `translations` entry overrides `config`**, key by key, when
  that language is built. Changing `config.label` alone doesn't change a
  language that has its own `label`. Change it with
  `update_block({"tree": {"section": "home_sections"}, "block_id": …,
  "translations_patch": {"mk": {"label": "…"}}})`.
- `config` is the fallback for languages without an entry. The admin writes
  each language's text (and any link or alt text edited per language) into
  `translations`, so write every language there too.
- **Only translatable keys can vary by language**: Text `content`, Button
  `label` and `href`, Image `alt` and `linkUrl`, Rich text `content`, the
  Hero, CTA band, Image + Text, Newsletter and Contact form texts (and the
  Hero and CTA band `cta_url`), Video `title` and `caption`, and a few section
  titles. `get_block_schema()` marks them `x-translatable`. Anything else is
  one value for every language, notably an **Image's `src`** and **Gallery
  items**.
- **Links and alt texts can differ per language** in section trees: put them
  in `translations[lang]` like the text. A button that opens each language's
  own contact page:

```json
{"type": "button", "name": "Contact link",
 "config": {"label": "Контакт", "href": "/mk/kontakt/"},
 "translations": {"mk": {"label": "Контакт", "href": "/mk/kontakt/"}, "en": {"label": "Contact", "href": "/en/contact/"}}}
```

- Without a per-language link, `config.href` serves every language:
  - On the home page (`/mk/`, `/en/`), a relative link such as `projects/`
    opens each language's own page, provided the page has the same slug in
    every language.
  - In the header and footer (on every page), relative links break: give the
    link per language, or use the Navigation, Sub-navigation and Nav Item
    blocks (`nav-links`, `subnav-links`, `single-nav-item`), which take each
    language's URL and label from the link lists (`set_links()`).
  - An Image's alt text works the same way: `translations[lang].alt`, falling
    back to `config.alt`.

## Slugs and the language switcher

- Give every language a slug yourself. Use plain Latin letters, digits and
  hyphens, even when the title is Cyrillic.
- Use the same slug in every language when you can. The language switcher
  pairs custom pages and articles by id, so different slugs still switch
  correctly, but relative links in section trees need the same slug.
- Slugs of built-in pages (`articles`, `contact`, `products`, `search`,
  `unsubscribe`) are refused.

## Interface texts

Folio's own texts ("Read more", form labels, shop and booking texts) come from
`ui_strings`. Call `get_ui_strings({"lang": "en"})` for the keys, then
`set_ui_strings()` for **every** site language. A key a language lacks shows
the default language's text, or else the English one.

## Link lists

Navigation and footer items take a `label` and per-language `labels`; a
`{"type": "page", "page_id": 3}` item links to that page's URL in each
language:

```json
[
  {"type": "page", "page_id": 3, "label": "За нас", "labels": {"en": "About us"}},
  {"type": "group", "label": "Портфолио", "labels": {"en": "Portfolio"}, "children": [
    {"type": "page", "page_id": 5, "label": "Станбени", "labels": {"en": "Residential"}}
  ]}
]
```
