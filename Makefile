.PHONY: setup dev build docker-up docker-down clean

# ── Setup: install deps, run migrations, create admin user ─────────────────────
setup:
	@echo "→ Installing admin UI dependencies…"
	cd admin && npm install
	@echo "→ Installing site dependencies…"
	cd site && npm install
	@echo "→ Downloading Go dependencies…"
	cd backend && go mod tidy
	@echo "→ Running database migrations…"
	@mkdir -p data
	@DB_PATH=./data/blog.db cd backend && go run ./cmd/server/main.go --migrate-only 2>/dev/null || true
	@echo "→ Creating admin user…"
	@# -db is passed explicitly so create-admin may create the database on a
	@# fresh checkout; it uses the same DB_PATH (.env) as make dev.
	@set -a; [ -f .env ] && . ./.env; set +a; \
	cd backend && go run ./cmd/create-admin -db "$${DB_PATH:-./blog.db}"

# ── Dev: start backend + site (Eleventy) in watch mode ─────────────────────────
dev:
	@set -a; [ -f .env ] && . ./.env; set +a; \
	port="$${PORT:-8080}"; \
	echo "→ Starting backend on :$$port and site on :8081…"; \
	(cd backend && go run ./cmd/server/main.go) & \
	if [ "$${COMMERCE_ENABLED:-}" = "true" ]; then \
		echo "→ Starting commerce on :$${COMMERCE_PORT:-8090}…"; \
		(cd commerce && COMMERCE_SECURE_COOKIES=false go run ./cmd/commerce) & \
	fi; \
	cd site && BACKEND_URL="http://localhost:$$port" npm run dev

# ── Build: compile Go binary + build site ──────────────────────────────────────
build:
	@echo "→ Building Go binary…"
	cd backend && go build -o ../dist/folio-server ./cmd/server/main.go
	cd commerce && go build -o ../dist/folio-commerce ./cmd/commerce
	@echo "→ Building admin UI…"
	cd admin && npm run build
	@echo "→ Building site…"
	cd site && npm run build
	@echo "✓ Build artifacts in dist/"

# ── Docker ─────────────────────────────────────────────────────────────────────
docker-up:
	docker compose up --build -d
	@echo "✓ Running at http://localhost"

docker-down:
	docker compose down

# ── Cleanup ────────────────────────────────────────────────────────────────────
clean:
	rm -rf dist/ admin/dist/ site/dist/
