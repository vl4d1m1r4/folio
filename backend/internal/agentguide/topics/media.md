# Media: pictures, logos and favicons

Call `list_media({"query": "team"})` before you upload: it searches the
original file names, so you can reuse what the site already has. Then call
`upload_media()` with **either** `url` (a public http(s) address) **or**
`base64` (the bytes, or a `data:` URL), a **required** `filename` (e.g.
`"team-photo.jpg"`; it is what `list_media()` searches), and optionally an
`alt`. Use the returned `media.url` (`/uploads/<uuid>.webp`) in an Image's
`src`, a Container's `backgroundImage`, a Hero's `bg_image`, an article's
`cover_image_path`, a product's images, a staff `image`, or the site's `logo`
and `favicon` (`update_settings({"key": "site", …})`). Prefer `url` when the
picture is online.

## What happens to an upload

- **Accepted**: JPEG, PNG, WebP and GIF, judged by the file's content, not its
  name. **SVG, PDF and everything else are refused**: render an SVG to PNG
  first, or put it inline in a Text block (`get_guide("raw-html")`).
- **Limit**: 20 MB per file (and 100 megapixels for JPEG and PNG).
- **JPEG and PNG are downscaled** to at most 1920 px on the longest side and
  re-encoded as WebP (by `cwebp`; a server without it keeps the original).
  **WebP and GIF are stored as they are**, so downscale those yourself before
  you upload them.
- JPEG, PNG and WebP uploads also get a thumbnail up to 600 px wide and a 1200 px
  social-sharing (Open Graph) image; GIFs don't.
- **Repeats return the first upload.** The same `url` (without its `#…`), or
  the same bytes in `base64`, gives back the stored upload with
  `"existed": true`, so re-running your build creates no copies. Keep your own
  map from source to `media.url` anyway: it saves calls.
- Uploads keep no alt text; `alt` is only echoed back. Put it on the block.
- An upload doesn't start a site build.
- URL fetches reach public addresses only and follow at most 5 redirects.

## Logos and favicons

- Render a vector logo to PNG at the size it is shown, at double resolution
  (e.g. 480 × 128 for a 240 × 64 header logo), and upload that. For a crisp,
  styleable logo, inline the SVG in a Text block instead.
- Render the favicon to a square PNG, at least 64 × 64, from a design that stays
  readable small. Look at it at 16, 32 and 64 px before you set it. Like every
  PNG it is stored as WebP.
- The header's Navigation block shows `site.logo`, falling back to the site
  name. A custom header shows the logo however you build it (an Image or a Text
  block).

## Pictures in blocks

- Image: `src`, `alt`, `aspectRatio` (e.g. `"3 / 2"`) and `objectFit` (`cover`
  crops, `contain` letterboxes) make consistent cards from pictures of
  different shapes. `linkUrl` links the picture, and `eager: true` loads it at
  once (only the first large picture of a page); the admin's inspector has no
  field for either yet.
- In section trees an Image's `src` and `alt` are one value for every language
  (`get_guide("translations")`).
