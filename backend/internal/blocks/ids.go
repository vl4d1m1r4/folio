package blocks

import (
	"math/rand/v2"
	"sort"
	"strconv"
	"time"
)

const base36 = "0123456789abcdefghijklmnopqrstuvwxyz"

// NewID returns a block id in the admin's format (blockUtils.ts):
// <type>-<unix ms>-<5 base36 chars>.
func NewID(typ string) string {
	suffix := make([]byte, 5)
	for i := range suffix {
		suffix[i] = base36[rand.IntN(len(base36))]
	}
	return typ + "-" + strconv.FormatInt(time.Now().UnixMilli(), 10) + "-" + string(suffix)
}

// AssignIDs gives every block without an id a new one, in place, and returns
// the new ids.
func AssignIDs(blocks []Block) []string {
	var fresh []string
	var walk func(bs []Block)
	walk = func(bs []Block) {
		for i := range bs {
			if bs[i].ID == "" {
				bs[i].ID = NewID(bs[i].Type)
				fresh = append(fresh, bs[i].ID)
			}
			walk(bs[i].Children)
		}
	}
	walk(blocks)
	return fresh
}

// DuplicateIDs returns the non-empty ids used by more than one block in the
// tree, sorted.
func DuplicateIDs(blocks []Block) []string {
	counts := map[string]int{}
	countIDs(blocks, counts)
	var dups []string
	for id, n := range counts {
		if n > 1 && id != "" {
			dups = append(dups, id)
		}
	}
	sort.Strings(dups)
	return dups
}

func countIDs(bs []Block, counts map[string]int) {
	for _, b := range bs {
		counts[b.ID]++
		countIDs(b.Children, counts)
	}
}
