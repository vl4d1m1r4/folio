// Contact form submission

// ── Cloudflare Turnstile (optional) ─────────────────────────────────────────
// Forms carry a [data-turnstile] placeholder when the backend has Turnstile
// keys. Cloudflare's script is loaded only on pages that have one. The token
// goes in the X-Turnstile-Token header, and as tokens are single-use, each
// widget is reset after every submission attempt.
const turnstileWidgets = new Map(); // placeholder element → widget id

function loadTurnstile() {
  const placeholders = document.querySelectorAll("[data-turnstile]");
  if (!placeholders.length) return;
  window.folioTurnstileReady = () => {
    placeholders.forEach((el) => {
      const id = window.turnstile.render(el, {
        sitekey: el.dataset.sitekey,
        appearance: "interaction-only",
        size: "flexible",
        "response-field": false,
      });
      turnstileWidgets.set(el, id);
    });
  };
  const script = document.createElement("script");
  script.src =
    "https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit&onload=folioTurnstileReady";
  script.async = true;
  document.head.appendChild(script);
}

// The Turnstile widget inside wrapper, or null when Turnstile is off.
function turnstileFor(wrapper) {
  const el = wrapper?.querySelector("[data-turnstile]");
  if (!el) return null;
  const widgetId = () => turnstileWidgets.get(el);
  return {
    errorText:
      el.dataset.verifyError ||
      "Please complete the verification and try again.",
    token() {
      const id = widgetId();
      if (id === undefined || !window.turnstile) return "";
      return window.turnstile.getResponse(id) || "";
    },
    // The invisible check takes a moment after page load and after each
    // reset, so a quick submit waits for it instead of failing.
    async waitToken(timeoutMs = 5000) {
      const end = Date.now() + timeoutMs;
      for (;;) {
        const t = this.token();
        if (t || Date.now() >= end) return t;
        await new Promise((r) => setTimeout(r, 100));
      }
    },
    reset() {
      const id = widgetId();
      if (id !== undefined) window.turnstile?.reset(id);
    },
  };
}

// ── Honeypot ────────────────────────────────────────────────────────────────
// Every public form carries a hidden, nameless trap input (partials/
// honeypot.njk) that people never fill. Each post sends X-Folio-Form:
// "<ms since the form was bound>:<0 empty | 1 filled>"; the backend drops
// posts that are missing it, fill the trap or come too fast.
// The backend's minimum fill time (honeypotMinFill in main.go).
const HONEYPOT_MIN_FILL_MS = 2000;

function honeypotFor(form) {
  const now = () => globalThis.performance?.now?.() ?? Date.now();
  const start = now();
  return {
    // Resolves once the form has been open for the minimum fill time, so a
    // fast autofill submit waits instead of being dropped as a bot.
    async ready() {
      // +50 ms: timers can fire a little early, and the server rejects < 2000.
      const wait = HONEYPOT_MIN_FILL_MS - (now() - start);
      if (wait > 0) await new Promise((r) => setTimeout(r, Math.ceil(wait) + 50));
    },
    header() {
      const elapsed = Math.max(0, Math.round(now() - start));
      const trap = form?.querySelector("[data-folio-hp]")?.value;
      return `${elapsed}:${trap ? 1 : 0}`;
    },
  };
}

// For shop.js (the checkout form): the same widget and trap handling.
globalThis.folioForms = { turnstileFor, honeypotFor };

// Request headers for a form post, or null when no Turnstile token arrived
// in time (the visitor must solve a challenge, or the script is blocked).
async function formHeaders(ts, hp) {
  await hp.ready();
  const headers = {
    "Content-Type": "application/json",
    "X-Folio-Form": hp.header(),
  };
  if (!ts) return headers;
  const token = await ts.waitToken();
  if (!token) return null;
  headers["X-Turnstile-Token"] = token;
  return headers;
}

