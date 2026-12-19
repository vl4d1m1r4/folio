import { test } from "node:test";
import assert from "node:assert/strict";
import {
  translatedConfig,
  translatedField,
} from "../src/components/admin/wysiwyg/blockText.ts";

const button = {
  config: { label: "Kontakt", href: "/mk/kontakt/", variant: "filled" },
  translations: { en: { label: "Contact", href: "/en/contact/" } },
};

test("translatedField: a link per language in the layout builders", () => {
  assert.equal(translatedField(button, "home", "en", "href"), "/en/contact/");
  assert.equal(translatedField(button, "home", "mk", "href"), "/mk/kontakt/");
  assert.equal(translatedField(button, "page", "en", "href"), "/mk/kontakt/");
});

test("translatedConfig: the given keys come from the active language", () => {
  assert.deepEqual(translatedConfig(button, "home", "en", ["href"]), {
    label: "Kontakt",
    href: "/en/contact/",
    variant: "filled",
  });
  // Falls back to config when the language has no value, and ignores
  // translations in a page tree.
  assert.equal(translatedConfig(button, "article", "de", ["href"]).href, "/mk/kontakt/");
  assert.equal(translatedConfig(button, "page", "en", ["href"]).href, "/mk/kontakt/");
  // Only the listed keys are taken over.
  assert.equal(translatedConfig(button, "home", "en", ["href"]).label, "Kontakt");
});
