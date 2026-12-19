# folio

A self-hostable, multilingual blog platform you can deploy in minutes.

## Features

### Content management
- **Articles** — create and publish posts with a rich-text editor (bold, italic, headings, links, images, lists, tables); cover image, per-language translations, custom slugs, tags, author, and publish date
- **Custom pages** — build free-form pages with the visual block editor and link them in the navigation
- **Media library** — upload images and files; JPEG and PNG uploads are resized and converted to WebP when `cwebp` is available, and every image gets a card thumbnail and a 1200×630 social preview image (removed together with the image on delete)
- **Tags** — manage content tags in Settings → General; reflected live in the article editor and public tag filter
- **Contact submissions** — view and manage enquiries submitted through the public contact form
- **Product catalog (optional)** — enable in Settings → General → Shop to manage products with variants and options, sale prices, VAT, image galleries and categories, with static product, listing and category pages and a visual Product Layout builder. Off by default; a blog-only site is unaffected
- **Newsletter** — view and export the subscriber list; subscribers opt in via the public unsubscribe page

### Shop (optional)
- **Cart and checkout** — with the catalog on and the commerce service enabled (see [Enabling the shop](#enabling-the-shop)), product pages get an Add to cart block, the header a cart icon with a slide-out cart, and each language a cart, checkout and order page
- **Cash on delivery** — buyers order without an account; each order gets a number and a private order page link
- **Stock** — optional per-variant stock tracking: stock is reserved at checkout, taken off when the order ships and released when it is cancelled
- **Shipping zones** — a flat shipping rate per zone with an optional free-shipping threshold; each country belongs to at most one zone
- **Orders** — list, filter and open orders in the admin; mark them shipped, completed, cancelled or refunded, and keep internal notes
- **Order emails** — the buyer gets a confirmation and a shipped or cancelled notice, and the shop owner a new-order notification, through the configured email provider
- **Safe totals** — prices and totals are always recomputed on the server; the browser is never trusted

### Visual page builder
- **WYSIWYG block editor** — drag-and-drop canvas with real-time theme preview; used for the Home page, Header, Footer, and all custom pages
- **Block palette** — three categories of blocks:
  - *Layout:* Container, Slideshow
  - *Content:* Text, Image, Button
  - *Templates:* Hero, Gallery, CTA Band, Rich Text, Image + Text, Testimonials, Newsletter Subscribe, Featured Articles, Latest Articles
- **Article blocks** — Article Grid and Article Card blocks with configurable field slots (image, title, excerpt, date, tag) for embedding article lists anywhere on a page
- **Product blocks** — Product Grid and Product Card for pages and the home layout, plus image, gallery, title, price, excerpt, category, SKU and description blocks for the product page layout (when the catalog is enabled)
- **Header & footer builders** — dedicated builders with Nav Links, Sub-navigation, Social Links, and preset blocks; live preview with your active theme applied
- **Layers panel** — tree view of all blocks with reorder (drag or arrow buttons), hide/show toggle, and delete
- **Per-language content** — every block's text fields are independently translated; copy all translations from another language in one click

### Multilingual
- **N languages** — add any number of languages (BCP-47 codes, LTR/RTL) in Settings → Languages
- **Per-article translations** — each article can have a full translation per language with its own title, body, and slug
- **Per-nav-link labels** — override navigation link labels for each language via the 🌐 popover in Settings → Navigation
- **UI string translations** — translate every built-in page label, button, and message in Settings → Translations; falls back to English when a string is not set

### Public site (Eleventy SSG)
- **Static output** — Eleventy generates a fast, SEO-friendly static site, rebuilt after every admin save
- **Built-in pages** — Home, Articles (with tag filter), Contact form, Unsubscribe
- **Favicon & logo** — configure a browser tab favicon and a header logo image that replaces the site name in the nav

### Theming
- **4 bundled presets** — `default`, `dark`, `minimal`, `warm`; swap instantly from Settings → Theme
- **Live preview** — colour and font changes are previewed in the admin UI before saving
- **Full customisation** — 15 colour tokens, body font + heading font + fallback stack, button / card / input border radii

### Infrastructure
- **Go backend** — Echo v4, SQLite (WAL mode via `modernc.org/sqlite`), JWT authentication, optimistic concurrency
- **React admin UI** — Vite + React 18 + TanStack Query v5 + Tailwind v4
- **Docker-ready** — single image published to GitHub Container Registry; deploy with `docker compose` or the ONCE app server

---

## Quick start

### 1. Prerequisites

- Go 1.22+
- Node.js 20+
- Make

### 2. Configure

Copy the example env file and edit secrets:

```bash
cp .env.example .env
# Edit .env — set a strong JWT_SECRET at minimum
```

Edit `config.yaml` to set your site name and languages:

```yaml
site:
  name: "My Blog"
languages:
  - code: en
    label: English
    dir: ltr
    default: true
```

### 3. Install dependencies & create admin user

```bash
make setup
```

This runs `go mod tidy` and `npm install`, then creates the database at `DB_PATH` (from `.env`, default `backend/blog.db`) with an `admin` user and prints its generated password.

### 4. Start development servers

```bash
make dev
```

| Service | URL |
|---|---|
| Backend API | http://localhost:8080 |
| Admin UI | http://localhost:5173/admin |
| Public site (Eleventy) | http://localhost:8081 |

---

## Admin panel

Log in at `/admin`. The sidebar gives access to:

| Section | Description |
|---|---|
| **Dashboard** | Recent activity overview |
| **Articles** | Create, edit, and publish posts |
| **Pages** | Manage custom pages built with the block editor |
| **Media** | Upload and browse images/files |
| **Contacts** | View contact form submissions |
| **Newsletter** | View and export subscriber list |
| **Products / Product Layout** | Manage the catalog and design the product page (when the catalog is on) |
| **Orders / Shop settings** | Process orders; set cash on delivery, shipping zones, the owner notification email and resync the catalog (when commerce is enabled) |
| **Home Layout** | Design the home page with the visual block editor |
| **Header Layout** | Build the site header with nav and branding blocks |
| **Footer Layout** | Build the site footer with links and social blocks |
| **Settings** | Site-wide configuration (see below) |

### Settings tabs

| Tab | Description |
|---|---|
| **General** | Site name, tagline, public URL, booking URL, contact email, content tags, favicon, and header logo |
| **Navigation** | Build the main navigation bar; choose built-in pages, custom pages, or external URLs; reorder with ▲▼; set per-language labels with 🌐 |
| **Footer & Social** | Footer links (same options as Navigation) and social media profile links shown in the footer |
| **Theme** | Choose a colour preset or fine-tune 15 colour tokens, body font, and border radii; changes preview live in the admin |
| **Languages** | Add or remove site languages; set the default locale; supports LTR and RTL scripts |
| **Translations** | Translate every built-in page label, button, and message for each configured language; blank fields fall back to English |

---

## Production (Docker)

```bash
# Set DOMAIN= in your .env or override on the command line
DOMAIN=myblog.example.com docker compose up -d
```

The `docker-compose.yml` wires together:

- **backend** — compiled Go binary
- **site-builder** — Eleventy build (runs once at startup, then on each rebuild trigger)
- **proxy** — Caddy reverse proxy (automatic HTTPS when `DOMAIN` is set)

---

## Deploy with the ONCE app server (recommended)

[ONCE](https://github.com/basecamp/once) is an open-source app server by 37signals that lets you run multiple
self-hosted web apps on a single machine via a simple terminal UI — no DevOps
knowledge required. folio is built to run on it out of the box.

### How it works

Install the ONCE CLI on any Linux server with one command, then point it at the
folio Docker image. ONCE handles:

- Automatic TLS certificates (via Kamal Proxy)
- Zero-downtime updates
- Daily backups to a local directory (30-day retention)
- A dashboard showing CPU, memory, traffic, and unique visitors
- Running multiple apps side-by-side on the same machine

### Server requirements

Any Linux VPS works (Ubuntu 22.04+ or Debian 12 recommended).

| Scale | RAM | CPU |
|---|---|---|
| Personal / small team | 1 GB | 1 vCPU |
| Medium traffic | 2 GB | 2 vCPU |
| High traffic | 4 GB+ | 4+ vCPU |

Providers: Hetzner, DigitalOcean, Linode, AWS, Vultr — anything works.

### Prerequisites

1. **A domain name** pointed at your server's IP address (DNS A record).
2. **Docker** installed on the server:

```bash
curl -fsSL https://get.docker.com | sh
```

3. **ONCE CLI** installed:

```bash
curl https://get.once.com | sh
```

### 1. Push the folio image

The official image is published to GitHub Container Registry on every tagged release:

```bash
docker pull ghcr.io/vl4d1m1r4/folio:latest
```

Or build and push your own image:

```bash
docker build -t ghcr.io/vl4d1m1r4/folio:latest .
docker push ghcr.io/vl4d1m1r4/folio:latest
```

### 2. Install via ONCE

Run `once` on your server, choose **Custom Docker image**, and enter:

```
Image URL:  ghcr.io/vl4d1m1r4/folio:latest
Hostname:   blog.example.com
```

ONCE will pull the image, configure the proxy, and provision a TLS certificate automatically.

### 3. Set environment variables

From the ONCE dashboard, open your app's **Settings → Environment** and add:

```env
JWT_SECRET=<at-least-32-random-characters>
DB_PATH=/storage/blog.db
UPLOAD_DIR=/storage/uploads
```

> ONCE mounts `/storage` as a persistent volume. Keeping all data there means
> backups and restores work automatically.

### 4. Create an admin account

SSH into the server and run:

```bash
docker exec -it <container-name> ./create-admin
```

The container name is shown in the ONCE dashboard. This creates the user
`admin` and prints a generated password; add `-user <name>` and
`-pass <password>` to choose them, or run it again to reset a password.
`create-admin` works on the database at the container's `DB_PATH` (it prints
the path) and refuses to run if that file doesn't exist, so start the app once
before running it.

If an admin loses their authenticator and recovery codes, turn 2FA off for
that user (the password is unchanged, and existing sessions are signed out):

```bash
docker exec -it <container-name> ./create-admin -user <username> -disable-2fa
```

#### Upgrading: thumbnails for existing images

Images uploaded before thumbnail support get their card thumbnail and social
preview image automatically: on startup the server processes any images still
missing them in the background, then rebuilds the site. Nothing to run by hand.

To run it manually instead (safe to re-run; processed images are skipped):

- Docker: `docker exec -it <container-name> ./backfill-media`
- `deploy/deploy.sh` servers: `sudo -u folio /opt/folio/backfill-media -db /opt/folio/data/blog.db -uploads /opt/folio/uploads`
- Locally: `cd backend && go run ./cmd/backfill-media` (uses the dev server's `DB_PATH` / `UPLOAD_DIR` defaults)

#### Upgrading: serve uploads through the backend

The backend now serves `/uploads` with a sandbox Content-Security-Policy, so
an uploaded SVG, HTML or other file opened directly can't run script on your
site's origin (where it would act with the owner's admin session). Servers set
up from an older `deploy/Caddyfile.server` serve `/uploads` with Caddy's
`file_server`, which drops that header. Replace the `handle /uploads/*` block
in `/etc/caddy/Caddyfile` with `reverse_proxy localhost:8082` (copy it from the
current `deploy/Caddyfile.server`, together with the `@agents` block) and run
`sudo systemctl reload caddy`. The same applies to any proxy or CDN that
serves the upload directory itself.

### 5. Configure your site

Log in at `https://blog.example.com/admin` and use **Settings** to set your
site name, languages, navigation, and theme.

### Updating

ONCE checks for a new image once every 24 hours and redeploys with zero downtime
automatically. You can also trigger an immediate update from the dashboard.

### Backups

Enable automatic backups in **ONCE dashboard → Settings → Backups** by specifying
a local path. ONCE saves a daily snapshot of `/storage` and keeps the last 30 days.

---

## Deploy with Docker Compose (manual)

For full control or if you're not using ONCE:

```bash
# Set DOMAIN= in your .env or override on the command line
DOMAIN=myblog.example.com docker compose up -d
```

The `docker-compose.yml` wires together:

- **backend** — compiled Go binary
- **site-builder** — Eleventy build (runs once at startup, then on each rebuild trigger)
- **proxy** — Caddy reverse proxy (automatic HTTPS when `DOMAIN` is set)

---

## Connect an AI agent

Folio serves an MCP server at `<site URL>/mcp`, so an AI agent (Claude Code,
Claude Desktop, Cursor, …) can build and edit the site. The URL comes from
`SITE_URL` when set, otherwise from Settings → General → URL; until one of them
holds a real URL (not the placeholder `https://yourblog.com`) agents can't use
OAuth. Settings → Agents shows the MCP URL.

Agents authenticate with an OAuth sign-in (the agent opens the admin login) or
with a personal API token sent as `Authorization: Bearer folio_pat_…`. Create a
token in Settings → Agents (choose its scopes and expiry; it is shown once), or
from the command line:

```bash
docker exec -it <container-name> ./create-token --name ci --scopes all
```

`--scopes` takes `all` or a comma-separated list of `content`, `design`,
`settings`, `code`, `catalog` and `booking`. Add `--expires-days N` for an
expiring token, and `--user <username>` when there is more than one admin. Only
the token is printed on stdout. Like `create-admin`, it uses the database at
`DB_PATH` and refuses to run if that file doesn't exist.

To connect with OAuth, add `<site URL>/mcp` as a custom connector (Claude
Desktop, claude.ai) or as an HTTP MCP server (`claude mcp add --transport http
folio https://example.com/mcp` in Claude Code). The client finds Folio's OAuth
endpoints through `/.well-known/oauth-protected-resource` and
`/.well-known/oauth-authorization-server`, registers itself, and opens
`/oauth/authorize` in your browser. Sign in to the admin if asked, check the
app name and the scopes it asks for (untick any you don't want to grant), and
approve. The app then gets an access token valid for an hour and a refresh
token valid for 90 days, replaced each time it's used. Redirect URIs must be
`https`, or `http` on `127.0.0.1` or `localhost` with a port. At most 100 apps
can be registered, and apps never approved within 24 hours are removed.

Revoke tokens and connected apps in Settings → Agents. Changing your password,
or turning two-factor authentication on or off, revokes every agent
credential of that user. If you
change the site URL setting, OAuth-connected apps must reconnect unless
`SITE_URL` pins the old URL; personal API tokens keep working.

## Configuration reference

### `config.yaml`

| Key | Description |
|---|---|
| `site.name` | Blog name shown in nav and `<title>` |
| `site.tagline` | Short descriptor shown in the header |
| `site.url` | Canonical public URL (used for sitemaps and og:url); `$SITE_URL` fills it in while it is the placeholder |
| `site.headline` | Hero headline on the home page |
| `site.bookingUrl` | Optional call-to-action URL |
| `site.contactEmail` | Email shown in CTA band and footer |
| `languages` | Ordered array of `{code, label, dir, default}` objects |
| `tags` | Seed list of content tags (overridden by DB value once saved) |

> All values in `config.yaml` are the **initial seed**. After the first save in Settings → General, the database value takes precedence.

### `theme.json`

CSS custom properties applied to every public page. Pick a preset from `themes/`:

```bash
cp themes/dark.json theme.json
```

Or edit `theme.json` directly, or use Settings → Theme in the admin. Key tokens:

| Token | Description |
|---|---|
| `colors.accent` | Primary action colour (buttons, links) |
| `colors.bg` | Page background |
| `colors.text` | Body text |
| `colors.nav-from/to` | Navigation bar gradient |
| `fonts.body` | Body font family name |
| `radius.button/card/input` | Border radius for each element type |

### Environment variables

| Variable | Default | Description |
|---|---|---|
| `JWT_SECRET` | *(required)* | Secret for signing admin tokens (min 32 chars) |
| `DB_PATH` | `./blog.db` | SQLite database path |
| `PORT` | `8080` | Backend listen port |
| `UPLOAD_DIR` | `./uploads` | Uploaded media directory |
| `EMAIL_PROVIDER` | `msgraph` | Email transport: `smtp` or `msgraph` |
| `SMTP_HOST` | — | SMTP server hostname (e.g. `smtp.gmail.com`) |
| `SMTP_PORT` | `587` | SMTP port (`587` for STARTTLS, `465` for implicit TLS) |
| `SMTP_USER` | — | SMTP auth username |
| `SMTP_PASS` | — | SMTP auth password (use an app password for Gmail) |
| `SMTP_SENDER` | — | From address for outgoing email |
| `MS_GRAPH_TENANT_ID` | — | Azure AD tenant ID (MS Graph provider) |
| `MS_GRAPH_CLIENT_ID` | — | Azure AD app client ID (MS Graph provider) |
| `MS_GRAPH_CLIENT_SECRET` | — | Azure AD app client secret (MS Graph provider) |
| `MS_GRAPH_SENDER` | — | Sender mailbox UPN (MS Graph provider) |
| `SITE_URL` | — | Public URL of the site (absolute http(s), e.g. `https://example.com`). Used for sitemaps, robots.txt and og:url only while Settings → General → URL is empty or still the placeholder `https://yourblog.com`; a URL set there wins. For agents it pins the MCP URL (`<SITE_URL>/mcp`) and OAuth issuer ahead of that setting; see [Connect an AI agent](#connect-an-ai-agent). Not written to the database; the site rebuilds on the next start after it changes |
| `GOATCOUNTER_URL` | — | GoatCounter analytics endpoint injected into pages |
| `TURNSTILE_SITE_KEY` | — | Cloudflare Turnstile site key; with `TURNSTILE_SECRET_KEY`, protects the contact and newsletter forms |
| `TURNSTILE_SECRET_KEY` | — | Cloudflare Turnstile secret key (server-side only); Turnstile stays off unless both keys are set. The site rebuilds on the next start after the keys change |
| `COMMERCE_ENABLED` | — | `true` runs the shop service (cart, checkout, orders); see below |
| `COMMERCE_SECRET` | — | Shared secret between Folio and the shop service; required with `COMMERCE_ENABLED=true`, min 32 chars |
| `COMMERCE_URL` | `http://127.0.0.1:8090` | Where Folio reaches the shop service |
| `COMMERCE_PORT` | `8090` | Port the shop service listens on (always `127.0.0.1`) |
| `COMMERCE_DB_PATH` | `./commerce.db` (Docker: `/storage/commerce.db`) | Shop service database |
| `COMMERCE_SECURE_COOKIES` | `true` | Mark the cart cookie `Secure`; set `false` only for plain-http testing |
| `FOLIO_URL` | `http://127.0.0.1:$PORT` (Docker), else `http://127.0.0.1:8080` | Where the shop service sends order events (Folio's own address) |

### Enabling the shop

The cart, checkout and orders run in a small companion service (`commerce`) that
ships in the same Docker image. It starts only when enabled:

```env
COMMERCE_ENABLED=true
COMMERCE_SECRET=<at-least-32-random-characters>   # openssl rand -hex 32
```

Then turn on the catalog in **Settings → General → Shop**, add the *Add to cart*
block to the Product Layout and the *Cart icon* block to the header, and set up
shipping zones in **Shop settings**. The shop service listens only on
`127.0.0.1`; Folio proxies `/shop/*` to it, so nothing else needs exposing. Its
database lives at `/storage/commerce.db`, next to `blog.db`, so ONCE backups
cover it. Leave `COMMERCE_ENABLED` unset for a blog or catalog-only site.

The shop service is supported in the Docker image only. The bare-server deploy
(`deploy/deploy.sh`) doesn't build or run it, so a site deployed that way can
have the catalog but no cart or checkout.

---

## Email configuration

Email is used to notify you when someone submits the contact form. Configure one provider via `EMAIL_PROVIDER`. When no provider is configured emails are silently skipped (useful during development).

The current provider status is shown read-only in **Admin → Settings → General → Email delivery**.

### SMTP (recommended for most setups)

```env
EMAIL_PROVIDER=smtp
SMTP_HOST=smtp.gmail.com
SMTP_PORT=587
SMTP_USER=you@gmail.com
SMTP_PASS=xxxx xxxx xxxx xxxx
SMTP_SENDER=you@gmail.com
```

Works with any standard SMTP relay. Port `587` uses STARTTLS; port `465` uses implicit TLS.

#### Gmail app password

Gmail requires an **app password** instead of your account password when 2-Step Verification is enabled:

1. Go to **Google Account → Security → 2-Step Verification → App passwords**
2. Create a new app password (name it anything, e.g. *folio*)
3. Copy the 16-character password (spaces are optional) into `SMTP_PASS`

Other common providers:

| Provider | `SMTP_HOST` | `SMTP_PORT` |
|---|---|---|
| Gmail | `smtp.gmail.com` | `587` |
| Outlook / Hotmail | `smtp.office365.com` | `587` |
| Brevo (Sendinblue) | `smtp-relay.brevo.com` | `587` |
| Mailgun | `smtp.mailgun.org` | `587` |
| Amazon SES | `email-smtp.<region>.amazonaws.com` | `587` |
| Postmark | `smtp.postmarkapp.com` | `587` |

### Microsoft Graph (Azure AD)

```env
EMAIL_PROVIDER=msgraph
MS_GRAPH_TENANT_ID=<your-tenant-id>
MS_GRAPH_CLIENT_ID=<your-client-id>
MS_GRAPH_CLIENT_SECRET=<your-client-secret>
MS_GRAPH_SENDER=notifications@yourcompany.com
```

Requires an Azure AD app registration with the `Mail.Send` application permission granted and admin-consented.

---

## License

AGPL-3.0 license
