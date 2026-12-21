package blocks

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
)

// Block is one node of a block tree. Envelope keys this type does not know
// are kept in Extra and written back unchanged.
type Block struct {
	ID           string
	Type         string
	Name         string
	Visible      bool
	Order        int
	Config       map[string]any
	Translations map[string]map[string]any
	Children     []Block
	Extra        map[string]json.RawMessage
}

// MarshalJSON writes the envelope; name and translations are omitted when
// empty, children only when absent (nil): an empty list stays "children": [],
// as the admin writes it for an empty container.
func (b Block) MarshalJSON() ([]byte, error) {
	m := make(map[string]any, len(b.Extra)+8)
	for k, v := range b.Extra {
		m[k] = v
	}
	m["id"] = b.ID
	m["type"] = b.Type
	m["visible"] = b.Visible
	m["order"] = b.Order
	if b.Config == nil {
		m["config"] = map[string]any{}
	} else {
		m["config"] = b.Config
	}
	if b.Name != "" {
		m["name"] = b.Name
	}
	if len(b.Translations) > 0 {
		m["translations"] = b.Translations
	}
	if b.Children != nil {
		m["children"] = b.Children
	}
	return json.Marshal(m)
}

// UnmarshalJSON reads the envelope and keeps unknown keys in Extra.
func (b *Block) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	// The site and admin treat a missing "visible" as visible.
	*b = Block{Visible: true}
	for k, v := range raw {
		var err error
		switch k {
		case "id":
			err = json.Unmarshal(v, &b.ID)
		case "type":
			err = json.Unmarshal(v, &b.Type)
		case "name":
			err = json.Unmarshal(v, &b.Name)
		case "visible":
			err = json.Unmarshal(v, &b.Visible)
		case "order":
			var f float64
			if err = json.Unmarshal(v, &f); err == nil {
				if f != math.Trunc(f) || math.Abs(f) > math.MaxInt32 {
					err = fmt.Errorf("must be an integer, got %s", v)
				}
				b.Order = int(f)
			}
		case "config":
			err = json.Unmarshal(v, &b.Config)
		case "translations":
			err = json.Unmarshal(v, &b.Translations)
		case "children":
			err = json.Unmarshal(v, &b.Children)
		default:
			if b.Extra == nil {
				b.Extra = map[string]json.RawMessage{}
			}
			b.Extra[k] = slices.Clone(v)
		}
		if err != nil {
			return fmt.Errorf("block %s: %w", k, err)
		}
	}
	return nil
}

// Find returns the block with the given id, its parent's id ("" at the root)
// and its index among its siblings. The pointer points into blocks.
func Find(blocks []Block, id string) (b *Block, parentID string, index int, ok bool) {
	if id == "" {
		return nil, "", 0, false
	}
	for i := range blocks {
		if blocks[i].ID == id {
			return &blocks[i], "", i, true
		}
		if b, p, idx, ok := Find(blocks[i].Children, id); ok {
			if p == "" {
				p = blocks[i].ID
			}
			return b, p, idx, true
		}
	}
	return nil, "", 0, false
}

// Insert returns a copy of the tree with b inserted under parentID ("" = the
// root) at index; -1 or an index past the end appends.
func Insert(blocks []Block, parentID string, index int, b Block) ([]Block, error) {
	out := cloneBlocks(blocks)
	sib, err := childList(&out, parentID)
	if err != nil {
		return nil, err
	}
	insertAt(sib, index, cloneBlock(b))
	return out, nil
}

// Move returns a copy of the tree with block id moved under parentID ("" =
// the root) at index. Moving a block into its own subtree is refused.
func Move(blocks []Block, id, parentID string, index int) ([]Block, error) {
	b, _, _, ok := Find(blocks, id)
	if !ok {
		return nil, fmt.Errorf("block %q not found", id)
	}
	if parentID != "" {
		if parentID == id {
			return nil, fmt.Errorf("cannot move block %q into itself", id)
		}
		if _, _, _, inside := Find(b.Children, parentID); inside {
			return nil, fmt.Errorf("cannot move block %q into its own child %q", id, parentID)
		}
		if _, _, _, ok := Find(blocks, parentID); !ok {
			return nil, fmt.Errorf("parent block %q not found", parentID)
		}
	}
	out := cloneBlocks(blocks)
	sib, i, _ := locate(&out, id)
	moved := (*sib)[i]
	*sib = slices.Delete(*sib, i, i+1)
	renumber(*sib)
	dest, err := childList(&out, parentID)
	if err != nil {
		return nil, err
	}
	insertAt(dest, index, moved)
	return out, nil
}

