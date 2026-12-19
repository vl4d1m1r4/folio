# Verification: check the built site

A successful write means the data was saved, not that the page looks right.
Check the result the way a visitor sees it.

## 1. Wait for the build

Call `wait_for_build({"build_id": …})` with the `build_id` of your last write.
It waits up to 120 s by default (`"timeout_s"` up to 300) and returns
`status`, the site's `url` and, for a failed build, `error_tail`, the end of
the build log. If it returns `queued` or `running`, the time ran out: call it
again. Builds are coalesced, so the last write's build includes all earlier
writes. On `failed`, read `error_tail`, fix the cause and write again.
`get_build_status()` shows the latest build. If `url` is empty, the site URL
isn't configured (`get_guide("secrets")`): ask the developer for the address
to check.

## 2. Fetch the pages

Fetch every page you built, **in every language**: `/<lang>/`,
`/<lang>/<page-slug>/`, `/<lang>/articles/<slug>.html`,
`/<lang>/products/<slug>.html`. In the HTML check that:

- each language shows its own texts, with no text left in the wrong language;
- no `[replace]` text or other placeholders remain, except those you list for
  the developer (`get_guide("content-integrity")`);
- every `href` and `src` you wrote leads to a page or file that exists. Crawl
  the site's own links and report broken ones;
- prices, phone numbers and addresses match the sources exactly.

A custom page that returns 404 is usually a draft: check `is_published` with
`list_pages()`. A product missing in one language has no translation in that
language.

## 3. Look at it

The server takes no screenshots. If you have a browser (the developer's
browser tools or a headless browser):

- Take screenshots at a desktop width (about 1280–1600 px) and a phone width
  (about 375–390 px), in every language, of the home page, one page of each
  kind (a detail page, a listing) and the **open mobile menu**.
- **Scroll the page before the screenshot.** Lazy-loaded images and iframes
  stay blank until they come into view.
- Check hover states and the contrast of text on dark and photo sections.
- Headless browsers can hang waiting for Google Fonts: wait for
  `domcontentloaded`, not for the network to go idle.
- Forms protected by Turnstile fail in headless browsers. Ask the developer
  to send a test message from a real browser and to confirm it arrived
  (`get_guide("secrets")` explains why mail may not be sent).

Without a browser, say so and ask the developer to look at the same pages.

## 4. The admin canvas

Owners edit the site in the admin's visual editor, which renders the blocks
with the same CSS and JS but differs in places (`get_guide("custom-code")`).
Ask the developer to open the home page, the header, the footer and one page
of each kind in the admin and check that they look like the site, that every
block can be selected, and that nothing covers the editor. The Navigation
block is shown there as a simplified preview, so judge the header on the site.

## 5. Report

Report what you checked, at which widths and in which languages, what you
couldn't check, and every problem you found but didn't fix. After a Folio
upgrade, the same checks should be run again, since custom CSS can depend on
markup that changed.
