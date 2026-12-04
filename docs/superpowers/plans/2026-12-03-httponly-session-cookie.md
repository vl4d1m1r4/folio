# HttpOnly Session Cookie Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Move the admin JWT from `localStorage` into an `HttpOnly` `folio_session` cookie, with `me`/`logout` endpoints and a CSRF guard.

**Architecture:** The backend issues the existing 24 h JWT as a cookie and reads it only from there; a small middleware rejects cross-site unsafe requests. The admin stops handling tokens and learns its auth state from `GET /auth/me`.

**Tech Stack:** Go/Echo v4, golang-jwt v5 (backend); React 19 (admin).

**Spec:** `docs/superpowers/specs/2026-12-03-httponly-session-cookie-design.md`

## Global Constraints

- Cookie: name `folio_session`; `HttpOnly`; `SameSite=Strict`; `Path=/api`; `MaxAge` = token TTL (24 h); `Secure` iff `c.Scheme() == "https"`.
- Clearing the cookie: same name/path/flags, `MaxAge: -1`, empty value.
- Login/refresh body: `{"expires_at": <RFC3339>}` — never a token. `me` body: `{"username", "expires_at"}`. Logout: 204, no auth.
- `JWTMiddleware` reads only the cookie; `Authorization` is ignored. 401 body unchanged: `{"error":"unauthorized"}`.
- CSRF guard on `POST/PUT/PATCH/DELETE` under `/api/v1/auth/*` and `/api/v1/admin/*`: `Sec-Fetch-Site` ∈ {`same-origin`, `none`} → allow; other value → 403; absent → `Origin` host must equal request host (403 otherwise); no `Origin` → allow. 403 body `{"error":"cross-site request blocked"}`.
- No Bearer fallback, no revocation, CORS unchanged.
- Branch `feat/httponly-session-cookie` (already created from latest `origin/main`). Conventional Commits, scopes `backend` / `admin`.

## Review Focus

1. **Behind a TLS proxy** (`X-Forwarded-Proto: https`) the cookie must be `Secure`; on plain HTTP it must not be (or dev login breaks) — test in Task 1.
2. **Vite dev proxy rewrites `Host`**: a same-origin request with `Sec-Fetch-Site: same-origin` and a mismatched `Origin`/`Host` must be allowed — test in Task 2.
3. **Stale `localStorage` token / `Authorization` header** must grant nothing — test in Task 1; cleanup in Task 3.
4. **Expired cookie** → 401 and the admin lands on login, not a blank screen — test in Task 1; browser check in Task 3.
5. **Logout with an already-invalid cookie** still clears it and returns 204 — test in Task 1.

---

### Task 1: Backend — session cookie, middleware, auth endpoints

**Files:**
- Modify: `backend/internal/middleware/auth.go` (cookie name const, read cookie)
- Modify: `backend/internal/api/handlers/auth.go` (cookie set/clear, `Login`, `Refresh`, new `Me`, `Logout`)
- Modify: `backend/cmd/server/main.go:~269-270` (routes)
- Create: `backend/internal/api/handlers/auth_cookie_test.go`

**Interfaces:**
- Produces: `middleware.SessionCookie = "folio_session"`; `func (h *AuthHandler) Me(c echo.Context) error`; `func (h *AuthHandler) Logout(c echo.Context) error`; routes `GET /api/v1/auth/me` (JWT), `POST /api/v1/auth/logout` (no JWT).

- [ ] **Step 1: Failing tests** (`auth_cookie_test.go`; in-memory DB, admin created with a bcrypt hash via the repository; call handlers through an `echo.New()` with the routes registered as in `main.go`):
  - `TestLogin_SetsHttpOnlyCookie`: 200; `Set-Cookie` `folio_session` with HttpOnly, SameSite=Strict, Path=/api, MaxAge 86400, **not** Secure; body has `expires_at` and no `token` key.
  - `TestLogin_SecureBehindTLSProxy`: with `X-Forwarded-Proto: https` → cookie `Secure`.
  - `TestLogin_BadPassword_NoCookie`: 401, no `Set-Cookie`.
  - `TestMiddleware_AcceptsCookie`: `GET /api/v1/auth/me` with the login cookie → 200 `{"username":"admin", "expires_at":…}`.
  - `TestMiddleware_IgnoresBearerHeader`: valid JWT only in `Authorization: Bearer` → 401.
  - `TestMiddleware_RejectsExpiredOrGarbage`: expired JWT (signed with the secret) and `"garbage"` in the cookie → 401.
  - `TestLogout_ClearsCookie`: with and without a cookie → 204, `Set-Cookie folio_session=` with MaxAge < 0, Path=/api.
  - `TestRefresh_ReissuesCookie`: with cookie → 200, new `folio_session` cookie, no `token` in body.
