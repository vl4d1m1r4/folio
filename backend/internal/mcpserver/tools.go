package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"folio/internal/actor"
	"folio/internal/changes"
	"folio/internal/models"
	"folio/internal/services"
)

// ── Registration ──────────────────────────────────────────────────────────────

// addTool registers t when need is granted ("" = always). At call time the
// handler re-checks the scope and runs h with the agent actor in ctx.
func addTool[In, Out any](s *mcp.Server, granted actor.ScopeSet, need actor.Scope, t *mcp.Tool, h func(ctx context.Context, in In) (Out, error)) {
	var needAny []actor.Scope
	if need != "" {
		needAny = []actor.Scope{need}
	}
	if !hasAny(granted, needAny) {
		return
	}
	mcp.AddTool(s, t, toolHandler(needAny, h))
}

// addToolAny registers t when any of needAny is granted. The handler sees the
// granted scopes in actor.From(ctx).Scopes and checks the scope its target
// needs itself (e.g. requireScope(ctx, actor.Content) for a page tree).
func addToolAny[In, Out any](s *mcp.Server, granted actor.ScopeSet, needAny []actor.Scope, t *mcp.Tool, h func(ctx context.Context, in In) (Out, error)) {
	if !hasAny(granted, needAny) {
		return
	}
	mcp.AddTool(s, t, toolHandler(needAny, h))
}

// hasAny reports whether granted holds one of needAny; an empty needAny
// needs nothing.
func hasAny(granted actor.ScopeSet, needAny []actor.Scope) bool {
	if len(needAny) == 0 {
		return true
	}
	return slices.ContainsFunc(needAny, granted.Has)
}

// toolHandler wraps h: it builds the agent actor from the request's token,
// re-checks the scopes, and turns h's error into an isError result.
func toolHandler[In, Out any](needAny []actor.Scope, h func(ctx context.Context, in In) (Out, error)) mcp.ToolHandlerFor[In, Out] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		var zero Out
		a, err := actorFromRequest(req)
		if err != nil {
			return errorResult(err), zero, nil
		}
		if !hasAny(a.Scopes, needAny) {
			names := make([]string, len(needAny))
			for i, s := range needAny {
				names[i] = string(s)
			}
			return errorResult(services.Forbidden(fmt.Sprintf(
				"this tool needs the %s scope, which this connection was not granted; ask the developer to reconnect with it",
				strings.Join(names, " or ")))), zero, nil
		}
		ctx = context.WithValue(ctx, tokenInfoKey{}, req.Extra.TokenInfo)
		out, err := h(actor.With(ctx, a), in)
		if err != nil {
			return errorResult(err), zero, nil
		}
		return nil, out, nil
	}
}

// actorFromRequest builds the agent actor from the bearer token info the
// transport put on the request.
func actorFromRequest(req *mcp.CallToolRequest) (actor.Actor, error) {
	if req == nil || req.Extra == nil || req.Extra.TokenInfo == nil {
		return actor.Actor{}, services.Forbidden("this call carries no agent credential")
	}
	ti := req.Extra.TokenInfo
	owner, _ := ti.Extra["owner"].(string)
	if owner == "" {
		return actor.Actor{}, services.Forbidden("this call carries no agent credential")
	}
	scopes, err := scopesOf(ti)
	if err != nil {
		return actor.Actor{}, err
	}
	uid, _ := strconv.ParseInt(ti.UserID, 10, 64)
	return actor.Actor{Kind: actor.Agent, UserID: uid, Owner: owner, Scopes: scopes}, nil
}

type tokenInfoKey struct{}

// tokenInfoFrom returns the bearer token info toolHandler put in ctx.
func tokenInfoFrom(ctx context.Context) *auth.TokenInfo {
	ti, _ := ctx.Value(tokenInfoKey{}).(*auth.TokenInfo)
	return ti
}

func scopesOf(ti *auth.TokenInfo) (actor.ScopeSet, error) {
	return actor.ParseScopes(strings.Join(ti.Scopes, " "))
}

// ── Scope checks for tools that span scopes ───────────────────────────────────

// requireScope fails unless the actor in ctx holds sc.
func requireScope(ctx context.Context, sc actor.Scope) error {
	if actor.From(ctx).Scopes.Has(sc) {
		return nil
	}
	return services.Forbidden(fmt.Sprintf(
		"this needs the %s scope, which this connection was not granted; ask the developer to reconnect with it", sc))
}

// requireSettingScope fails unless key is a setting agents may write and the
// actor in ctx holds its scope (services.SettingScope). The service layer
// only checks that the key is agent-writable.
func requireSettingScope(ctx context.Context, key string) error {
	sc, ok := services.SettingScope[key]
	if !ok {
		keys := make([]string, 0, len(services.SettingScope))
		for k := range services.SettingScope {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		return services.Invalid(fmt.Sprintf("%q is not a setting agents can change (these are: %s)", key, strings.Join(keys, ", ")))
	}
	if actor.From(ctx).Scopes.Has(sc) {
		return nil
	}
	return services.Forbidden(fmt.Sprintf(
		"the %q setting needs the %s scope, which this connection was not granted; ask the developer to reconnect with it", key, sc))
}

// ── Errors ────────────────────────────────────────────────────────────────────

func errorResult(err error) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: toolErrorText(err)}}}
}

