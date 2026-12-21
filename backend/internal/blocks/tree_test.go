package blocks

import (
	"encoding/json"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func leaf(id string) Block {
	return Block{ID: id, Type: "demo-text", Visible: true, Config: map[string]any{}}
}

func ids(bs []Block) []string {
	var out []string
	for _, b := range bs {
		out = append(out, b.ID)
	}
	return out
}

func checkOrders(t *testing.T, bs []Block) {
	t.Helper()
	for i, b := range bs {
		if b.Order != i {
			t.Fatalf("%s: order %d at index %d", b.ID, b.Order, i)
		}
		checkOrders(t, b.Children)
	}
}

func TestTreeInsertMoveDeleteRenumber(t *testing.T) {
	box := Block{ID: "box", Type: "demo-box", Visible: true, Config: map[string]any{}}
	tree := []Block{leaf("a"), box}

	tree, err := Insert(tree, "", 1, leaf("b"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ids(tree), []string{"a", "b", "box"}) {
		t.Fatalf("after insert: %v", ids(tree))
	}
	tree, err = Insert(tree, "box", -1, leaf("c"))
	if err != nil {
		t.Fatal(err)
	}
	tree, err = Insert(tree, "box", 99, leaf("d"))
	if err != nil {
		t.Fatal(err)
	}
	tree, err = Insert(tree, "box", 0, leaf("e"))
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(tree[2].Children); !reflect.DeepEqual(got, []string{"e", "c", "d"}) {
		t.Fatalf("box children: %v", got)
	}
	checkOrders(t, tree)
	if _, err := Insert(tree, "missing", 0, leaf("z")); err == nil {
		t.Fatal("insert into a missing parent must fail")
	}

	b, parent, idx, ok := Find(tree, "d")
	if !ok || b.ID != "d" || parent != "box" || idx != 2 {
		t.Fatalf("Find(d) = %v %q %d %v", b, parent, idx, ok)
	}

	before := ids(tree)
	tree2, err := Move(tree, "a", "box", 1)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ids(tree), before) {
		t.Fatal("Move must not modify its input")
	}
	if !reflect.DeepEqual(ids(tree2), []string{"b", "box"}) || !reflect.DeepEqual(ids(tree2[1].Children), []string{"e", "a", "c", "d"}) {
		t.Fatalf("after move: %v / %v", ids(tree2), ids(tree2[1].Children))
	}
	checkOrders(t, tree2)

	tree3, err := Move(tree2, "d", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ids(tree3), []string{"d", "b", "box"}) {
		t.Fatalf("move to root: %v", ids(tree3))
	}
	checkOrders(t, tree3)

	tree4, removed, err := Delete(tree3, "e")
	if err != nil {
		t.Fatal(err)
	}
	if removed.ID != "e" || !reflect.DeepEqual(ids(tree4[2].Children), []string{"a", "c"}) {
		t.Fatalf("after delete: %v", ids(tree4[2].Children))
	}
	checkOrders(t, tree4)
	if _, _, err := Delete(tree4, "e"); err == nil {
		t.Fatal("deleting a missing block must fail")
	}
}

func TestMoveIntoOwnSubtreeRefused(t *testing.T) {
	inner := Block{ID: "inner", Type: "demo-box", Config: map[string]any{}, Children: []Block{leaf("x")}}
	outer := Block{ID: "outer", Type: "demo-box", Config: map[string]any{}, Children: []Block{inner}}
	tree := []Block{outer}
	if _, err := Move(tree, "outer", "outer", 0); err == nil {
		t.Fatal("move into itself must fail")
	}
	if _, err := Move(tree, "outer", "inner", 0); err == nil {
		t.Fatal("move into own descendant must fail")
	}
	if _, err := Move(tree, "inner", "", 0); err != nil {
		t.Fatalf("move out to root: %v", err)
	}
}

func TestUpdateMergePatchNullDeletes(t *testing.T) {
	b := leaf("a")
	b.Config = map[string]any{"tag": "p", "color": "red", "link": map[string]any{"href": "/", "target": "_self"}}
	b.Translations = map[string]map[string]any{"en": {"content": "Hi"}, "mk": {"content": "Здраво"}}
	tree := []Block{b}

	out, err := Update(tree, "a",
		map[string]any{"tag": "h2", "color": nil, "link": map[string]any{"target": nil, "rel": "noopener"}},
		map[string]any{"en": map[string]any{"content": "Hello"}, "mk": nil})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"tag": "h2", "link": map[string]any{"href": "/", "rel": "noopener"}}
	if !reflect.DeepEqual(out[0].Config, want) {
		t.Fatalf("config = %v", out[0].Config)
	}
	wantTr := map[string]map[string]any{"en": {"content": "Hello"}}
	if !reflect.DeepEqual(out[0].Translations, wantTr) {
		t.Fatalf("translations = %v", out[0].Translations)
	}
	if tree[0].Config["color"] != "red" || tree[0].Translations["mk"] == nil {
		t.Fatal("Update must not modify its input")
	}
	if _, err := Update(tree, "missing", map[string]any{"a": 1}, nil); err == nil {
		t.Fatal("updating a missing block must fail")
	}
	if _, err := Update(tree, "a", nil, map[string]any{"en": "flat"}); err == nil {
		t.Fatal("a translation that is not an object must fail")
	}
}