- [ ] **Step 2: Run** `cd backend && go test ./internal/api/handlers -run 'Login_|Middleware_|Logout_|Refresh_' -v` → FAIL (`h.Me undefined` / assertions).
- [ ] **Step 3: Implement.** Handlers get `setSessionCookie(c, token string, expires time.Time)` and `clearSessionCookie(c)` in `auth.go`; `Login`/`Refresh` respond `{expires_at}`; `Me` reads `c.Get("user")` claims. Middleware: `c.Cookie(SessionCookie)`; missing/empty → 401.
- [ ] **Step 4: Run** `cd backend && go vet ./... && go test ./...` → PASS.
- [ ] **Step 5: Commit** `feat(backend)!: move the admin session into an HttpOnly cookie` with a `BREAKING CHANGE:` footer (API clients can no longer use `Authorization: Bearer`; login no longer returns the token).

---

### Task 2: Backend — CSRF guard

**Files:**
- Create: `backend/internal/middleware/csrf.go`
- Create: `backend/internal/middleware/csrf_test.go`
- Modify: `backend/cmd/server/main.go` (apply to the auth POSTs and the `admin` group)

**Interfaces:**
- Produces: `func SameOrigin() echo.MiddlewareFunc`.

- [ ] **Step 1: Failing tests** (`csrf_test.go`, table-driven over a handler returning 200):
  - GET with `Sec-Fetch-Site: cross-site` → 200 (safe method).
  - POST `same-origin` → 200; `none` → 200; `cross-site` → 403; `same-site` → 403.
  - POST no `Sec-Fetch-Site`, `Origin: http://evil.test`, Host `folio.test` → 403; `Origin: https://folio.test` → 200; no Origin → 200.
  - POST `Sec-Fetch-Site: same-origin`, `Origin: http://localhost:5173`, Host `localhost:8080` (Vite proxy) → 200.
  - DELETE/PUT `cross-site` → 403. 403 body is `{"error":"cross-site request blocked"}`.
- [ ] **Step 2: Run** `cd backend && go test ./internal/middleware -run SameOrigin -v` → FAIL (undefined).
- [ ] **Step 3: Implement** `SameOrigin()`; Origin host comparison via `url.Parse(origin).Host == c.Request().Host`. Wire: `api.POST("/auth/login", authH.Login, loginLimit, SameOrigin())`, refresh and logout with `SameOrigin()`, and `admin := api.Group("/admin", SameOrigin(), JWTMiddleware(...))`.
- [ ] **Step 4: Run** `cd backend && go vet ./... && go test ./...` → PASS.
- [ ] **Step 5: Commit** `feat(backend): reject cross-site writes to auth and admin endpoints`.

---

### Task 3: Admin — cookie-based auth state

**Files:**
- Modify: `admin/src/api/client.ts` (remove token helpers + header; `login` type; add `me`, `logout`)
- Modify: `admin/src/contexts/AuthContext.tsx`
- Modify: `admin/src/layouts/AdminLayout.tsx:~135` (loading while checking)
- Modify: `CLAUDE.md` (Admin conventions bullet on auth)

**Interfaces:**
- Consumes: Task 1 endpoints.
- Produces: `adminApi.login(u,p): Promise<{expires_at: string}>`, `adminApi.me(): Promise<{username: string; expires_at: string}>`, `adminApi.logout(): Promise<void>`; `useAuth()` → `{ status: "checking" | "in" | "out"; isAuthenticated: boolean; login; logout: () => Promise<void> }`.

- [ ] **Step 1: client.ts.** Delete `TOKEN_KEY/getToken/setToken/clearToken` and the header block; keep `auth` for the 401 path (dispatch `auth:unauthorized`). `me` uses `auth: false` (a 401 there means "logged out", not a redirect loop) and is handled by the context. `logout` is `POST /auth/logout`.
- [ ] **Step 2: AuthContext.** Initial `"checking"`; on mount `localStorage.removeItem("blog_admin_token")`, then `me()` → `"in"` / catch → `"out"`. `login` → `"in"`; `logout` awaits `adminApi.logout()` (ignore errors) → `"out"`; `auth:unauthorized` → `"out"`. `isAuthenticated = status === "in"`.
- [ ] **Step 3: AdminLayout.** While `status === "checking"` render the same centered "Loading…" markup as `App.tsx`'s `Loading`; redirect to login only on `"out"`. Header logout button awaits `logout()`.
- [ ] **Step 4: CLAUDE.md.** Replace the `localStorage` sentence: auth is an HttpOnly `folio_session` cookie set by `/auth/login`; JS never sees the token; `AuthContext` checks `/auth/me` on load; writes must be same-origin (CSRF guard).
- [ ] **Step 5: Verify.** `cd admin && npm run build` → exit 0. Headless Chromium against a scratch backend serving `admin/dist`: login → lands in admin; `document.cookie` has no `folio_session`; `localStorage` has no `blog_admin_token`; reload stays logged in; an admin page loads data; logout → login page; reload stays on login; an expired cookie (set manually) → login page, no blank screen.
- [ ] **Step 6: Commit** `feat(admin): use the HttpOnly session cookie instead of a stored token`.
