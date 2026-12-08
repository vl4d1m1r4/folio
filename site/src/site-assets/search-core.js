/**
 * search-core.js — product search without a server (no DOM).
 * Used by search.js in the browser, by site/lib/searchIndex.js at build time
 * and by site/lib/searchCore.test.js.
 *
 * Text is compared as a "skeleton": lowercased, Cyrillic written in Latin,
 * accents dropped and the Latin digraphs of single Cyrillic letters folded
 * (ch → c, sh → s, zh → z, gj → g, kj → k, lj → l, nj → n, dz → z, dj → d).
 * "кауч", "kauč", "kauch" and "kauc" all become "kauc", so a buyer may type
 * in either script, with or without accents.
 */

const CYRILLIC = {
  а: "a", б: "b", в: "v", г: "g", д: "d", ѓ: "g", ђ: "d", е: "e", ё: "e",
  ж: "z", з: "z", ѕ: "z", и: "i", і: "i", ї: "i", й: "j", ј: "j", к: "k",
  л: "l", љ: "l", м: "m", н: "n", њ: "n", о: "o", п: "p", р: "r", с: "s",
  т: "t", ќ: "k", ћ: "c", у: "u", ў: "u", ф: "f", х: "h", ц: "c", ч: "c",
  џ: "z", ш: "s", щ: "s", ъ: "a", ы: "i", ь: "", э: "e", ю: "ju", я: "ja",
  є: "e", ґ: "g",
};

const DIGRAPHS = /ch|sh|zh|gj|kj|lj|nj|dz|dj/g;

/** The skeleton of a text: see the file comment. Non-letters become spaces. */
export function skeleton(text) {
  let s = String(text ?? "").toLowerCase();
  s = s.replace(/[\u0400-\u04ff]/g, (ch) => CYRILLIC[ch] ?? ch);
  s = s.normalize("NFD").replace(/[\u0300-\u036f]/g, "");
  s = s.replace(/[đ]/g, "d").replace(/[ß]/g, "ss");
  s = s.replace(DIGRAPHS, (d) => d[0]);
  return s.replace(/[^\p{L}\p{N}]+/gu, " ").trim();
}

/**
 * The query's words, as skeletons, without duplicates. A word of five or
 * more letters loses its final vowel, a light stemming for the inflected
 * Slavic languages: "столица" (stolica) then also finds "столици" (stolici).
 */
export function queryWords(query) {
  const words = skeleton(query)
    .split(" ")
    .filter(Boolean)
    .map((w) => (w.length >= 5 && /[aeiou]$/.test(w) ? w.slice(0, -1) : w));
  return [...new Set(words)];
}

/**
 * How well an entry matches, lower is better; -1 when it does not.
 * Every query word must appear in the entry's keys (`k`). Then:
 *   0  the name starts with the whole query
 *   1  every word starts a word of the name
 *   2  every word is in the name
 *   3  the rest (a category, a SKU or the middle of a word)
 * An empty query matches everything at 3.
 */
export function score(entry, words, phrase) {
  const keys = entry.k ?? "";
  if (!words.every((w) => keys.includes(w))) return -1;
  if (words.length === 0) return 3;
  const name = entry._n ?? (entry._n = skeleton(entry.n));
  if (phrase && name.startsWith(phrase)) return 0;
  const starts = (w) => name.startsWith(w) || name.includes(" " + w);
  if (words.every(starts)) return 1;
  if (words.every((w) => name.includes(w))) return 2;
  return 3;
}

/**
 * The entries that match query and filters, best first; equal scores keep
 * the index's order (the catalog's order). Filters: sale (only entries on
 * sale), category (a category id the entry must have).
 */
export function search(entries, query, { sale = false, category = null } = {}) {
  const words = queryWords(query);
  const phrase = words.join(" ");
  const hits = [];
  (entries || []).forEach((e, i) => {
    if (sale && !e.s) return;
    if (category != null && category !== "" && !(e.c || []).includes(Number(category))) return;
    const sc = score(e, words, phrase);
    if (sc >= 0) hits.push({ e, sc, i });
  });
  hits.sort((a, b) => a.sc - b.sc || a.i - b.i);
  return hits.map((h) => h.e);
}

/**
 * The categories of a result list, most products first, as
 * [{id, name, count}], named from the index's category table.
 */
export function resultCategories(results, categories) {
  const counts = new Map();
  for (const e of results) {
    for (const id of e.c || []) counts.set(id, (counts.get(id) || 0) + 1);
  }
  const names = new Map((categories || []).map((c) => [c.id, c.name]));
  return [...counts]
    .filter(([id]) => names.has(id))
    .map(([id, count]) => ({ id, name: names.get(id), count }))
    .sort((a, b) => b.count - a.count || a.name.localeCompare(b.name));
}
