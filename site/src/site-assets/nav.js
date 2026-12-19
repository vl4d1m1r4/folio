// Mobile nav toggle + language switcher toggle

document.addEventListener("DOMContentLoaded", () => {
  // ── Active nav link ──────────────────────────────────────────────────────
  const path = window.location.pathname;
  const accentColor = getComputedStyle(document.documentElement)
    .getPropertyValue("--color-accent")
    .trim();
  const textColor = getComputedStyle(document.documentElement)
    .getPropertyValue("--color-text")
    .trim();

  document.querySelectorAll("[data-nav-href]").forEach((link) => {
    const href = link.getAttribute("data-nav-href");
    const normalizedPath = path.replace(/\/index\.html$/, "/");
    // Count path segments to distinguish Home (/{lang}/) from sections (/{lang}/articles/)
    const hrefSegments = href
      .replace(/^\/|\/$/g, "")
      .split("/")
      .filter(Boolean).length;
    const isHome = hrefSegments <= 1; // e.g. /en/ has 1 segment
    const isActive = isHome
      ? normalizedPath === href || normalizedPath === href.slice(0, -1)
      : normalizedPath.startsWith(href);

    if (isActive) {
      link.dataset.active = "1";
      link.style.color = accentColor || "var(--color-accent)";
      link.style.fontWeight = "600";
    }
  });
  // ── Mobile hamburger ─────────────────────────────────────────────────────
  const toggle = document.querySelector("[data-nav-toggle]");
  const mobileMenu = document.querySelector("[data-mobile-menu]");
  if (toggle && mobileMenu) {
    toggle.addEventListener("click", () => {
      mobileMenu.classList.toggle("hidden");
    });
  }

  // ── Desktop language switcher ────────────────────────────────────────────
  const langToggle = document.querySelector("[data-lang-toggle]");
  const langMenu = document.querySelector("[data-lang-menu]");
  if (langToggle && langMenu) {
    langToggle.addEventListener("click", (e) => {
      e.stopPropagation();
      langMenu.classList.toggle("hidden");
    });
    document.addEventListener("click", () => langMenu.classList.add("hidden"));
  }
  // ── Desktop dropdown menus (hover to open) ──────────────────────────────────
  function closeAllDropdowns() {
    document
      .querySelectorAll("[data-dropdown-menu]")
      .forEach((m) => m.classList.add("hidden"));
    document.querySelectorAll("[data-dropdown] [data-chevron]").forEach((c) => {
      c.style.transform = "";
    });
  }

  document.querySelectorAll("[data-dropdown]").forEach((dropdown) => {
    const menu = dropdown.querySelector("[data-dropdown-menu]");
    const chevron = dropdown.querySelector("[data-chevron]");
    if (!menu) return;

    let closeTimer = null;

    function openDropdown() {
      clearTimeout(closeTimer);
      closeAllDropdowns();
      menu.classList.remove("hidden");
      if (chevron) chevron.style.transform = "rotate(180deg)";
    }

    function scheduleClose() {
      closeTimer = setTimeout(() => {
        menu.classList.add("hidden");
        if (chevron) chevron.style.transform = "";
      }, 120);
    }

    dropdown.addEventListener("mouseenter", openDropdown);
    dropdown.addEventListener("mouseleave", scheduleClose);
    menu.addEventListener("mouseenter", () => clearTimeout(closeTimer));
    menu.addEventListener("mouseleave", scheduleClose);
  });

  // ── Mobile accordion dropdowns (chevron-only toggle) ─────────────────────────
  document.querySelectorAll("[data-mobile-dropdown]").forEach((dropdown) => {
    const chevronBtn = dropdown.querySelector("[data-mobile-dropdown-toggle]");
    const menu = dropdown.querySelector("[data-mobile-dropdown-menu]");
    const chevron = chevronBtn?.querySelector("[data-chevron]");
    if (!chevronBtn || !menu) return;

    chevronBtn.addEventListener("click", () => {
      const isOpen = !menu.classList.contains("hidden");
      menu.classList.toggle("hidden");
      if (chevron) chevron.style.transform = isOpen ? "" : "rotate(180deg)";
    });
  });

  // ── Sub-navigation block, expand and dropdown modes ─────────────────────────
  // The server renders every child visible; collapsing is done here so the
  // links stay reachable without JavaScript.
  const wireToggles = (root, onSync, onClick) => {
    const items = [];
    root.querySelectorAll("li.folio-subnav-item.has-children").forEach((li) => {
      const kids = li.querySelector(":scope > .folio-subnav-children");
      const toggles = li.querySelectorAll(":scope > .folio-subnav-toggle");
      if (!kids || !toggles.length) return;
      const chevron = li.querySelector(":scope > .folio-subnav-toggle [data-chevron]");
      const sync = (open) => {
        kids.hidden = !open;
        li.classList.toggle("is-open", open);
        toggles.forEach((t) => {
          t.hidden = false;
          t.setAttribute("aria-expanded", open ? "true" : "false");
        });
        if (chevron && !root.closest("[data-subnav='dropdown']"))
          chevron.style.transform = open ? "rotate(180deg)" : "";
        if (open && onSync) onSync(li);
      };
      const item = { li, kids, toggles, sync, isOpen: () => !kids.hidden };
      items.push(item);
      sync(li.classList.contains("is-open"));
      toggles.forEach((t) =>
        t.addEventListener("click", () => {
          if (onClick && onClick(item)) return;
          sync(kids.hidden);
        }),
      );
    });
    return items;
  };

  document.querySelectorAll('[data-subnav="expand"]').forEach((root) => {
    root.classList.add("folio-subnav--js");
    wireToggles(root);
  });

  // Dropdown: hover / keyboard focus / tap opens a parent's panel from md up;
  // below md a burger opens the whole list and parents expand in place.
  const desktop = window.matchMedia("(min-width: 768px)");
  const canHover = window.matchMedia("(hover: hover) and (pointer: fine)");
  let pointerFocus = false;
  document.addEventListener("pointerdown", () => { pointerFocus = true; }, true);
  document.addEventListener("keydown", () => { pointerFocus = false; }, true);

  document.querySelectorAll('[data-subnav="dropdown"]').forEach((root) => {
    const burger = root.querySelector(":scope > .folio-subnav-burger");
    root.classList.add("folio-subnav--js");
    let items = [];
    let suppress = false;
    const closeOthers = (keep) => {
      // Ancestors of `keep` stay open, so a nested parent keeps its panel.
      items.forEach((it) => {
        if (it.li !== keep && !(keep && it.li.contains(keep)) && it.isOpen()) it.sync(false);
      });
    };
    // A click right after hover opened the panel keeps it open (the pointer
    // user meant "open"); later clicks toggle as usual.
    const hoverOpened = new Set();
    items = wireToggles(
      root,
      (li) => { if (desktop.matches) closeOthers(li); },
      (it) => {
        if (!hoverOpened.has(it)) return false;
        hoverOpened.delete(it);
        if (!it.isOpen()) it.sync(true);
        return true;
      },
    );
    // Panels always start closed in dropdown mode.
    items.forEach((it) => it.sync(false));

    const setMenu = (open) => {
      if (open && burger)
        root.style.setProperty("--folio-subnav-top", Math.round(burger.getBoundingClientRect().bottom + 8) + "px");
      root.classList.toggle("is-open", open);
      if (burger) burger.setAttribute("aria-expanded", open ? "true" : "false");
    };
    if (burger) {
      burger.hidden = false;
      burger.addEventListener("click", () => setMenu(!root.classList.contains("is-open")));
    }

    items.forEach((it) => {
      let timer = null;
      it.li.addEventListener("mouseenter", () => {
        if (!desktop.matches || !canHover.matches) return;
        clearTimeout(timer);
        if (!it.isOpen()) { it.sync(true); hoverOpened.add(it); }
      });
      it.li.addEventListener("mouseleave", () => {
        if (!desktop.matches || !canHover.matches) return;
        clearTimeout(timer);
        timer = setTimeout(() => {
          hoverOpened.delete(it);
          if (!it.li.contains(document.activeElement) || pointerFocus) it.sync(false);
        }, 150);
      });
      // Keyboard focus opens the panel; a pointer press leaves that to click.
      it.li.addEventListener("focusin", () => {
        if (desktop.matches && !pointerFocus && !suppress) it.sync(true);
      });
      it.li.addEventListener("focusout", (e) => {
        if (desktop.matches && !it.li.contains(e.relatedTarget)) it.sync(false);
      });
    });

    // Document level: Escape closes this block's open panel wherever focus is.
    document.addEventListener("keydown", (e) => {
      if (e.key !== "Escape") return;
      const open = items.filter((it) => it.isOpen() && it.li.contains(document.activeElement)).pop()
        || items.filter((it) => it.isOpen()).pop();
      if (open) {
        open.sync(false);
        hoverOpened.delete(open);
        if (root.contains(document.activeElement) || document.activeElement === document.body) {
          suppress = true;
          open.toggles[open.toggles.length - 1].focus();
          suppress = false;
        }
      } else if (root.classList.contains("is-open")) {
        setMenu(false);
        if (burger && root.contains(document.activeElement)) burger.focus();
      }
    });
    document.addEventListener("click", (e) => {
      if (root.contains(e.target)) return;
      closeOthers(null);
      setMenu(false);
    });
    desktop.addEventListener("change", () => { closeOthers(null); setMenu(false); });
  });
});
