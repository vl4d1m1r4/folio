import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";

/**
 * Adds ?v=<content hash> to a /site-assets/ URL, so that CDNs and browsers
 * (Cloudflare caches .css/.js by default) fetch the file again only when its
 * content changes.
 *
 * @param {string} url e.g. "/site-assets/tailwind.css"
 * @param {string} assetsDir the directory /site-assets/ is served from
 * @returns {string}
 */
export function assetUrl(url, assetsDir) {
  const file = path.join(assetsDir, url.replace(/^\/site-assets\//, ""));
  let data;
  try {
    data = fs.readFileSync(file);
  } catch {
    return url;
  }
  const hash = crypto.createHash("sha256").update(data).digest("hex").slice(0, 10);
  return `${url}?v=${hash}`;
}