func TestNewIDFormat(t *testing.T) {
	re := regexp.MustCompile(`^[a-z0-9-]+-\d{13}-[0-9a-z]{5}$`)
	for i := 0; i < 50; i++ {
		if id := NewID("product-card"); !re.MatchString(id) {
			t.Fatalf("NewID = %q", id)
		}
	}
	if NewID("text") == NewID("text") {
		t.Fatal("ids should differ")
	}
}

func TestAssignAndDuplicateIDs(t *testing.T) {
	tree := []Block{
		{Type: "demo-box", Config: map[string]any{}, Children: []Block{{Type: "demo-text"}, leaf("a")}},
		leaf("a"),
		leaf("b"),
	}
	fresh := AssignIDs(tree)
	if len(fresh) != 2 || tree[0].ID == "" || tree[0].Children[0].ID == "" {
		t.Fatalf("AssignIDs = %v, tree = %+v", fresh, tree)
	}
	if got := DuplicateIDs(tree); !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("DuplicateIDs = %v", got)
	}
}

func TestEmptyIDNeverMatches(t *testing.T) {
	tree := []Block{{Type: "demo-text", Config: map[string]any{}}}
	if _, _, _, ok := Find(tree, ""); ok {
		t.Fatal("Find(\"\") must not match a block without an id")
	}
	if _, _, err := Delete(tree, ""); err == nil {
		t.Fatal("Delete(\"\") must fail")
	}
	if _, err := Update(tree, "", map[string]any{"a": 1}, nil); err == nil {
		t.Fatal("Update(\"\") must fail")
	}
}

// An explicit empty children list must survive a round trip: the site's
// container template relies on the key, and the admin writes "children": []
// for an empty container. A block without the key keeps leaving it out.
func TestMarshalKeepsEmptyChildren(t *testing.T) {
	var bs []Block
	if err := json.Unmarshal([]byte(`[
		{"id":"box","type":"demo-box","visible":true,"order":0,"config":{},"children":[]},
		{"id":"a","type":"demo-text","visible":true,"order":1,"config":{}}
	]`), &bs); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(bs)
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if c, ok := got[0]["children"]; !ok || len(c.([]any)) != 0 {
		t.Fatalf("box lost its empty children: %s", out)
	}
	if _, ok := got[1]["children"]; ok {
		t.Fatalf("leaf gained a children key: %s", out)
	}

	// Deleting the last child keeps the (now empty) list.
	tree, err := Insert(bs, "box", 0, leaf("c"))
	if err != nil {
		t.Fatal(err)
	}
	tree, _, err = Delete(tree, "c")
	if err != nil {
		t.Fatal(err)
	}
	if out, _ := json.Marshal(tree[0]); !strings.Contains(string(out), `"children":[]`) {
		t.Fatalf("box after deleting its last child: %s", out)
	}
}
