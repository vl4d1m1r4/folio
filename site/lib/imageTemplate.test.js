// image.njk builds width/height into a string it prints unescaped, so the
// values must never reach it as markup.
import test from "node:test";
import assert from "node:assert";
import path from "node:path";
import { fileURLToPath } from "node:url";
import nunjucks from "nunjucks";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

const env = new nunjucks.Environment(
  new nunjucks.FileSystemLoader(path.join(__dirname, "../src/_includes")),
  { autoescape: true },
);
const render = (config) =>
  env.render("partials/blocks/image.njk", { b: { config: { src: "/uploads/a.webp", ...config } } });

test("image.njk keeps numeric width/height", () => {
  const html = render({ imgWidth: 800, imgHeight: "600" });
  assert.match(html, / width="800" height="600"/);
});

test("image.njk never prints a non-numeric width/height as markup", () => {
  const html = render({ imgWidth: '1" onerror="alert(1)', imgHeight: "2" });
  assert.doesNotMatch(html, /onerror/);
  assert.match(html, / width="1" height="2"/);
  const dropped = render({ imgWidth: '" onerror="alert(1)', imgHeight: "2" });
  assert.doesNotMatch(dropped, /onerror|width=/);
});
