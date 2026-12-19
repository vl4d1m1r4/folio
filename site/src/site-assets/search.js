/**
 * search.js — product search on a static site. The build writes the
 * products of each language to /{lang}/search.json (lib/searchIndex.js);
 * this script loads it on first use and searches it in the browser
 * (search-core.js).
 *
 *  - [data-search-box] (the search block): a dropdown of the best matches
 *    while typing. Arrow keys move, Enter opens the chosen product or, with
 *    none chosen, the search page. Without JavaScript the form opens the
 *    search page.
 *  - [data-search-page] (search.njk): reads ?q=, ?category= and ?sale=1,
 *    draws the results with <template data-search-card> (the Product Card
 *    design, see makeCard) and keeps the address in step with the filters
 *    (history.replaceState).
 */
import { search, resultCategories } from "/site-assets/search-core.js";
import { localPath, readConfigScript } from "/site-assets/page-config.js";

/** The search config, or null when it is missing or its links aren't paths on this site (page-config.js). */
const cfg = (() => {
  const c = readConfigScript(document, "folio-search");
  return c && localPath(c.index) && localPath(c.page) ? c : null;
})();
const S = (cfg && cfg.strings) || {};
const DROPDOWN_MAX = 8;
const PAGE_SIZE = 48;

let indexPromise = null;
function loadIndex() {
  indexPromise ??= fetch(cfg.index, { credentials: "same-origin" })
    .then((r) => {
      if (!r.ok) throw new Error(`search index: ${r.status}`);
      return r.json();
    })
    .catch((err) => {
      indexPromise = null; // try again on the next use
      throw err;
    });
  return indexPromise;
}

const str = (key, fallback) => S[key] || fallback;

function el(tag, attrs, text) {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) node.setAttribute(k, v);
  if (text != null) node.textContent = text;
  return node;
}

/* ── Dropdown ─────────────────────────────────────────────────────────── */

let boxSeq = 0;

