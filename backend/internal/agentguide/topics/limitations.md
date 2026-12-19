# Limitations: what Folio can't do

Read this before you promise the developer a design. Each item is something
this Folio build can't do, followed by what to do instead. When a design needs
one of them, **tell the developer before you build**, rather than faking it in
a way the owner can't maintain.

## Pages and structure

- **No per-page CSS or JS.** Custom code is site-wide. Instead, give the
  page's outer Container a `customClass` (`p-about`) and scope your rules to
  it; for parts outside it, such as the header on that page, use
  `body:has(.p-about) .x-header { … }` with your header's own class.
- **One header and one footer for the whole site**, and one layout for all
  articles (`article_sections`) and for all products (`product_sections`).
  Vary them per page only with CSS as above. An item that needs a layout of
  its own must be a custom page.
- **No automatic lists or "next" links for custom pages.** Nothing lists
  custom pages, and no page, article or product links to the next one by
  itself. For a collection that should list itself (projects, team news),
  make the items articles with one `tag` and show them with an Article grid
  (source `tag`); the article pages then share the article layout. Otherwise
  link pages by hand and tell the developer which links to update when an
  item is added.
- **The search box searches products only**, not pages or articles.
- **No custom 404 page and no redirects.** A missing address gets the
  server's bare "Not Found" answer. Check your links
  (`get_guide("verification")`), and keep slugs stable once a site is live.
  Redirects belong in the developer's web server or proxy.
- **Built-in pages have fixed layouts**: `/<lang>/contact/`, the article and
  product lists, search, cart and checkout. Only their texts change, through
  `ui_strings`, and the contact page has a few English bits ("Required", its
  meta description). For a designed contact page, build a custom page with a
  Contact form block under another slug (`kontakt`, `contact-us`) and link
  that one.
- **No server-side logic**: no custom endpoints, database queries or content
  that changes per visitor. The site is static apart from the forms, the shop
  and booking. Client-side JS (`get_guide("custom-code")`) can call outside
  services.

## Languages

- **The site name, tagline and description are one value for every
  language.** The home page's `<title>` is the site name and its meta
  description is `site.description`, in every language. Choose a
  language-neutral name, or tell the developer. Custom pages, articles and
  products have their own `meta_title` and `meta_description` per language.
- **In section trees (home, header, footer, layouts) links, pictures and alt
  texts are one value for every language**: a Button's `href`, an Image's
  `src` and `alt`, Gallery items. Use relative links, the navigation blocks,
  or per-language links in a Text block's translated `content`
  (`get_guide("translations")`).
- **The Navigation block's phone menu has no language switcher** in this
  build; the switcher is in the desktop row only. Add one with custom JS
  that copies the switcher's links into the phone menu:

```js
document.addEventListener("folio:render", function () {
  var menu = document.querySelector("[data-mobile-menu] > div");
  if (!menu || menu.querySelector(".x-mobile-langs")) return;
  var row = document.createElement("div");
  row.className = "x-mobile-langs";
  document.querySelectorAll("[data-lang-menu] a").forEach(function (a) {
    row.appendChild(a.cloneNode(true));
  });
  if (row.children.length) menu.appendChild(row);
});
```

  It depends on Folio's markup: tell the developer, and remove it once Folio
  shows the switcher in the phone menu itself.

## Blocks and the editor

- **No embed, map or HTML block.** Put iframes, inline SVG and other markup
  in a plain Text block (`get_guide("raw-html")`). Video blocks take YouTube
  and Vimeo only.
- **A Text block has no `div` element** (only p, h1–h4, span, code and
  time). Build structure from Containers; keep markup inside a Text block
  inline.
- **Rich text, article bodies and product descriptions** are edited with the
  admin's rich-text editor, which drops markup it doesn't know (SVG, iframes,
  classes). Keep them to paragraphs, headings, lists, links, images and simple
  formatting.
- **An Image's `linkUrl` and `eager` have no field in the admin**, so the
  owner can't see or change them. For editable linked cards use the card
  recipe (`get_guide("composition")`).
- **Links from the Navigation, Sub-navigation and Nav item blocks to
  `external` URLs always open in a new tab.** For a link that should open in
  the same tab, use a `builtin` link with a site path: it is shown as
  `/<lang><url>`, so `"/#contact"` becomes `/en/#contact`. Or use a Button.
- **The admin canvas shows the Navigation block as a simplified preview**
  (no logo, no dropdowns, no phone menu), and the Social links block as plain
  links. Style and check those on the built site.

## Forms and email

- **Only two forms**: the Contact form (first name, optional last name,
  company and phone, email and message) and the Newsletter sign-up. No other
  fields, no file uploads, no other form types. For anything else, link to or
  embed an outside form service in a Text block.
- **The contact form sends no confirmation to the visitor**, and the owner's
  notification has no Reply-To. Mail is sent only once the developer has set
  up an email provider (`get_guide("secrets")`).

## Media

- **Agents can upload pictures only** (JPEG, PNG, WebP, GIF), no SVG, PDF,
  font or video files, and no tool deletes an upload
  (`get_guide("media")`, `get_guide("secrets")`).

## Shop and booking

- **No coupons or discount codes** (only a sale price per variant), **no
  customer accounts** (buyers reach their order through a private link), and
  no reviews.
- **A bookable product has one variant and no options.** Offer different
  lengths or kinds of a service as separate products.
- **Orders, appointments, payments, stock, shipping zones, contact messages
  and newsletter subscribers are out of reach for agents.** They are the
  owner's day-to-day work in the admin. Calendars can't be deleted with tools.
