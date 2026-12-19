# Styling with custom CSS

Block settings and the theme cover a lot. For the rest, write site-wide CSS
with `set_custom_code({"css": …})` and hook it to blocks through
`customClass` (and `elementId`). Write the CSS before you build the sections
(step 3 in `get_guide("start")`). On the site the CSS loads after Tailwind and
the theme. In the admin canvas it loads after the theme too, but before
Folio's editor styles.

## Conventions

- **Use your own class names with a site prefix**: `r-hero`, `dma-grid`,
  `x-card`. Put them in the blocks' `customClass`.
- **Don't style Folio's own markup** (`nav > div:first-child`, `.folio-subnav-link`,
  `main > section`). It changes between Folio releases. If a design leaves no
  other way, tell the developer which rules depend on Folio's markup, so they
  re-check them after an upgrade.
- **A Container renders two elements**: an outer one, which carries
  `elementId`, `customClass`, background, padding and size, and an inner flex
  `div`, which holds the children and carries `direction`, `wrap`, `justify`,
  `align` and the gap. Layout rules therefore target `.x > div`. If the
  Container has a `backgroundImage` with `backgroundOverlay`, the overlay is an
  extra `div` before the inner one; use `.x > div:last-of-type` then.
- **Prefer your own classes to Tailwind classes in `customClass`.** The site's
  CSS contains only the Tailwind classes Folio uses plus a few families it keeps
  for block settings (widths, heights, spacing, flex and grid, text, font,
  rounded). Others, such as `bg-red-500` or `hover:` variants, may be missing.
- Use the theme variables (`var(--color-accent)`, `var(--font-heading)`,
  `var(--radius-card)`) instead of fixed values where the theme should win
  (`get_guide("theme")`).

## What wins

- **Block settings that become inline styles beat every stylesheet rule** that
  lacks `!important`: Text `color`, `fontSize`, `letterSpacing`, `lineHeight`,
  `bgColor`, `maxWidth`; Container `backgroundColor`, `textColor`,
  `borderRadius`, `backgroundImage`, and a `width` or `height` given as a CSS
  length; every `customStyle`. When your CSS should decide such a property,
  leave the key out of a new block, or remove it with `update_block()` and
  `"config_patch": {"maxWidth": null}` (in a merge patch `null` deletes the
  key). Writing a value instead: colours, `fontSize`, `lineHeight`,
  `backgroundImage` and `customStyle` accept `null`; `letterSpacing` and the
  Container's `borderRadius` take `0`, and `maxWidth` takes `""`, which render
  no style. A `null` for those three is refused.
- **A Button's colours and corner radius are always inline**, even when unset
  (the accent fill, white text, 6 px). A `borderRadius` of `0` also renders
  as 6 px, so a square button needs CSS. Restyle a Button's colours or
  corners in CSS only with `!important`, or set colours and a non-zero radius
  in the block.
- **Block settings that become Tailwind classes** (padding, margin, gap, Text
  sizes such as `text-3xl` on an h2, `font-normal`, `text-left`) have one
  class's specificity. A class rule of yours wins over them because it loads
  later. An element rule such as `h2 { … }` loses, so target classes.
- **On the admin canvas** Folio adds editor styles after yours: every block
  element gets `position: relative`, links and buttons get
  `pointer-events: none`, and a Container's inner div gets its flex layout
  (`display`, direction, wrap, justify, align, `gap`, width, height) as an
  inline style. To change those there, use `!important` (for the inline ones)
  or a stronger selector such as `html .x-hero-media`.

Spacing: choose one way and keep to it. Many sites set Container padding and
gap to 0 and do all spacing in CSS. Others use the block settings and little
CSS. Tell the developer which you chose. A Container's padding defaults to 24 px
on every side and its gap to 16 px, so a CSS-spaced site sets them to 0 on
every Container.

## Fonts

The theme loads its `body` and `heading` fonts from Google Fonts in the styles
`ital,wght@0,400;0,600;0,700;1,400`: weights 400, 600 and 700, and 400 italic.
A family that lacks some of these styles still loads: Google serves the
styles it has, and the browser fakes or substitutes the missing ones (a
synthesised bold or italic, or a neighbouring weight). The same happens to
Text `fontWeight` `medium` (500), which is never loaded. For other weights or
families, put an `@import` on the first line of the custom CSS:

```css
@import url("https://fonts.googleapis.com/css2?family=Amatic+SC:wght@700&display=swap");
.r-title { font-family: "Amatic SC", var(--font-heading); font-weight: 700; }
```

Check that the font covers the site's scripts (Cyrillic, Greek, …) before you
choose it. A theme font value that contains a comma is used as a CSS font stack
and not loaded from Google.

## Per-language CSS

`<html lang>` is the page's language on the site and the language being
edited on the canvas, so `:lang(mk)` works in both:

```css
:lang(mk) .r-title { letter-spacing: .02em; }
```

## Heights

`100vh` (and `svh`, `lvh`, `dvh`) in custom CSS and inline styles is safe: on the
canvas Folio rewrites it to one screen of the editor. Don't compute heights
from `window.innerHeight` in JS: the canvas iframe is as tall as its content.