function initBox(form) {
  if (form.dataset.searchReady) return;
  form.dataset.searchReady = "1";
  const input = form.querySelector('input[name="q"]');
  if (!input) return;

  const id = `folio-search-menu-${++boxSeq}`;
  const menu = el("div", { id, role: "listbox", class: "folio-search-menu" });
  menu.hidden = true;
  form.appendChild(menu);
  input.setAttribute("role", "combobox");
  input.setAttribute("aria-autocomplete", "list");
  input.setAttribute("aria-expanded", "false");
  input.setAttribute("aria-controls", id);

  // On the search page the box shows the current query.
  const q = new URLSearchParams(location.search).get("q");
  if (q && document.querySelector("[data-search-page]")) input.value = q;

  let options = []; // [{node, href}]
  let active = -1;
  let seq = 0;

  function close() {
    menu.hidden = true;
    input.setAttribute("aria-expanded", "false");
    input.removeAttribute("aria-activedescendant");
    active = -1;
  }

  function setActive(i) {
    if (active >= 0 && options[active]) options[active].node.removeAttribute("aria-selected");
    active = i;
    if (active >= 0 && options[active]) {
      const node = options[active].node;
      node.setAttribute("aria-selected", "true");
      input.setAttribute("aria-activedescendant", node.id);
      node.scrollIntoView({ block: "nearest" });
    } else {
      input.removeAttribute("aria-activedescendant");
    }
  }

  function pageHref(query) {
    return `${cfg.page}?q=${encodeURIComponent(query)}`;
  }

  function render(index, query) {
    menu.replaceChildren();
    options = [];
    active = -1;
    if (!query.trim()) return close();
    // Index entries link only to paths on this site.
    const hits = search(index.items, query).filter((e) => localPath(e.u));
    if (hits.length === 0) {
      menu.appendChild(el("div", { class: "folio-search-empty" }, str("search_no_results", "No products match your search.")));
    }
    hits.slice(0, DROPDOWN_MAX).forEach((e, i) => {
      const a = el("a", { href: e.u, id: `${id}-${i}`, role: "option", class: "folio-search-option", tabindex: "-1" });
      if (e.i) a.appendChild(el("img", { src: e.i, alt: "", loading: "lazy", decoding: "async" }));
      else a.appendChild(el("span", { class: "folio-search-noimg", "aria-hidden": "true" }));
      const text = el("span", { class: "folio-search-text" });
      text.appendChild(el("span", { class: "folio-search-name" }, e.n));
      const price = el("span", { class: "folio-search-price" });
      if (e.r) price.appendChild(el("s", {}, e.r)), price.append(" ");
      price.append(e.p);
      text.appendChild(price);
      a.appendChild(text);
      menu.appendChild(a);
      options.push({ node: a, href: e.u });
    });
    if (hits.length > 0) {
      const all = el("a", { href: pageHref(query), id: `${id}-all`, role: "option", class: "folio-search-all", tabindex: "-1" },
        `${str("search_see_all", "See all results")} (${hits.length})`);
      menu.appendChild(all);
      options.push({ node: all, href: all.getAttribute("href") });
    }
    menu.hidden = false;
    input.setAttribute("aria-expanded", "true");
    keepOnScreen();
  }

  // The menu is wider than a narrow box: shift it back inside the window.
  function keepOnScreen() {
    menu.style.transform = "";
    const r = menu.getBoundingClientRect();
    const margin = 8;
    let dx = 0;
    if (r.right > innerWidth - margin) dx = innerWidth - margin - r.right;
    if (r.left + dx < margin) dx = margin - r.left;
    if (dx) menu.style.transform = `translateX(${Math.round(dx)}px)`;
  }

  function update() {
    const query = input.value;
    const mine = ++seq;
    if (!query.trim()) return close();
    loadIndex().then(
      (index) => { if (mine === seq) render(index, query); },
      () => { if (mine === seq) close(); }, // the form still opens the search page
    );
  }

  input.addEventListener("focus", () => { loadIndex().catch(() => {}); if (input.value.trim() && menu.hidden) update(); });
  input.addEventListener("input", update);
  input.addEventListener("keydown", (ev) => {
    if (ev.key === "ArrowDown" || ev.key === "ArrowUp") {
      if (menu.hidden) { update(); return; }
      ev.preventDefault();
      const n = options.length;
      if (!n) return;
      const step = ev.key === "ArrowDown" ? 1 : -1;
      setActive(active < 0 ? (step > 0 ? 0 : n - 1) : (active + step + n) % n);
    } else if (ev.key === "Enter") {
      if (!menu.hidden && active >= 0 && options[active]) {
        ev.preventDefault();
        location.href = options[active].href;
      }
      // Otherwise the form opens the search page.
    } else if (ev.key === "Escape") {
      if (!menu.hidden) { ev.preventDefault(); close(); }
    }
  });
  form.addEventListener("submit", (ev) => {
    if (!input.value.trim()) ev.preventDefault();
  });
  // Close when focus or a click leaves the box (clicks on options follow their link).
  form.addEventListener("focusout", (ev) => {
    if (!form.contains(ev.relatedTarget)) close();
  });
  menu.addEventListener("mousedown", (ev) => ev.preventDefault()); // keep focus in the input
}

/* ── Search page ─────────────────────────────────────────────────────── */