document.addEventListener("DOMContentLoaded", () => {
  loadTurnstile();

  // ── Contact form ──────────────────────────────────────────────────────────
  document.querySelectorAll("[data-contact-form]").forEach((form) => {
    const wrapper = form.closest("[data-contact-block]") ?? form.parentElement;
    const successMsg = wrapper?.querySelector("[data-contact-success]");
    const errorMsg = wrapper?.querySelector("[data-contact-error]");
    const submit = form.querySelector('button[type="submit"]');
    const errorText =
      form.dataset.error || "Something went wrong. Please try again.";
    const ts = turnstileFor(wrapper);
    const hp = honeypotFor(form);

    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      if (errorMsg) {
        errorMsg.textContent = "";
        errorMsg.classList.add("hidden");
      }
      if (submit) submit.disabled = true;
      const headers = await formHeaders(ts, hp);
      if (!headers) {
        if (errorMsg) {
          errorMsg.textContent = ts.errorText;
          errorMsg.classList.remove("hidden");
        }
        if (submit) submit.disabled = false;
        return;
      }
      form.setAttribute("aria-busy", "true");

      const data = Object.fromEntries(new FormData(form).entries());
      // The page's language, for the visitor's confirmation email.
      const lang = document.documentElement?.lang;
      if (lang) data.lang = lang;

      try {
        const res = await fetch("/api/v1/contact", {
          method: "POST",
          headers,
          body: JSON.stringify(data),
        });
        if (!res.ok) {
          if (res.status === 403 && ts) throw new Error(ts.errorText);
          const err = await res.json().catch(() => ({}));
          throw new Error(err.error || "Submission failed");
        }
        form.reset();
        form.style.display = "none";
        if (successMsg) successMsg.classList.remove("hidden");
      } catch (err) {
        if (errorMsg) {
          errorMsg.textContent = err.message || errorText;
          errorMsg.classList.remove("hidden");
        }
      } finally {
        ts?.reset();
        form.removeAttribute("aria-busy");
        if (submit) submit.disabled = false;
      }
    });
  });

  // ── Newsletter subscribe blocks (multiple on a page) ──────────────────────
  document.querySelectorAll(".newsletter-subscribe-form").forEach((form) => {
    const wrapper =
      form.closest("[data-newsletter-block]") ?? form.parentElement;
    const successEl = wrapper.querySelector(".newsletter-subscribe-success");
    const errorEl = wrapper.querySelector(".newsletter-subscribe-error");
    const ts = turnstileFor(wrapper);
    const hp = honeypotFor(form);

    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      if (errorEl) {
        errorEl.textContent = "";
        errorEl.classList.add("hidden");
      }

      const email = form.querySelector('input[name="email"]')?.value?.trim();
      if (!email) return;

      const submit = form.querySelector('button[type="submit"]');
      if (submit) submit.disabled = true;
      const headers = await formHeaders(ts, hp);
      if (submit) submit.disabled = false;
      if (!headers) {
        if (errorEl) {
          errorEl.textContent = ts.errorText;
          errorEl.classList.remove("hidden");
        }
        return;
      }

      try {
        const res = await fetch("/api/v1/newsletter/subscribe", {
          method: "POST",
          headers,
          body: JSON.stringify({ email }),
        });
        if (!res.ok) {
          if (res.status === 403 && ts) throw new Error(ts.errorText);
          const err = await res.json().catch(() => ({}));
          throw new Error(err.error || "Subscription failed");
        }
        form.style.display = "none";
        if (successEl) successEl.classList.remove("hidden");
      } catch (err) {
        if (errorEl) {
          errorEl.textContent =
            err.message || "Something went wrong. Please try again.";
          errorEl.classList.remove("hidden");
        }
      } finally {
        ts?.reset();
      }
    });
  });

  // ── Unsubscribe page form ─────────────────────────────────────────────────
  const unsubForm = document.getElementById("unsubscribe-form");
  if (unsubForm) {
    const successEl = document.getElementById("unsubscribe-success");
    const errorEl = document.getElementById("unsubscribe-error");
    const successText =
      unsubForm.dataset.success || "You have been unsubscribed successfully.";

    unsubForm.addEventListener("submit", async (e) => {
      e.preventDefault();
      if (errorEl) {
        errorEl.textContent = "";
        errorEl.classList.add("hidden");
      }

      const email = unsubForm
        .querySelector('input[name="email"]')
        ?.value?.trim();
      if (!email) return;

      try {
        const res = await fetch("/api/v1/newsletter/unsubscribe", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ email, token: "ui" }),
        });
        if (!res.ok) {
          const err = await res.json().catch(() => ({}));
          throw new Error(err.error || "Failed to unsubscribe");
        }
        unsubForm.style.display = "none";
        if (successEl) {
          successEl.textContent = successText;
          successEl.classList.remove("hidden");
        }
      } catch (err) {
        if (errorEl) {
          errorEl.textContent =
            err.message || "Something went wrong. Please try again.";
          errorEl.classList.remove("hidden");
        }
      }
    });
  }
});
