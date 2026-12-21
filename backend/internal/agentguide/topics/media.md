# Media: pictures, logos, favicons and PDFs

Call `list_media({"query": "team"})` before you upload: it searches the
original file names, so you can reuse what the site already has. Then pick the
way in by where the picture is:

- **A file on the local disk** (a logo or photo in the project folder): call
  `request_upload()` (optionally with `filename`, `alt` and `change_set_id`)
  and run the `curl` command it returns from your shell, with `<path>` replaced
  by the file's path: `curl -sS -F 'file=@./assets/logo.png' '<upload_url>'`.
  The bytes go straight to Folio, not through you. The link works **once** and
  expires in **10 minutes**: request one per file. A connection may hold **20
  unused links**; further requests are refused until some are used or expire.
  `upload_url` is built from the site's public address. If the response has
  none, or you reach Folio on another origin (localhost, a tunnel), put the
  origin of the Folio MCP URL you are connected to in front of `upload_path`
  instead (e.g. `http://localhost:8080` + `upload_path`). curl prints the same
  JSON `upload_media()` returns.
- **A public image online**: `upload_media()` with `url` (a public http(s)
  address).
- **base64** in `upload_media()` (the bytes, or a `data:` URL) only for tiny
  images, such as a generated icon: you write out every byte.

`upload_media()` takes **either** `url` **or** `base64`, a **required**
`filename` (e.g. `"team-photo.jpg"`; it is what `list_media()` searches), and
optionally an `alt`. Use the returned `media.url` (`/uploads/<uuid>.webp`) in
an Image's `src`, a Container's `backgroundImage`, a Hero's `bg_image`, an
article's `cover_image_path`, a product's images, a staff `image`, or the
site's `logo` and `favicon` (`update_settings({"key": "site", …})`).

## What happens to an upload

- **Accepted**: JPEG, PNG, WebP, GIF, SVG and PDF, judged by the file's
  content, not its name; the stored file's extension comes from the content
  too. An SVG must be an XML file whose root element is `<svg>`; a PDF must
  start with `%PDF-`. **Everything else is refused** (HTML, ZIP, fonts,
  video).
- **Limit**: 20 MB per file (and 100 megapixels for JPEG and PNG).
- **JPEG and PNG are downscaled** to at most 1920 px on the longest side and
  re-encoded as WebP (by `cwebp`; a server without it keeps the original).
  **WebP and GIF are stored as they are**, so downscale those yourself before
  you upload them.
- **SVG and PDF are stored as they are**, unchanged. An SVG that could run
  script when opened is refused: `<script>`, `<foreignObject>`, `on…`
  attributes, `javascript:` links, animations of `href` or `on…`, an
  `xml-stylesheet` instruction, entity declarations, or XML that isn't
  well-formed. Export a plain drawing instead (most editors have an
  "optimized" or "plain SVG" option).
- JPEG, PNG and WebP uploads also get a thumbnail up to 600 px wide and a 1200 px
  social-sharing (Open Graph) image; GIFs, SVGs and PDFs don't, so use a
  raster picture for an article cover or a product image that is shared.
- **Repeats return the first upload.** The same `url` (without its `#…`), or
  the same bytes (in `base64` or through `request_upload()`), gives back the stored upload with
  `"existed": true`, so re-running your build creates no copies. Keep your own
  map from source to `media.url` anyway: it saves calls.
- Uploads keep no alt text; `alt` is only echoed back. Put it on the block.
- An upload doesn't start a site build.
- URL fetches reach public addresses only and follow at most 5 redirects.

## Logos and favicons

- An SVG is fine for a logo or an icon: upload it and use its url in an
  Image block or as `site.logo`. It is shown as a picture, so CSS on the page
  can't restyle its inside and its scripts never run; for a styleable logo,
  inline the SVG in a Text block instead (`get_guide("raw-html")`). A raster
  logo works too: upload a PNG at double the size it is shown (e.g. 480 × 128
  for a 240 × 64 header logo).
- Render the favicon to a square PNG, at least 64 × 64, from a design that stays
  readable small. Look at it at 16, 32 and 64 px before you set it. Like every
  PNG it is stored as WebP.
- The header's Navigation block shows `site.logo`, falling back to the site
  name. A custom header shows the logo however you build it (an Image or a Text
  block).

## Pictures in blocks

- Image: `src`, `alt`, `aspectRatio` (e.g. `"3 / 2"`) and `objectFit` (`cover`
  crops, `contain` letterboxes) make consistent cards from pictures of
  different shapes. `linkUrl` links the picture (the inspector's "Link"
  field), and `eager: true` loads it at once (only the first large picture of
  a page; no admin field yet).
- In section trees an Image's `src` is one value for every language, while
  its `alt` and `linkUrl` can differ per language in `translations[lang]`
  (`get_guide("translations")`). `imgWidth` and `imgHeight` (the picture's
  size in px, both positive integers) let the browser reserve its space while
  it loads.

## PDFs and downloads

- Upload a PDF (a menu, a price list, a brochure) and link its `media.url`
  (`/uploads/<uuid>.pdf`) from a Button's `href`, an Image's `linkUrl`, a Hero
  or CTA band `cta_url`, an `external` nav item or an `<a href>` in a Text
  block. Use the plain URL, not a reference: upload file names never change.
  The admin's link field shows it as "File: <original name>". Browsers open it in their PDF viewer. Name the link for what the
  file is ("Download the menu (PDF)").
- Don't put a PDF in an Image block: it is not a picture.
