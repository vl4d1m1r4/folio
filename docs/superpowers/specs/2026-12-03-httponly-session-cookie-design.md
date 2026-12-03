# HttpOnly Session Cookie — Design (short)

Date: 2026-12-03
Status: Draft, awaiting approval

## Intent

The admin JWT lives in `localStorage` (`blog_admin_token`), readable by any script on
the origin — including admin-authored global JS and site-only HTML (analytics) on the
public site, which shares the origin. Move it into an `HttpOnly` cookie so no script can
read or exfiltrate it. Defense in depth; follow-up to the global custom code work.

## Goals / non-goals / anti-goals

- **Goal:** the token is never visible to JavaScript; the admin keeps working unchanged
  for the user (login, logout, 401 → login page).
- **Non-goals:** server-side revocation (logout only clears the cookie; a copied token is
  valid until its 24 h expiry), Bearer-token API access for scripts/integrations (add when
  needed), a separate admin origin, changing the 24 h lifetime, sliding sessions.
- **Anti-goals:** cross-site requests riding the cookie (CSRF); the sandboxed editor
  canvas or the public site being able to read the session.
- **Accepted limit:** same-origin scripts (global JS on the public site) can still *make*
  admin requests while an admin is logged in in that browser — the browser attaches the
  cookie. Only a separate admin origin closes that.

## Approaches (picked: A)

- **A. Same JWT, in an HttpOnly cookie — chosen.** Smallest change; keeps the stateless
  JWT; revocation can be layered on later (C) without changing the cookie.
- B. Server-side sessions table — immediate revocation, but a migration, a DB lookup per
  request and cleanup. Not needed now.
- C. A + per-user `token_version` — revocation on logout/password change at one lookup
  per request. Deferred until needed.

## Design

### Backend
- **Cookie:** name `folio_session`, value = the signed JWT, `HttpOnly`, `SameSite=Strict`,
  `Path=/api`, `Max-Age` = token TTL (24 h), `Secure` when `c.Scheme() == "https"`
  (Echo honours `X-Forwarded-Proto`, which Caddy / Kamal Proxy set). Plain-HTTP dev and
  `docker compose` without a domain keep working.
- `POST /api/v1/auth/login` — on success sets the cookie; body is `{expires_at}` only
  (no token).
- `POST /api/v1/auth/refresh` (unused today) — re-issues the cookie, body `{expires_at}`.
- New `GET /api/v1/auth/me` (JWT-protected) — `{username, expires_at}`; the admin uses it
  on load to learn whether it is logged in.
- New `POST /api/v1/auth/logout` — clears the cookie (`Max-Age=-1`, same attributes);
  always 204, no auth required.
- `JWTMiddleware` reads the token **only** from the `folio_session` cookie; the
  `Authorization` header is ignored. Same 401 JSON as today.
- **CSRF guard** (new middleware) on every unsafe method (`POST/PUT/PATCH/DELETE`) under
  `/api/v1/auth/*` and `/api/v1/admin/*`, including login (login CSRF):
  - `Sec-Fetch-Site` present → allow only `same-origin` or `none`; else 403.
  - `Sec-Fetch-Site` absent → if `Origin` present, its host must equal the request host;
    else 403. No `Origin` either → allow (non-browser client; it can't carry a victim's
    cookie). Primary defence remains `SameSite=Strict`.
  - Note: the Vite dev proxy rewrites `Host` (`changeOrigin`), so the `Origin`/`Host`
    fallback would fail in dev — but browsers send `Sec-Fetch-Site: same-origin` there,
    which takes precedence.
- CORS stays `AllowOrigins: *` **without** credentials, so no other origin can make
  credentialed reads.

### Admin
- `client.ts`: remove `getToken/setToken/clearToken` and the `Authorization` header;
  requests send the cookie automatically (same-origin `fetch`). Keep the `auth` flag only
  for the 401 → `auth:unauthorized` handling. `login` returns `{expires_at}`; add
  `adminApi.me()` and `adminApi.logout()`.
- `AuthContext`: state is `"checking" | "in" | "out"`. On mount it calls `me()`
  (`"in"` on 200, `"out"` on 401) and the app shows the existing `Loading` screen while
  `"checking"`. `login()` → `"in"`; `logout()` awaits `adminApi.logout()` then `"out"`;
  `auth:unauthorized` → `"out"`. On load, remove any leftover `blog_admin_token` from
  `localStorage`.
- Existing logged-in users are logged out once (their old localStorage token is ignored).

### Docs
- `CLAUDE.md` admin conventions: auth is an HttpOnly `folio_session` cookie; no token in JS.

## Testing
- Go: middleware accepts the cookie, rejects a missing/invalid/expired cookie and ignores
  a valid `Authorization: Bearer` header; login sets the cookie with the right attributes
  (and `Secure` with `X-Forwarded-Proto: https`) and no token in the body; logout clears
  it; `me` returns the username; the CSRF guard allows same-origin / none / no-header and
  rejects `cross-site`, `same-site` and a mismatched `Origin`.
- Admin: `npm run build`; headless-browser check of login → reload stays logged in →
  logout → reload shows login; `document.cookie` does not contain `folio_session`.

## Left to the builder
- Exact file split for the CSRF middleware and test helpers.
