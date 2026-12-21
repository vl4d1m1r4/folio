package actor

import (
	"context"
	"testing"
)

func TestParseScopes(t *testing.T) {
	s, err := ParseScopes("content design")
	if err != nil {
		t.Fatalf("ParseScopes: %v", err)
	}
	if !s.Has(Content) || !s.Has(Design) || s.Has(Settings) {
		t.Fatalf("content design: got %q", s.String())
	}

	all, err := ParseScopes("all")
	if err != nil {
		t.Fatalf("ParseScopes(all): %v", err)
	}
	if got := len(all.List()); got != 6 {
		t.Fatalf("all: got %d scopes, want 6", got)
	}
	if all.String() != "content design settings code catalog booking" {
		t.Fatalf("all: String = %q", all.String())
	}

	if _, err := ParseScopes("bogus"); err == nil {
		t.Fatal("bogus: want error")
	}

	s, err = ParseScopes("booking,content  code")
	if err != nil {
		t.Fatalf("ParseScopes(mixed): %v", err)
	}
	if s.String() != "content code booking" {
		t.Fatalf("canonical order: got %q", s.String())
	}
}

func TestContextRoundTrip(t *testing.T) {
	if got := From(context.Background()); got.Kind != System || got.Strict() {
		t.Fatalf("empty context: got %+v", got)
	}
	a := Actor{Kind: Agent, UserID: 3, Owner: "pat:7", ChangeSetID: "cs_1"}
	got := From(With(context.Background(), a))
	if got != a {
		t.Fatalf("round trip: got %+v, want %+v", got, a)
	}
	if !got.Strict() {
		t.Fatal("agent actor should be strict")
	}
	if (Actor{Kind: Admin}).Strict() {
		t.Fatal("admin actor should not be strict")
	}
}
