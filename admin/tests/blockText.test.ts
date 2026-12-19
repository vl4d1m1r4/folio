import { test } from "node:test";
import assert from "node:assert/strict";
import {
  sharedFieldView,
  setSharedField,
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

// Links and alt texts: config is the value every language shares, a
// translation overrides it for one language.
const linked = () => ({
  config: { label: "Kontakt", href: "/kontakt/" },
  translations: {
    mk: { label: "Kontakt", href: "/old/" },
    en: { label: "Contact", href: "/en/contact/" },
  } as Record<string, Record<string, unknown>>,
});

test("setSharedField: the default language writes config and drops its override", () => {
  const b = linked();
  const out = setSharedField(b, "home", "mk", "mk", "href", "/new/");
  assert.equal(out.config.href, "/new/");
  assert.deepEqual(out.translations, {
    mk: { label: "Kontakt" },
    en: { label: "Contact", href: "/en/contact/" },
  });
  // The input is not modified.
  assert.equal(b.translations.mk.href, "/old/");
  assert.equal(b.config.href, "/kontakt/");
});

test("setSharedField: an empty language entry is removed with its last key", () => {
  const out = setSharedField(
    { config: { href: "/a/" }, translations: { mk: { href: "/b/" } } },
    "article",
    "mk",
    "mk",
    "href",
    "/c/",
  );
  assert.deepEqual(out, { config: { href: "/c/" }, translations: {} });
});

test("setSharedField: another language writes its own override", () => {
  const out = setSharedField(linked(), "home", "en", "mk", "href", "/en/about/");
  assert.equal(out.config.href, "/kontakt/");
  assert.equal(out.translations?.en.href, "/en/about/");
  assert.equal(out.translations?.mk.href, "/old/");
  // A block without translations gets them.
  const fresh = setSharedField({ config: { alt: "Влез" } }, "product", "en", "mk", "alt", "Entrance");
  assert.deepEqual(fresh, { config: { alt: "Влез" }, translations: { en: { alt: "Entrance" } } });
});

test("setSharedField: clearing an override removes it", () => {
  const out = setSharedField(linked(), "home", "en", "mk", "href", "");
  assert.deepEqual(out.translations?.en, { label: "Contact" });
  assert.equal(out.config.href, "/kontakt/");
});

test("setSharedField: page trees keep the value in config", () => {
  const out = setSharedField(linked(), "page", "en", "mk", "href", "/x/");
  assert.equal(out.config.href, "/x/");
  assert.equal(out.translations?.en.href, "/en/contact/");
});

test("sharedFieldView: what the input shows", () => {
  const labels = { mk: "Македонски", en: "English" };
  assert.deepEqual(sharedFieldView(linked(), "home", "mk", "mk", "href", labels), {
    value: "/old/",
    placeholder: undefined,
    hint: undefined,
  });
  assert.deepEqual(sharedFieldView(linked(), "home", "en", "mk", "href", labels), {
    value: "/en/contact/",
    placeholder: "/kontakt/",
    hint: "(English only — leave empty to use the Македонски value)",
  });
  const noOverride = { config: { href: "/kontakt/" } };
  assert.equal(sharedFieldView(noOverride, "home", "en", "mk", "href", labels).value, "");
  assert.deepEqual(sharedFieldView(noOverride, "page", "en", "mk", "href", labels), {
    value: "/kontakt/",
    placeholder: undefined,
    hint: undefined,
  });
});

test("translatedField: an empty link override falls back to the shared link", () => {
  const block = {
    config: { cta_url: "folio:page/1", href: "/x/", linkUrl: "/a/", label: "Shared" },
    translations: { en: { cta_url: "", href: "", linkUrl: "", label: "" } },
  };
  assert.equal(translatedField(block, "home", "en", "cta_url"), "folio:page/1");
  assert.equal(translatedField(block, "home", "en", "href"), "/x/");
  assert.equal(translatedConfig(block, "home", "en", ["linkUrl"]).linkUrl, "/a/");
  // Text stays an override even when empty.
  assert.equal(translatedField(block, "home", "en", "label"), "");
});
