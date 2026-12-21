// Package actor carries who is making a request (system, admin session or
// agent credential), the agent's scopes and its change set, through a context.
package actor

import (
	"context"
	"fmt"
	"strings"
)

// Scope is one area of the site an agent credential may change (spec §1).
type Scope string

const (
	Content  Scope = "content"
	Design   Scope = "design"
	Settings Scope = "settings"
	Code     Scope = "code"
	Catalog  Scope = "catalog"
	Booking  Scope = "booking"
)

// AllScopes lists every scope in canonical order.
var AllScopes = []Scope{Content, Design, Settings, Code, Catalog, Booking}

// ScopeSet is a set of scopes; bit i stands for AllScopes[i].
type ScopeSet uint8

func scopeBit(s Scope) (ScopeSet, bool) {
	for i, x := range AllScopes {
		if x == s {
			return 1 << i, true
		}
	}
	return 0, false
}

// ParseScopes parses a space- or comma-separated scope list. "all" stands
// for every scope. An unknown scope is an error.
func ParseScopes(s string) (ScopeSet, error) {
	var set ScopeSet
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' }) {
		if f == "all" {
			set |= 1<<len(AllScopes) - 1
			continue
		}
		bit, ok := scopeBit(Scope(f))
		if !ok {
			return 0, fmt.Errorf("unknown scope %q", f)
		}
		set |= bit
	}
	return set, nil
}

func (s ScopeSet) Has(sc Scope) bool {
	bit, ok := scopeBit(sc)
	return ok && s&bit != 0
}

// List returns the scopes in the set in canonical order.
func (s ScopeSet) List() []Scope {
	var out []Scope
	for i, sc := range AllScopes {
		if s&(1<<i) != 0 {
			out = append(out, sc)
		}
	}
	return out
}

// String returns the scopes space-separated, in canonical order.
func (s ScopeSet) String() string {
	parts := make([]string, 0, len(AllScopes))
	for _, sc := range s.List() {
		parts = append(parts, string(sc))
	}
	return strings.Join(parts, " ")
}

// Kind says who is acting. The zero value is System.
type Kind int

const (
	System Kind = iota
	Admin
	Agent
)

// Actor is the caller of a service operation.
type Actor struct {
	Kind   Kind
	UserID int64
	// Owner identifies the credential: "pat:<id>", "grant:<id>" or "admin:<uid>".
	Owner       string
	Scopes      ScopeSet
	ChangeSetID string
}

// Strict reports whether writes by this actor get strict block validation.
func (a Actor) Strict() bool { return a.Kind == Agent }

// MayStoreScript reports whether this actor may store script-capable markup
// on the public site: everyone but an agent without the code scope.
func (a Actor) MayStoreScript() bool { return a.Kind != Agent || a.Scopes.Has(Code) }

type ctxKey struct{}

// With returns a context carrying a.
func With(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, ctxKey{}, a)
}

// From returns the actor in ctx, or the zero (System) actor.
func From(ctx context.Context) Actor {
	a, _ := ctx.Value(ctxKey{}).(Actor)
	return a
}