const ESC = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };
const esc = (v) => String(v ?? "").replace(/[&<>"']/g, (c) => ESC[c]);

/**
 * A result's card: the template's HTML (the Product Card design rendered
 * for a product whose fields are __f<name>__ tokens) with the tokens
 * replaced, then without the parts (data-s) the result does not have.
 */
function makeCard(tplHtml, e, cats) {
  const cat = (e.c || []).map((id) => cats.get(id)).find(Boolean);
  const [img, thumb, w, h] = e.im || [];
  const values = {
    slug: e.g,
    title: e.n,
    excerpt: e.e,
    img,
    thumb: thumb || img,
    cat: cat ? cat.name : "",
    catslug: cat ? cat.slug : "",
    sku: e.sk,
    duration: e.d,
    price: e.p,
    regular: e.r,
  };
  const t = document.createElement("template");
  t.innerHTML = tplHtml.replace(/__f([a-z]+)__/g, (m, k) => (k in values ? esc(values[k]) : m));
  const card = t.content;
  const drop = (name, keep) => {
    if (!keep) card.querySelectorAll(`[data-s="${name}"]`).forEach((n) => n.remove());
  };
  drop("image", e.im);
  drop("excerpt", e.e);
  drop("category", cat);
  drop("sku", e.sk);
  drop("duration", e.d);
  drop("from", e.f);
  drop("regular", e.r);
  // The template's image sizes are a placeholder's: use the real ones.
  if (e.im && w) {
    const tw = thumb ? Math.min(600, w) : w;
    const th = Math.max(1, Math.round((h * tw) / w));
    card.querySelectorAll('[data-s="image"] img').forEach((im) => {
      if (im.hasAttribute("width")) im.setAttribute("width", String(tw));
      if (im.hasAttribute("height")) im.setAttribute("height", String(th));
      if (im.hasAttribute("srcset")) {
        im.setAttribute("srcset", thumb ? `/uploads/${thumb} ${tw}w, /uploads/${img} ${w}w` : "");
        if (!thumb) im.removeAttribute("srcset");
      }
    });
  }
  // The template's markers around optional blocks (display:contents) go,
  // so the card is the list's card exactly.
  card.querySelectorAll('div[data-s][style="display:contents"]').forEach((n) => n.replaceWith(...n.childNodes));
  return card;
}

function initPage(root) {
  if (root.dataset.searchReady) return;
  root.dataset.searchReady = "1";
  const form = root.querySelector("[data-search-form]");
  const qInput = form.querySelector('input[name="q"]');
  const catSelect = form.querySelector("[data-search-category]");
  const saleBox = form.querySelector('input[name="sale"]');
  const status = root.querySelector("[data-search-status]");
  const results = root.querySelector("[data-search-results]");
  const more = root.querySelector("[data-search-more]");
  const heading = root.querySelector("[data-search-heading]");
  const tpl = root.querySelector("template[data-search-card]");
  const tplHtml = tpl.innerHTML;
  let cats = new Map();
  const baseTitle = heading.textContent;
  const baseDocTitle = document.title;

  const params = new URLSearchParams(location.search);
  qInput.value = params.get("q") || "";
  saleBox.checked = params.get("sale") === "1";
  let category = params.get("category") || "";

  let index = null;
  let hits = [];
  let shown = 0;

  function syncUrl() {
    const p = new URLSearchParams();
    if (qInput.value.trim()) p.set("q", qInput.value.trim());
    if (catSelect.value) p.set("category", catSelect.value);
    if (saleBox.checked) p.set("sale", "1");
    const qs = p.toString();
    history.replaceState(null, "", location.pathname + (qs ? `?${qs}` : ""));
  }

  function showMore() {
    const frag = document.createDocumentFragment();
    for (const e of hits.slice(shown, shown + PAGE_SIZE)) frag.appendChild(makeCard(tplHtml, e, cats));
    results.appendChild(frag);
    shown = Math.min(hits.length, shown + PAGE_SIZE);
    more.hidden = shown >= hits.length;
  }

  function run() {
    if (!index) return;
    const query = qInput.value;
    const sale = saleBox.checked;
    // The category list offers the categories of the results without it.
    const unfiltered = search(index.items, query, { sale });
    const cats = resultCategories(unfiltered, index.cats);
    if (category && !cats.some((c) => String(c.id) === category)) category = "";
    const keep = catSelect.options[0];
    catSelect.replaceChildren(keep);
    for (const c of cats) {
      catSelect.appendChild(el("option", { value: String(c.id) }, `${c.name} (${c.count})`));
    }
    catSelect.value = category;
    catSelect.hidden = cats.length === 0;

    hits = category ? search(index.items, query, { sale, category }) : unfiltered;
    results.replaceChildren();
    shown = 0;
    showMore();

    const title = !query.trim() && sale ? heading.dataset.saleTitle || baseTitle : baseTitle;
    heading.textContent = title;
    document.title = baseDocTitle.replace(baseTitle, title);
    status.textContent = hits.length
      ? str("search_count", "Products found: {count}").replace("{count}", String(hits.length))
      : str("search_no_results", "No products match your search.");
    syncUrl();
  }

  form.addEventListener("submit", (ev) => { ev.preventDefault(); run(); });
  qInput.addEventListener("input", run);
  saleBox.addEventListener("change", run);
  catSelect.addEventListener("change", () => { category = catSelect.value; run(); });
  more.addEventListener("click", showMore);

  loadIndex().then(
    (data) => {
      index = data;
      cats = new Map((data.cats || []).map((c) => [c.id, c]));
      run();
    },
    () => { status.textContent = str("search_error", "Search is not available right now."); },
  );
}

function init() {
  if (!cfg) return;
  document.querySelectorAll("[data-search-box]").forEach(initBox);
  const page = document.querySelector("[data-search-page]");
  if (page) initPage(page);
}

// folio:render also fires in the admin canvas and after DOM changes.
document.addEventListener("folio:render", init);
if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", init);
else init();
