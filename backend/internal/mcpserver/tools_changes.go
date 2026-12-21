package mcpserver

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"folio/internal/actor"
	"folio/internal/changes"
	"folio/internal/models"
	"folio/internal/services"
)

func addChangeTools(s *mcp.Server, d Deps, scopes actor.ScopeSet) {
	addTool(s, scopes, "", &mcp.Tool{
		Name:        "begin_change",
		Description: "Open a change set for one developer request. Pass the returned change_set_id to every write for that request, then call end_change. The whole set can be undone in one step.",
	}, func(ctx context.Context, in beginIn) (beginOut, error) { return beginChange(ctx, d, in) })

	addTool(s, scopes, "", &mcp.Tool{
		Name:        "end_change",
		Description: "Close a change set opened with begin_change. A set with no changes in it is discarded. Open sets also close by themselves after 30 minutes without writes.",
	}, func(ctx context.Context, in endIn) (endOut, error) { return endChange(ctx, d, in) })

	addTool(s, scopes, "", &mcp.Tool{
		Name:        "list_changes",
		Description: "The change sets this connection made, newest first.",
		Annotations: readOnly,
	}, func(ctx context.Context, in listChangesIn) (listChangesOut, error) { return listChanges(ctx, d, in) })

	addTool(s, scopes, "", &mcp.Tool{
		Name:        "undo_change",
		Description: "Undo a whole change set of this connection: every entity it touched goes back to its state before the set. Refused (nothing restored) when any of them was changed since. The undo is itself a change set, so it can be undone too, unless it deleted a calendar the set had created (a deleted calendar can't be re-created).",
	}, func(ctx context.Context, in undoIn) (undoOut, error) { return undoChange(ctx, d, in) })
}

// ── begin_change / end_change ─────────────────────────────────────────────────

type beginIn struct {
	Label string `json:"label" jsonschema:"What the developer asked for, e.g. Build the home page; shown in the admin's Agent activity"`
}

type beginOut struct {
	ChangeSetID string `json:"change_set_id"`
}

const maxLabelRunes = 200

func beginChange(ctx context.Context, d Deps, in beginIn) (beginOut, error) {
	a := actor.From(ctx)
	label := strings.TrimSpace(in.Label)
	if label == "" {
		return beginOut{}, services.Invalid("label is required: say what the developer asked for")
	}
	if utf8.RuneCountInString(label) > maxLabelRunes {
		label = string([]rune(label)[:maxLabelRunes])
	}
	id := changes.NewSetID()
	if err := d.Repo.CreateChangeSet(ctx, models.ChangeSet{ID: id, Label: label, Owner: a.Owner, UserID: a.UserID}); err != nil {
		return beginOut{}, fmt.Errorf("create change set: %w", err)
	}
	return beginOut{ChangeSetID: id}, nil
}

type endIn struct {
	ChangeSetID string `json:"change_set_id" jsonschema:"The id begin_change returned"`
}

type endOut struct {
	ChangeSetID string `json:"change_set_id"`
	// Status is "closed", or "discarded" for a set with no changes.
	Status   string `json:"status"`
	Entities int    `json:"entities"`
}

// ownSet loads set id when it belongs to the actor in ctx.
func ownSet(ctx context.Context, d Deps, id string) (*models.ChangeSet, error) {
	set, err := d.Repo.GetChangeSet(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("load change set %s: %w", id, err)
	}
	if set == nil || set.Owner != actor.From(ctx).Owner {
		return nil, services.NotFound(fmt.Sprintf("change set %s does not exist or belongs to another connection; list_changes shows yours", id))
	}
	return set, nil
}

func endChange(ctx context.Context, d Deps, in endIn) (endOut, error) {
	set, err := ownSet(ctx, d, strings.TrimSpace(in.ChangeSetID))
	if err != nil {
		return endOut{}, err
	}
	out := endOut{ChangeSetID: set.ID, Status: "closed", Entities: set.Entities}
	if set.Status == "open" && set.Kind == "agent" {
		deleted, err := d.Repo.DeleteChangeSetIfEmpty(ctx, set.ID)
		if err != nil {
			return endOut{}, fmt.Errorf("discard change set %s: %w", set.ID, err)
		}
		if deleted {
			out.Status = "discarded"
			return out, nil
		}
	}
	if err := d.Repo.CloseChangeSet(ctx, set.ID); err != nil {
		return endOut{}, fmt.Errorf("close change set %s: %w", set.ID, err)
	}
	return out, nil
}

// ── list_changes ──────────────────────────────────────────────────────────────

type listChangesIn struct {
	Limit int `json:"limit,omitempty" jsonschema:"How many sets to return, newest first (default 20, at most 100)"`
}

type changeSetOut struct {
	ID          string     `json:"id"`
	Label       string     `json:"label"`
	Kind        string     `json:"kind"`
	Status      string     `json:"status"`
	Entities    int        `json:"entities"`
	CreatedAt   time.Time  `json:"created_at"`
	LastWriteAt time.Time  `json:"last_write_at"`
	ClosedAt    *time.Time `json:"closed_at,omitempty"`
	Undoes      string     `json:"undoes,omitempty"`
	UndoneBy    string     `json:"undone_by,omitempty"`
}

type listChangesOut struct {
	ChangeSets []changeSetOut `json:"change_sets"`
	Total      int            `json:"total"`
}

func listChanges(ctx context.Context, d Deps, in listChangesIn) (listChangesOut, error) {
	limit := in.Limit
	switch {
	case limit <= 0:
		limit = 20
	case limit > 100:
		limit = 100
	}
	sets, total, err := d.Repo.ListChangeSets(ctx, actor.From(ctx).Owner, limit, 0)
	if err != nil {
		return listChangesOut{}, fmt.Errorf("list change sets: %w", err)
	}
	out := listChangesOut{ChangeSets: []changeSetOut{}, Total: total}
	for _, s := range sets {
		out.ChangeSets = append(out.ChangeSets, changeSetOut{ID: s.ID, Label: s.Label, Kind: s.Kind, Status: s.Status,
			Entities: s.Entities, CreatedAt: s.CreatedAt, LastWriteAt: s.LastWriteAt, ClosedAt: s.ClosedAt,
			Undoes: s.Undoes, UndoneBy: s.UndoneBy})
	}
	return out, nil
}

// ── undo_change ───────────────────────────────────────────────────────────────

type undoIn struct {
	ChangeSetID string `json:"change_set_id" jsonschema:"The change set to undo"`
}

type undoOut struct {
	UndoChangeSetID string   `json:"undo_change_set_id"`
	Restored        []string `json:"restored"`
	Notes           []string `json:"notes,omitempty"`
	BuildID         int64    `json:"build_id,omitempty"`
}

func undoChange(ctx context.Context, d Deps, in undoIn) (undoOut, error) {
	id := strings.TrimSpace(in.ChangeSetID)
	if _, err := ownSet(ctx, d, id); err != nil {
		return undoOut{}, err
	}
	res, err := d.Core.Undo(ctx, id)
	if err != nil {
		// A partial undo (PartialUndoError) is reported as an error that
		// lists what was and wasn't restored.
		return undoOut{}, err
	}
	out := undoOut{UndoChangeSetID: res.UndoChangeSetID, Restored: []string{}, Notes: res.Notes, BuildID: res.BuildID}
	for _, r := range res.Restored {
		out.Restored = append(out.Restored, string(r.Type)+":"+r.Key)
	}
	return out, nil
}
