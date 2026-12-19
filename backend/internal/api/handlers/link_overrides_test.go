package handlers

import (
	"encoding/json"
	"testing"
)

// An empty per-language link (href, cta_url, linkUrl) is no override: the
// shared config value applies. Other empty texts still override.
func TestEmptyLinkOverrideFallsBack(t *testing.T) {
	// An mk-default site: the shared CTA link is in config, en carries "".
	var blocks []map[string]json.RawMessage
	raw := `[{"id":"h","type":"hero","config":{"cta_url":"folio:page/1","cta_label":"Повеќе"},
	  "translations":{"en":{"cta_label":"More","cta_url":"","subheadline":""}}},
	 {"id":"c","type":"container","config":{},"children":[
	  {"id":"b","type":"button","config":{"href":"/mk/x/","label":"X"},"translations":{"en":{"href":""}}},
	  {"id":"i","type":"image","config":{"linkUrl":"/a/"},"translations":{"en":{"linkUrl":"/en/a/"}}}]}]`
	if err := json.Unmarshal([]byte(raw), &blocks); err != nil {
		t.Fatal(err)
	}
	resolveBlockTranslations(blocks, "en")
	cfg := func(b map[string]json.RawMessage) map[string]any {
		var c map[string]any
		_ = json.Unmarshal(b["config"], &c)
		return c
	}
	hero := cfg(blocks[0])
	if hero["cta_url"] != "folio:page/1" || hero["cta_label"] != "More" {
		t.Errorf("hero config = %v", hero)
	}
	if v, ok := hero["subheadline"]; !ok || v != "" {
		t.Errorf("empty text override dropped: %v", hero)
	}
	var kids []map[string]json.RawMessage
	_ = json.Unmarshal(blocks[1]["children"], &kids)
	if c := cfg(kids[0]); c["href"] != "/mk/x/" {
		t.Errorf("button href = %v", c["href"])
	}
	if c := cfg(kids[1]); c["linkUrl"] != "/en/a/" {
		t.Errorf("image linkUrl = %v", c["linkUrl"])
	}
}
