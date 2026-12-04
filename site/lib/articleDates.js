/**
 * Whether an article's "Updated <date>" should be shown: only when its content
 * changed on a later calendar day (UTC) than it was published. Mirrored in the
 * admin canvas (iframeRenderer.ts / ArticleBuilderPage.tsx).
 *
 * @param {string|null|undefined} publishedAt ISO timestamp
 * @param {string|null|undefined} contentUpdatedAt ISO timestamp
 * @returns {boolean}
 */
export function showUpdatedDate(publishedAt, contentUpdatedAt) {
  if (!publishedAt || !contentUpdatedAt) return false;
  return String(contentUpdatedAt).slice(0, 10) > String(publishedAt).slice(0, 10);
}
