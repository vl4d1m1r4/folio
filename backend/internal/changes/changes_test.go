package changes

import (
	"regexp"
	"testing"
)

func TestHashCanonical(t *testing.T) {
	a := Hash([]byte(`{"b":1,"a":2}`), true)
	b := Hash([]byte(`{"a":2, "b":1}`), true)
	if a != b {
		t.Fatalf("key order changed the hash: %s vs %s", a, b)
	}
	if len(a) != 64 {
		t.Fatalf("want hex sha-256, got %q", a)
	}
	if Hash([]byte(`{"a":3,"b":1}`), true) == a {
		t.Fatal("different values hashed the same")
	}
	if got := Hash(nil, false); got != "absent" {
		t.Fatalf("Hash(nil,false) = %q", got)
	}
	if Hash([]byte(`not json`), true) == "absent" {
		t.Fatal("non-JSON state must still hash")
	}
}

func TestNewSetID(t *testing.T) {
	re := regexp.MustCompile(`^cs_[0-9a-f]{16}$`)
	id := NewSetID()
	if !re.MatchString(id) {
		t.Fatalf("bad id %q", id)
	}
	if NewSetID() == id {
		t.Fatal("ids repeat")
	}
}
