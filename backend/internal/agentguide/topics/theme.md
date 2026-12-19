# Theme: colours, fonts and radii

The theme is one JSON object. Folio turns it into CSS variables in
`<style id="folio-theme">` on every page and on the admin canvas, and the
blocks use those variables wherever a colour, font or radius is left unset.
Read it with `get_theme()`. Change it with `set_theme({"patch": …})`, a JSON
merge patch in which `null` deletes a key. Or replace it wholesale with a
bundled preset: `list_theme_presets()`, then
`apply_theme_preset({"name": "warm"})`. The presets are `default`, `dark`,
`minimal` and `warm`. Applying one discards every earlier colour, font and
radius, so apply it first and patch after.

```json
{"patch": {
  "colors": {"accent": "#1e2756", "bg": "#f6f2ea", "text": "#1d1d1d", "brand-yellow": "#f2c919"},
  "fonts": {"heading": "Amatic SC", "body": "Montserrat"},
  "radius": {"button": "0px", "card": "4px", "input": "2px"}
}}
```

## Shape and variables

| Group | Variable | Keys and what uses them |
|---|---|---|
| `colors` | `--color-<key>` | `text` and `bg`: the page's text and background. `accent`: a Button's default fill (with white text) or outline colour, links in article text, and accents on Folio's own pages. `muted`: secondary text and the default link colour of the Navigation, Sub-navigation and Social links blocks. `bg-surface`: the Navigation bar's default background and panels. `border`: borders and dividers. `accent-dark`: link hover in article text. `success`, `destructive`: form messages. `accent-hover`, `cta`, `cta-hover`, `nav-from`, `nav-to`, `warning`: defined, but no site template uses them; they are free for your CSS. |
| `fonts` | `--font-<key>` | `body`: all text. `heading`: h1–h6. `fallback`: used only where `body` (and `heading`) is empty, e.g. `"system-ui, sans-serif"`; it is not appended to them. `body_url`, `heading_url`: uploaded woff2 files (agents can't upload fonts). |
| `radius` | `--radius-<key>` | `button`: the buttons of the Hero, CTA band, Newsletter and Contact form blocks and of Folio's own pages. The Button block uses its own `borderRadius` instead. `card`: cards in Image + Text, Testimonials and Folio's listing pages. `input`: form fields. |

- **Extra keys become extra variables.** `"brand-yellow"` under `colors` gives
  `--color-brand-yellow`. Any block colour setting accepts
  `"var(--color-brand-yellow)"`, and so does your CSS. Prefer variables to
  hex values in blocks, so a later theme change reaches them.
- Key names use letters, digits, `-` and `_`. Values go into CSS as they are,
  so `;`, `{`, `}`, `<`, `>`, backslashes and line breaks are refused, and
  quotes are refused in colours.
- Fonts: `body` and `heading` are loaded from Google Fonts by family name, in
  weights 400, 600 and 700 and italic 400, unless the value contains a comma
  (then it is a CSS font stack and nothing is loaded) or is a system font such
  as Georgia. For other weights or families, see `get_guide("styling")`.

## Choosing the palette

- Derive it from the brand's real material when the developer gives you some:
  the logo, photos of the place or product, existing print. Name where each
  colour comes from, e.g. "accent: the navy of the benches in the interior
  photo".
- Check contrast: `text` on `bg` and on `bg-surface`, `muted` on `bg`, and white
  on `accent` (a filled Button's default).
- Set `bg-surface` and `border` to match: the Navigation bar and many panels
  use them.
- Pick fonts that cover every script the site's languages use.
