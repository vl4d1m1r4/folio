package mcpserver

import (
	"regexp"
	"testing"
)

// toolCall matches a backticked snake_case name followed by "(", the way the
// guide writes a tool call: `get_tree({...})`.
var toolCall = regexp.MustCompile("`([a-z][a-z0-9]*(?:_[a-z0-9]+)+)\\(")

// TestGuideMentionsOnlyRealTools checks that every tool the guide tells an
// agent to call is registered (with every scope granted).
func TestGuideMentionsOnlyRealTools(t *testing.T) {
	e := newEnv(t, 1000, 1000, nil)
	tok, _ := e.pat("content design settings code catalog booking")
	tools := toolNames(t, e.client(tok))

	mentioned := map[string]bool{}
	for _, tp := range e.deps.Guide.Topics() {
		md, _ := e.deps.Guide.Get(tp.Name)
		for _, m := range toolCall.FindAllStringSubmatch(md, -1) {
			mentioned[m[1]] = true
			if !tools[m[1]] {
				t.Errorf("topic %q mentions `%s(`, which is not a registered tool", tp.Name, m[1])
			}
		}
	}
	if len(mentioned) < 30 {
		t.Errorf("the guide names only %d tools as calls; write tool calls as `name(…)`", len(mentioned))
	}
}
