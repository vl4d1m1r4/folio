#!/usr/bin/env bash
# Run an isolated local Folio instance under .local/ (own DB, uploads, site build).
# Never touches backend/blog.db or the default dev port 8080, and ignores .env.
# Also runs the commerce service on FOLIO_LOCAL_COMMERCE_PORT (default 18090);
# COMMERCE_PAYMENT_MOCK=true is set for it (the mock card gateway at
# /shop/pay/mock) unless FOLIO_LOCAL_PAYMENT_MOCK=0.
# FOLIO_LOCAL_COMMERCE=0 starts Folio without it (blog-only / catalog-only).
# FOLIO_LOCAL_DIR (default .local, relative to the repo) and FOLIO_LOCAL_PORT
# run a second instance side by side, e.g. FOLIO_LOCAL_DIR=.local-dma
# FOLIO_LOCAL_PORT=18180 FOLIO_LOCAL_COMMERCE=0 (each with its own data).
# SITE_URL is passed through to the server (the host's public URL); unset by default.
#
# Usage: scripts/local-instance.sh start|stop|reset|rebuild
#        scripts/local-instance.sh api <METHOD> <path> [json-body]
#        scripts/local-instance.sh sql <statement>
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
LOCAL="${FOLIO_LOCAL_DIR:-.local}"
case "$LOCAL" in /*) ;; *) LOCAL="$ROOT/$LOCAL" ;; esac
PORT="${FOLIO_LOCAL_PORT:-18080}"
BASE="http://localhost:$PORT"
ADMIN_USER="admin"
ADMIN_PASS="local-admin"
COOKIES="$LOCAL/cookies.txt"
PIDFILE="$LOCAL/server.pid"
COMMERCE_PORT="${FOLIO_LOCAL_COMMERCE_PORT:-18090}"
COMMERCE_PIDFILE="$LOCAL/commerce.pid"
WITH_COMMERCE=1
[ "${FOLIO_LOCAL_COMMERCE:-1}" = "0" ] && WITH_COMMERCE=0

login() {
  curl -sS -f -c "$COOKIES" -X POST -H 'Content-Type: application/json' \
    -d "{\"username\":\"$ADMIN_USER\",\"password\":\"$ADMIN_PASS\"}" \
    "$BASE/api/v1/auth/login" >/dev/null
}

# api_call METHOD PATH [BODY]: prints body, then "HTTP <code>" on its own line.
api_call() {
  local method="$1" path="$2" body="${3:-}" out
  local args=(-sS -b "$COOKIES" -c "$COOKIES" -X "$method" -H 'Content-Type: application/json'
              -w '\nHTTP %{http_code}' "$BASE/api/v1$path")
  [ -n "$body" ] && args+=(-d "$body")
  out="$(curl "${args[@]}")"
  printf '%s\n' "$out"
}

cmd_api() {
  [ $# -ge 2 ] || { echo "usage: $0 api <METHOD> <path> [json-body]" >&2; exit 2; }
  local out
  out="$(api_call "$@")"
  if [ "${out##*HTTP }" = "401" ]; then
    login
    out="$(api_call "$@")"
  fi
  printf '%s\n' "$out"
}

cmd_start() {
  if [ -f "$PIDFILE" ] && kill -0 "$(cat "$PIDFILE")" 2>/dev/null; then
    echo "Already running (pid $(cat "$PIDFILE")) at $BASE"
    # Folio runs with commerce but commerce was stopped: bring it back.
    if curl -sf "$BASE/api/v1/config/shop" | grep -q '"commerce":true' \
       && ! { [ -f "$COMMERCE_PIDFILE" ] && kill -0 "$(cat "$COMMERCE_PIDFILE")" 2>/dev/null; }; then
      start_commerce
      echo "  Commerce restarted: 127.0.0.1:$COMMERCE_PORT (pid $(cat "$COMMERCE_PIDFILE"))"
    fi
    return 0
  fi
  # Another server on our port would pass the readiness check below while
  # ours fails to bind, and create-admin would then race its migrations.
  local p ports=("$PORT")
  if [ "$WITH_COMMERCE" = 1 ] && ! { [ -f "$COMMERCE_PIDFILE" ] && kill -0 "$(cat "$COMMERCE_PIDFILE")" 2>/dev/null; }; then
    ports+=("$COMMERCE_PORT")
  fi
  for p in "${ports[@]}"; do
    if curl -s -o /dev/null --max-time 2 "http://127.0.0.1:$p/"; then
      echo "Port $p is already in use; set another FOLIO_LOCAL_PORT or FOLIO_LOCAL_COMMERCE_PORT" >&2
      exit 1
    fi
  done
  mkdir -p "$LOCAL/uploads" "$LOCAL/site-dist"
  [ -f "$ROOT/admin/dist/index.html" ] || \
    echo "WARNING: admin/dist/index.html is missing; /admin will not work (run: cd admin && npm run build)" >&2

  (cd "$ROOT/backend" \
    && go build -o "$LOCAL/folio-server" ./cmd/server \
    && go build -o "$LOCAL/create-admin" ./cmd/create-admin)

  if [ ! -s "$LOCAL/jwt_secret" ]; then
    (umask 077; head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n' > "$LOCAL/jwt_secret")
  fi

  local commerce_enabled="" commerce_secret=""
  if [ "$WITH_COMMERCE" = 1 ]; then
    start_commerce
    commerce_enabled="true"
    commerce_secret="$(cat "$LOCAL/commerce_secret")"
  fi

  # Run from backend/ so ../config.yaml resolves. Every variable is set
  # explicitly so nothing from the environment or a .env leaks in.
  (
    cd "$ROOT/backend"
    PORT="$PORT" \
    DB_PATH="$LOCAL/folio.db" \
    UPLOAD_DIR="$LOCAL/uploads" \
    SITE_DIST="$LOCAL/site-dist" \
    ADMIN_DIST="$ROOT/admin/dist" \
    SITE_BUILD_SCRIPT="$ROOT/site/build.sh" \
    BACKEND_URL="$BASE" \
    JWT_SECRET="$(cat "$LOCAL/jwt_secret")" \
    EMAIL_PROVIDER="" MS_GRAPH_TENANT_ID="" MS_GRAPH_CLIENT_ID="" MS_GRAPH_CLIENT_SECRET="" \
    MS_GRAPH_SENDER="" SMTP_HOST="" SMTP_PORT="" SMTP_USER="" SMTP_PASS="" SMTP_SENDER="" \
    TURNSTILE_SITE_KEY="" TURNSTILE_SECRET_KEY="" CONTACT_EMAIL="" \
    SITE_URL="${SITE_URL:-}" \
    COMMERCE_ENABLED="$commerce_enabled" COMMERCE_SECRET="$commerce_secret" \
    COMMERCE_URL="http://127.0.0.1:$COMMERCE_PORT" \
    nohup "$LOCAL/folio-server" >"$LOCAL/server.log" 2>&1 &
    echo $! > "$PIDFILE"
  )

  local i ok=0
  for i in $(seq 1 60); do
    if curl -sf -o /dev/null "$BASE/up"; then ok=1; break; fi
    if ! kill -0 "$(cat "$PIDFILE")" 2>/dev/null; then break; fi
    sleep 0.5
  done
  if [ "$ok" != 1 ]; then
    echo "Server did not become ready; see $LOCAL/server.log" >&2
    tail -20 "$LOCAL/server.log" >&2 || true
    cmd_stop
    exit 1
  fi

  "$LOCAL/create-admin" -db "$LOCAL/folio.db" -user "$ADMIN_USER" -pass "$ADMIN_PASS"
  login

  # Build through the server, not build.sh directly: its rebuild lock queues
  # this behind the startup rebuild check, so two builds never overlap.
  echo "Building site ..."
  cmd_rebuild >"$LOCAL/site-build.log" 2>&1 \
    || { echo "Site build failed; see $LOCAL/site-build.log and $LOCAL/server.log" >&2; exit 1; }

  echo "Folio local instance running (pid $(cat "$PIDFILE"))"
  echo "  Site:  $BASE/"
  echo "  Admin: $BASE/admin/  ($ADMIN_USER / $ADMIN_PASS)"
  echo "  Log:   $LOCAL/server.log"
  if [ "$WITH_COMMERCE" = 1 ]; then
    echo "  Commerce: 127.0.0.1:$COMMERCE_PORT (pid $(cat "$COMMERCE_PIDFILE"), log $LOCAL/commerce.log)"
  else
    echo "  Commerce: off (FOLIO_LOCAL_COMMERCE=0)"
  fi
}

# start_commerce builds and starts the commerce service, and waits until it
# answers its health check. Its env is set explicitly, like Folio's.
start_commerce() {
  (cd "$ROOT/commerce" && go build -o "$LOCAL/folio-commerce" ./cmd/commerce)
  if [ ! -s "$LOCAL/commerce_secret" ]; then
    (umask 077; head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n' > "$LOCAL/commerce_secret")
  fi
  if [ -f "$COMMERCE_PIDFILE" ] && kill -0 "$(cat "$COMMERCE_PIDFILE")" 2>/dev/null; then
    return 0
  fi
  (
    cd "$LOCAL"
    COMMERCE_PORT="$COMMERCE_PORT" \
    COMMERCE_DB_PATH="$LOCAL/commerce.db" \
    COMMERCE_SECRET="$(cat "$LOCAL/commerce_secret")" \
    COMMERCE_SECURE_COOKIES=false \
    COMMERCE_PAYMENT_MOCK="$([ "${FOLIO_LOCAL_PAYMENT_MOCK:-1}" = "0" ] && echo false || echo true)" \
    FOLIO_URL="http://127.0.0.1:$PORT" \
    nohup "$LOCAL/folio-commerce" >"$LOCAL/commerce.log" 2>&1 &
    echo $! > "$COMMERCE_PIDFILE"
  )
  local i
  for i in $(seq 1 40); do
    if curl -sf -o /dev/null "http://127.0.0.1:$COMMERCE_PORT/shop/api/health"; then return 0; fi
    if ! kill -0 "$(cat "$COMMERCE_PIDFILE")" 2>/dev/null; then break; fi
    sleep 0.25
  done
  echo "Commerce did not become ready; see $LOCAL/commerce.log" >&2
  tail -20 "$LOCAL/commerce.log" >&2 || true
  stop_pid "$COMMERCE_PIDFILE"
  exit 1
}

# stop_pid PIDFILE: stops that process (TERM, then KILL after 5 s).
stop_pid() {
  local pidfile="$1"
  if [ -f "$pidfile" ]; then
    local pid; pid="$(cat "$pidfile")"
    if kill -0 "$pid" 2>/dev/null; then
      kill "$pid" 2>/dev/null || true
      for _ in $(seq 1 20); do kill -0 "$pid" 2>/dev/null || break; sleep 0.25; done
      kill -9 "$pid" 2>/dev/null || true
    fi
    rm -f "$pidfile"
  fi
}

cmd_stop() {
  stop_pid "$PIDFILE"
  stop_pid "$COMMERCE_PIDFILE"
}

# reset removes everything under the instance folder, the commerce DB included.
cmd_reset() {
  cmd_stop
  rm -rf "$LOCAL"
}

cmd_rebuild() {
  local log="$LOCAL/server.log" before out
  before="$(grep -c '\[site rebuild\] \(OK\|ERROR\)' "$log" || true)"
  out="$(cmd_api POST /admin/rebuild)"
  printf '%s\n' "$out"
  case "${out##*HTTP }" in
    200) return 0 ;;
    202) ;;
    *) return 1 ;;
  esac
  # Server timed out waiting; poll the log until the build finishes (5 min max).
  local i n
  for i in $(seq 1 300); do
    n="$(grep -c '\[site rebuild\] \(OK\|ERROR\)' "$log" || true)"
    if [ "$n" -gt "$before" ]; then
      if grep '\[site rebuild\] \(OK\|ERROR\)' "$log" | tail -1 | grep -q 'ERROR'; then
        echo "Rebuild failed; see $log" >&2
        return 1
      fi
      echo "Rebuild finished"
      return 0
    fi
    sleep 1
  done
  echo "Timed out waiting for rebuild" >&2
  return 1
}

cmd_sql() {
  [ $# -ge 1 ] || { echo "usage: $0 sql <statement>" >&2; exit 2; }
  sqlite3 "$LOCAL/folio.db" "$1"
}

c="${1:-}"; [ $# -gt 0 ] && shift
case "$c" in
  start) cmd_start ;;
  stop) cmd_stop ;;
  reset) cmd_reset ;;
  api) cmd_api "$@" ;;
  rebuild) cmd_rebuild ;;
  sql) cmd_sql "$@" ;;
  *) echo "usage: $0 start|stop|reset|api|rebuild|sql" >&2; exit 2 ;;
esac
