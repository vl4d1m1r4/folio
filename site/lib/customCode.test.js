import { test } from "node:test";
import assert from "node:assert/strict";
import {
  escapeStyleContent,
  escapeScriptContent,
  fetchCustomCode,
} from "./customCode.js";

test("escapeStyleContent neutralises closing style tag", () => {
  assert.equal(
    escapeStyleContent("a{}</style><script>x</script>"),
    "a{}<\\/style><script>x</script>",
  );
  assert.equal(escapeStyleContent("</STYLE>"), "<\\/STYLE>");
});

test("escapeScriptContent neutralises closing script tag", () => {
  assert.equal(escapeScriptContent('s="</script>"'), 's="<\\/script>"');
  assert.equal(escapeScriptContent("</ScRiPt"), "<\\/ScRiPt");
});

test("escape helpers pass ordinary code through", () => {
  assert.equal(escapeStyleContent(".a>.b{color:red}"), ".a>.b{color:red}");
  assert.equal(escapeScriptContent("if(a<b){}"), "if(a<b){}");
});

test("fetchCustomCode returns empty strings when backend is unreachable", async () => {
  assert.deepEqual(await fetchCustomCode("http://127.0.0.1:1"), {
    css: "",
    js: "",
    site_html: "",
  });
});
