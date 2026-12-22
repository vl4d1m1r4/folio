#!/usr/bin/env bash
set -e
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

if [ -n "$SITE_DIST" ]; then
    # Build into a temp directory first; only replace the live dir on success.
    SITE_DIST_TMP="${SITE_DIST}.tmp.$$"
    OLD_DIST="${SITE_DIST}.old.$$"

    # Clean any leftover temp dirs from previous failed builds
    rm -rf "${SITE_DIST}.tmp."* "${SITE_DIST}.old."* 2>/dev/null || true

    # Ensure temp dir is removed if the build fails
    cleanup() { rm -rf "$SITE_DIST_TMP"; }
    trap cleanup EXIT

    # The tools run under node directly: npm run / npx would each stay alive
    # beside them (~50 MB apiece), which counts on a small shared VM.
    # Keep the Tailwind arguments in step with "build:css" in package.json.
    # tailwind.css depends only on the site sources (content saved in the admin
    # reaches it through the safelist), so a content save reuses the last one.
    # The stamp hashes what Tailwind reads: the scanned templates and scripts
    # (tailwind.config.js "content"), style.css, the config and its version.
    css_stamp_file=.cache/tailwind.sha256
    css_stamp=$(
        { find src \( -name '*.njk' -o -name '*.html' -o -name '*.js' \) -type f
          echo src/site-assets/style.css
          echo tailwind.config.js
          echo node_modules/tailwindcss/package.json
        } | LC_ALL=C sort | xargs sha256sum | sha256sum | cut -d' ' -f1
    )
    if [ -s src/site-assets/tailwind.css ] && [ "$(cat "$css_stamp_file" 2>/dev/null)" = "$css_stamp" ]; then
        echo "[folio] Tailwind CSS is up to date."
    else
        echo "[folio] Building Tailwind CSS …"
        node node_modules/.bin/tailwindcss -i src/site-assets/style.css -o src/site-assets/tailwind.css --minify
        mkdir -p .cache
        echo "$css_stamp" > "$css_stamp_file"
    fi

    echo "[folio] Building site into ${SITE_DIST_TMP} …"
    node node_modules/.bin/eleventy --output "$SITE_DIST_TMP"

    echo "[folio] Build succeeded. Swapping into ${SITE_DIST} …"
    # Atomic-ish swap: move live aside, move new into place, remove old
    if [ -d "$SITE_DIST" ]; then
        mv "$SITE_DIST" "$OLD_DIST"
    fi
    mv "$SITE_DIST_TMP" "$SITE_DIST"
    rm -rf "$OLD_DIST"

    # Disable cleanup trap — swap succeeded
    trap - EXIT
    echo "[folio] Site updated."
else
    npm run build
fi
