# Custom code: CSS, JS and site HTML

`set_custom_code()` sets three site-wide fields; a field you leave out keeps
its value. Pass the `version` from `get_custom_code()` as `base_version`: if
the code changed since you read it, the write is refused, so read it again
and keep the rules someone else added. Prefer blocks and the theme, and use code only for what they can't
do.

| Field | On the site | On the admin canvas |
|---|---|---|
| `css` | `<style id="folio-custom-css">` in `<head>`, after Tailwind and the theme | yes, after the theme |
| `site_html` | before `</body>`, on every page | **never** |
| `js` | `<script id="folio-custom-js">` before `</body>`, after `site_html` | yes |

After the JS, the site dispatches **one `folio:render` event on `document`**
when the page has loaded. The canvas dispatches it once the canvas has loaded
and **again after every block update**. On the canvas an update replaces all
the block HTML, so elements you set up earlier, and their listeners, are gone.

## Rules for client JS

- **Initialise on `folio:render`**, not on `DOMContentLoaded`. Make the handler
  idempotent: mark what you set up and skip it next time. Add listeners on
  `document` or `window` once, outside the handler.
- **Read texts by language** from `document.documentElement.lang` (the page's
  language on the site, the language being edited on the canvas).
- **Detect the canvas** with `html[data-folio-canvas]` and turn off there what
  gets in the editor's way: autoplay, drag-scrolling, reveal-on-scroll
  animations, intro loaders, and fixed or sticky overlays. Folio's own Slideshow
  already doesn't autoplay on the canvas, and block entrance animations show
  their final state there.
- **The canvas iframe is as tall as its content** and doesn't scroll itself.
  `position: fixed` elements land somewhere in the middle of the page there,
  and `window.innerHeight` is the content height, so make fixed parts static on
  the canvas and don't size things from the window height.
- **On the canvas, links and buttons inside blocks ignore the pointer**
  (`pointer-events: none`), so blocks can be selected. A control your JS adds
  (slider arrows, a menu toggle) needs
  `html[data-folio-canvas] .x-rail-ui button { pointer-events: auto; }` to be
  usable there.
- Give decorative overlays `pointer-events: none`, on the site and the canvas,
  so they don't swallow clicks meant for what is below them.
- The canvas iframe is sandboxed (scripts only, no same-origin), so
  `localStorage`, `sessionStorage` and cookies throw there. Wrap them in
  `try … catch`.
- Every block on the canvas carries `data-wysiwyg-id` and `data-wysiwyg-type`,
  and some, a Text for one, sit in an extra wrapper element there. If a flex
  or width rule targets bare items, it may need a canvas variant such as
  `html[data-folio-canvas] .x-row > div > [data-wysiwyg-type] { flex: 1; }`.

## Example

```js
(function () {
  var canvas = document.documentElement.hasAttribute("data-folio-canvas");
  var t = { en: { next: "Next" }, mk: { next: "Следно" } };

  function init() {
    var s = t[document.documentElement.lang] || t.en;
    document.querySelectorAll(".x-rail:not([data-x-ready])").forEach(function (rail) {
      rail.setAttribute("data-x-ready", "");
      var ui = document.createElement("div");
      ui.className = "x-rail-ui";
      var next = document.createElement("button");
      next.type = "button";
      next.textContent = s.next;
      next.addEventListener("click", function () {
        rail.firstElementChild.scrollBy({ left: 320, behavior: "smooth" });
      });
      ui.appendChild(next);
      rail.appendChild(ui);
      if (!canvas) { /* site-only extras: autoplay, drag-scroll, … */ }
    });
  }

  document.addEventListener("folio:render", init);
})();
```

## Maps and other embeds

Put an embed's `<iframe>` in a Text block (`get_guide("raw-html")`). In the
canvas the iframe has no usable origin or referrer: OpenStreetMap's embed
showed its tiles as blocked there in a real build, while a Google Maps embed
worked. The public site isn't affected.
