#!/usr/bin/env bash
# End-to-end check for media variants + social meta tags.
#
# Starts a throwaway backend, uploads an image, publishes an article using it
# as cover, builds the site and asserts on the generated HTML.
#
#   bash site/scripts/check-media-seo.sh            # with site.url set
#   bash site/scripts/check-media-seo.sh --no-url   # with an empty site.url
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
NO_URL=0
[ "${1:-}" = "--no-url" ] && NO_URL=1

TMP="$(mktemp -d)"
PORT="${CHECK_PORT:-18089}"
BASE="http://localhost:$PORT"
SERVER_PID=""
cleanup() {
  [ -n "$SERVER_PID" ] && kill "$SERVER_PID" 2>/dev/null || true
  rm -rf "$TMP"
}
trap cleanup EXIT

fail() { echo "FAIL: $*" >&2; exit 1; }
pass() { echo "ok   $*"; }

SITE_URL="https://example.test"
[ "$NO_URL" = 1 ] && SITE_URL=""
cat > "$TMP/config.yaml" <<EOF
site:
  name: "Check Blog"
  tagline: "Checking"
  url: "$SITE_URL"
languages:
  - code: "en"
    label: "English"
    dir: "ltr"
    default: true
EOF
cp "$ROOT/theme.json" "$TMP/theme.json"
mkdir -p "$TMP/uploads"

echo "→ building backend"
(cd "$ROOT/backend" && CGO_ENABLED=0 go build -o "$TMP/server" ./cmd/server && go build -o "$TMP/create-admin" ./cmd/create-admin)

echo "→ starting backend on :$PORT"
CONFIG_PATH="$TMP/config.yaml" DB_PATH="$TMP/blog.db" UPLOAD_DIR="$TMP/uploads" \
  JWT_SECRET=check-secret PORT="$PORT" SITE_BUILD_SCRIPT=/bin/true \
  "$TMP/server" >"$TMP/server.log" 2>&1 &
SERVER_PID=$!
for _ in $(seq 1 40); do
  curl -sf "$BASE/up" >/dev/null 2>&1 && break
  sleep 0.25
done
curl -sf "$BASE/up" >/dev/null || { cat "$TMP/server.log"; fail "backend did not start"; }

"$TMP/create-admin" -db "$TMP/blog.db" -user admin -pass test1234 >/dev/null
TOKEN="$(curl -sf -X POST "$BASE/api/v1/auth/login" -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"test1234"}' | python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])')"

echo "→ uploading a 2400x1200 PNG"
python3 - "$TMP/cover.png" <<'PY'
import struct, sys, zlib
w, h = 2400, 1200
row = b"\x00" + bytes([30, 120, 200]) * w
raw = row * h
def chunk(t, d): return struct.pack(">I", len(d)) + t + d + struct.pack(">I", zlib.crc32(t + d) & 0xffffffff)
png = b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0)) \
    + chunk(b"IDAT", zlib.compress(raw, 9)) + chunk(b"IEND", b"")
open(sys.argv[1], "wb").write(png)
PY
MEDIA="$(curl -sf -X POST "$BASE/api/v1/admin/media" -H "Authorization: Bearer $TOKEN" -F "file=@$TMP/cover.png")"
FILENAME="$(echo "$MEDIA" | python3 -c 'import json,sys; print(json.load(sys.stdin)["filename"])')"
OG="$(echo "$MEDIA" | python3 -c 'import json,sys; print(json.load(sys.stdin)["og_filename"])')"
[ -n "$OG" ] || fail "upload produced no og_filename: $MEDIA"
pass "upload produced variants ($MEDIA)"

echo "→ publishing article"
PUBLISHED="$(date -u -d '-1 hour' +%Y-%m-%dT%H:%M:%SZ)"
curl -sf -X POST "$BASE/api/v1/admin/articles" -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d "{\"cover_image_path\":\"$FILENAME\",\"published_at\":\"$PUBLISHED\",\"translations\":[{\"lang_code\":\"en\",\"slug\":\"media-check\",\"title\":\"Media Check\",\"excerpt\":\"Checking previews\",\"body\":\"<p>Body</p>\"}]}" >/dev/null

echo "→ building site"
BUILD_LOG="$TMP/build.log"
(cd "$ROOT/site" && BACKEND_URL="$BASE" SITE_DIST="$TMP/dist" bash build.sh) >"$BUILD_LOG" 2>&1 \
  || { tail -30 "$BUILD_LOG"; fail "site build failed"; }

ARTICLE="$TMP/dist/en/articles/media-check.html"
LIST="$TMP/dist/en/articles/index.html"
[ -f "$ARTICLE" ] || fail "article page not generated"

if [ "$NO_URL" = 0 ]; then
  grep -q "property=\"og:image\" content=\"https://example.test/uploads/$OG\"" "$ARTICLE" || fail "og:image missing or wrong"
  pass "og:image is absolute and points at the social JPEG"
  grep -q 'name="twitter:card" content="summary_large_image"' "$ARTICLE" || fail "twitter:card summary_large_image missing"
  pass "twitter:card summary_large_image"
  grep -q 'property="og:url" content="https://example.test/en/articles/media-check.html"' "$ARTICLE" || fail "og:url missing"
  pass "og:url"
else
  grep -q 'property="og:image"' "$ARTICLE" && fail "og:image emitted without site.url"
  pass "no og:image without site.url"
  grep -q 'name="twitter:card" content="summary"' "$ARTICLE" || fail "twitter:card summary missing"
  pass "twitter:card summary"
  grep -q "site.url is empty" "$BUILD_LOG" || fail "missing site.url warning in build log"
  pass "build warns about empty site.url"
fi
grep -q 'property="og:title" content="Media Check"' "$ARTICLE" || fail "og:title missing"
pass "og:title"
grep -q 'fetchpriority="high"' "$ARTICLE" || fail "cover is not high priority"
pass "cover fetchpriority=high"
grep -q -- "-thumb\." "$LIST" || fail "article list does not use the thumbnail"
grep -q 'srcset=' "$LIST" || fail "article list has no srcset"
pass "article list uses thumbnail + srcset"
grep -q 'property="og:site_name" content="Check Blog"' "$TMP/dist/en/articles/index.html" || fail "og:site_name missing on list page"
pass "og:site_name on non-article pages"

echo "→ switching to a block-built article layout and rebuilding"
curl -sf -X PUT "$BASE/api/v1/admin/settings" -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"article_sections":[{"id":"cover","type":"article-image","visible":true,"order":0,"config":{}}]}' >/dev/null
(cd "$ROOT/site" && BACKEND_URL="$BASE" SITE_DIST="$TMP/dist" bash build.sh) >"$BUILD_LOG" 2>&1 \
  || { tail -30 "$BUILD_LOG"; fail "site rebuild failed"; }
grep -q "id=\"article-cover\"" "$ARTICLE" && fail "block layout not used (fallback cover rendered)"
grep -q "src=\"/uploads/$FILENAME\"" "$ARTICLE" || fail "block-layout cover does not use the main image"
grep -q 'fetchpriority="high"' "$ARTICLE" || fail "block-layout cover is not high priority"
grep -q -- "-thumb\." "$ARTICLE" && fail "block-layout cover uses the thumbnail"
pass "block-layout cover is the full image with fetchpriority=high"

echo "ALL CHECKS PASSED"