// toolErrorText is the message an agent gets for err: what went wrong, where
// (the input path), and how to fix it.
func toolErrorText(err error) string {
	// A PartialUndoError unwraps to its cause, which may be a ConflictError:
	// check it first.
	var pe *services.PartialUndoError
	if errors.As(err, &pe) {
		return pe.Error() + ". The Folio side of the undo is done and recorded; tell the developer which entities were not restored, so they can check the shop service and fix them in the admin."
	}
	var ce *services.ConflictError
	if errors.As(err, &ce) {
		return ce.Error() + ". Undo is all or nothing, so nothing was restored. These were changed after the set (by the admin or a later change set): undo the later change sets first, or fix these entities with the normal tools."
	}
	if se, ok := services.AsError(err); ok {
		msg := se.Message
		if se.Path != "" {
			msg += " (at " + se.Path + ")"
		}
		switch {
		case se.Status == http.StatusConflict && se.Message == services.StaleWriteMessage:
			msg = "This record changed since you read it. Read it again and retry with its current state."
		case se.Status == http.StatusConflict && se.Code == "conflict" && se.Message != "already undone":
			msg += ". Fix: use a value that isn't taken (or change the other record first), then retry."
		case se.Status == http.StatusUnprocessableEntity:
			msg += ". Fix the input and call again; get_block_schema and get_guide describe valid values."
		}
		return msg
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "The call was cancelled before it finished. Check the current state before retrying."
	}
	log.Printf("[mcp] tool failed: %v", err)
	return "Folio hit an internal error and did not finish this call. Retry once; if it fails again, ask the developer to check the server log."
}

// ── Change sets for write tools ───────────────────────────────────────────────

// ChangeArg is embedded in every write tool's input.
type ChangeArg struct {
	ChangeSetID string `json:"change_set_id,omitempty" jsonschema:"Change set from begin_change; omit for a one-off change"`
}

// WriteMeta is embedded in every write tool's output.
type WriteMeta struct {
	ChangeSetID string   `json:"change_set_id"`
	BuildID     int64    `json:"build_id,omitempty"`
	Warnings    []string `json:"warnings,omitempty"`
}

// writeMeta copies a service write's result into a tool output.
func writeMeta(r services.WriteResult) WriteMeta {
	return WriteMeta{ChangeSetID: r.ChangeSetID, BuildID: r.BuildID, Warnings: r.Warnings}
}

// requireBaseVersion returns the trimmed base_version of a write that
// replaces a whole record (or field) with state the agent read before, or an
// error naming readTool, the tool that returns the version.
func requireBaseVersion(v, readTool string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", invalidAt("base_version", fmt.Sprintf(
			"base_version is required: pass the version %s returned (or your last write of this record returned), so an edit made since is not overwritten", readTool))
	}
	return v, nil
}

func changeSetUnavailable(id string) error {
	return services.ChangeSetUnavailable(id)
}

// checkOpenSet fails unless id is an open change set of owner. The service
// layer checks again inside the write (an undo may close the set between).
func checkOpenSet(ctx context.Context, d Deps, owner, id string) error {
	set, err := d.Repo.GetChangeSet(ctx, id)
	if err != nil {
		return fmt.Errorf("load change set %s: %w", id, err)
	}
	if set == nil || set.Status != "open" || owner == "" || set.Owner != owner {
		return changeSetUnavailable(id)
	}
	return nil
}

// withChangeSet puts the write's change set on the actor in ctx. A given id
// must be an open set of this credential (another credential can't write
// into it). Without one, a set labelled toolName is created for this write;
// the returned func closes it, or deletes it when the write recorded nothing
// (it failed or changed nothing). Call the func when the write is done.
func withChangeSet(ctx context.Context, d Deps, arg ChangeArg, toolName string) (context.Context, func(), error) {
	a := actor.From(ctx)
	noop := func() {}
	if id := strings.TrimSpace(arg.ChangeSetID); id != "" {
		if err := checkOpenSet(ctx, d, a.Owner, id); err != nil {
			return ctx, noop, err
		}
		a.ChangeSetID = id
		return actor.With(ctx, a), noop, nil
	}

	id := changes.NewSetID()
	if err := d.Repo.CreateChangeSet(ctx, models.ChangeSet{ID: id, Label: toolName, Owner: a.Owner, UserID: a.UserID}); err != nil {
		return ctx, noop, fmt.Errorf("create change set: %w", err)
	}
	a.ChangeSetID = id
	done := func() {
		// The request may be cancelled by now; the cleanup must still run.
		cctx := context.WithoutCancel(ctx)
		deleted, err := d.Repo.DeleteChangeSetIfEmpty(cctx, id)
		if err != nil {
			log.Printf("[mcp] discard empty change set %s: %v", id, err)
		}
		if deleted {
			return
		}
		if err := d.Repo.CloseChangeSet(cctx, id); err != nil {
			log.Printf("[mcp] close change set %s: %v", id, err)
		}
	}
	return actor.With(ctx, a), done, nil
}