// Delete returns a copy of the tree without block id, and the removed block.
func Delete(blocks []Block, id string) ([]Block, Block, error) {
	out := cloneBlocks(blocks)
	sib, i, ok := locate(&out, id)
	if !ok {
		return nil, Block{}, fmt.Errorf("block %q not found", id)
	}
	removed := (*sib)[i]
	*sib = slices.Delete(*sib, i, i+1)
	renumber(*sib)
	return out, removed, nil
}

// Update returns a copy of the tree with RFC 7386 merge patches applied to
// block id's config and translations (a null value deletes the key).
func Update(blocks []Block, id string, configPatch, translationsPatch map[string]any) ([]Block, error) {
	out := cloneBlocks(blocks)
	sib, i, ok := locate(&out, id)
	if !ok {
		return nil, fmt.Errorf("block %q not found", id)
	}
	b := &(*sib)[i]
	if configPatch != nil {
		b.Config = mergePatch(mapOrNil(b.Config), configPatch).(map[string]any)
	}
	if translationsPatch != nil {
		cur := map[string]any{}
		for lang, fields := range b.Translations {
			cur[lang] = map[string]any(fields)
		}
		merged := mergePatch(cur, translationsPatch).(map[string]any)
		tr := make(map[string]map[string]any, len(merged))
		for lang, v := range merged {
			fields, ok := v.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("translations.%s must be an object", lang)
			}
			tr[lang] = fields
		}
		if len(tr) == 0 {
			tr = nil
		}
		b.Translations = tr
	}
	renumber(*sib)
	return out, nil
}

func mapOrNil(m map[string]any) any {
	if m == nil {
		return nil
	}
	return m
}

// MergePatch returns patch applied to a copy of target as an RFC 7386 JSON
// merge patch: objects merge, a null member deletes, anything else replaces.
func MergePatch(target, patch any) any {
	return mergePatch(cloneValue(target), patch)
}

// mergePatch applies an RFC 7386 JSON merge patch to target, reusing target's
// maps (callers pass a copy).
func mergePatch(target, patch any) any {
	pm, ok := patch.(map[string]any)
	if !ok {
		return cloneValue(patch)
	}
	tm, ok := target.(map[string]any)
	if !ok {
		tm = map[string]any{}
	}
	for k, v := range pm {
		if v == nil {
			delete(tm, k)
		} else {
			tm[k] = mergePatch(tm[k], v)
		}
	}
	return tm
}

// locate finds block id and returns the sibling list holding it.
func locate(list *[]Block, id string) (*[]Block, int, bool) {
	if id == "" {
		return nil, 0, false
	}
	for i := range *list {
		if (*list)[i].ID == id {
			return list, i, true
		}
		if sib, j, ok := locate(&(*list)[i].Children, id); ok {
			return sib, j, true
		}
	}
	return nil, 0, false
}

// childList returns the children of parentID, or the root for "".
func childList(root *[]Block, parentID string) (*[]Block, error) {
	if parentID == "" {
		return root, nil
	}
	sib, i, ok := locate(root, parentID)
	if !ok {
		return nil, fmt.Errorf("parent block %q not found", parentID)
	}
	return &(*sib)[i].Children, nil
}

func insertAt(list *[]Block, index int, b Block) {
	if index < 0 || index > len(*list) {
		index = len(*list)
	}
	*list = slices.Insert(*list, index, b)
	renumber(*list)
}

// renumber sets each block's order to its index among its siblings.
func renumber(list []Block) {
	for i := range list {
		list[i].Order = i
	}
}

func cloneBlocks(bs []Block) []Block {
	if bs == nil {
		return nil
	}
	out := make([]Block, len(bs))
	for i, b := range bs {
		out[i] = cloneBlock(b)
	}
	return out
}

func cloneBlock(b Block) Block {
	if b.Config != nil {
		b.Config = cloneValue(b.Config).(map[string]any)
	}
	if b.Translations != nil {
		tr := make(map[string]map[string]any, len(b.Translations))
		for lang, fields := range b.Translations {
			if fields == nil {
				tr[lang] = nil
			} else {
				tr[lang] = cloneValue(fields).(map[string]any)
			}
		}
		b.Translations = tr
	}
	if b.Extra != nil {
		extra := make(map[string]json.RawMessage, len(b.Extra))
		for k, v := range b.Extra {
			extra[k] = slices.Clone(v)
		}
		b.Extra = extra
	}
	b.Children = cloneBlocks(b.Children)
	return b
}

// cloneValue deep-copies decoded JSON (maps and slices; scalars are shared).
func cloneValue(v any) any {
	switch n := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(n))
		for k, c := range n {
			out[k] = cloneValue(c)
		}
		return out
	case []any:
		out := make([]any, len(n))
		for i, c := range n {
			out[i] = cloneValue(c)
		}
		return out
	default:
		return v
	}
}
