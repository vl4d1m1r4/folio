package handlers

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/labstack/echo/v4"

	"folio/internal/actor"
	"folio/internal/changes"
	"folio/internal/services"
)

// Settings → Agents, Agent activity (spec §6): the change sets agents made,
// the admin's undo of any of them, and the retention setting.

// SetCore hands the handler the shared service core, which runs undos.
func (h *AgentsHandler) SetCore(core *services.Core) { h.core = core }

type changeSetItem struct {
	ID          string    `json:"id"`
	Label       string    `json:"label"`
	OwnerLabel  string    `json:"owner_label"`
	Kind        string    `json:"kind"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	LastWriteAt time.Time `json:"last_write_at"`
	Entities    int       `json:"entities"`
	UndoneBy    string    `json:"undone_by"`
	Undoes      string    `json:"undoes"`
}

// ListChangeSets — GET /api/v1/admin/agents/change-sets?page=
func (h *AgentsHandler) ListChangeSets(c echo.Context) error {
	limit, offset, page := paginationParams(c)
	ctx := c.Request().Context()
	sets, total, err := h.repo.ListChangeSets(ctx, "", limit, offset)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	owners := make([]string, len(sets))
	for i, s := range sets {
		owners[i] = s.Owner
	}
	labels, err := h.repo.ChangeSetOwnerLabels(ctx, owners)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	items := make([]changeSetItem, 0, len(sets))
	for _, s := range sets {
		label, ok := labels[s.Owner]
		if !ok {
			label = s.Owner
		}
		items = append(items, changeSetItem{ID: s.ID, Label: s.Label, OwnerLabel: label, Kind: s.Kind, Status: s.Status,
			CreatedAt: s.CreatedAt, LastWriteAt: s.LastWriteAt, Entities: s.Entities, UndoneBy: s.UndoneBy, Undoes: s.Undoes})
	}
	return c.JSON(http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "limit": limit})
}

type undoResponse struct {
	UndoChangeSetID string   `json:"undo_change_set_id"`
	Restored        []string `json:"restored"`
	Notes           []string `json:"notes"`
	BuildID         int64    `json:"build_id"`
}

func refStrings(refs []changes.Ref) []string {
	out := make([]string, len(refs))
	for i, r := range refs {
		out[i] = string(r.Type) + ":" + r.Key
	}
	return out
}

// UndoChangeSet — POST /api/v1/admin/agents/change-sets/:id/undo. 409 lists
// the entities changed since the set in conflicts; 502 undo_partial lists
// what was and wasn't restored.
func (h *AgentsHandler) UndoChangeSet(c echo.Context) error {
	user, err := h.currentUser(c)
	if user == nil {
		return err
	}
	ctx := actor.With(c.Request().Context(), actor.Actor{Kind: actor.Admin, UserID: user.ID,
		Owner: "admin:" + strconv.FormatInt(user.ID, 10)})
	res, err := h.core.Undo(ctx, c.Param("id"))
	if err != nil {
		return undoError(c, err)
	}
	notes := res.Notes
	if notes == nil {
		notes = []string{}
	}
	return c.JSON(http.StatusOK, undoResponse{UndoChangeSetID: res.UndoChangeSetID, Restored: refStrings(res.Restored),
		Notes: notes, BuildID: res.BuildID})
}

// undoError answers a failed undo. A partial undo is checked first: its
// cause may itself be a ConflictError (a calendar found in use at restore
// time), but the Folio side committed, so it must not read as "nothing was
// undone".
func undoError(c echo.Context, err error) error {
	var pe *services.PartialUndoError
	if errors.As(err, &pe) {
		log.Printf("[agents] undo %s: %v", c.Param("id"), err)
		return c.JSON(http.StatusBadGateway, map[string]any{"error": pe.Error(), "code": services.UndoPartialCode,
			"restored": refStrings(pe.Restored), "not_restored": refStrings(pe.NotRestored)})
	}
	var ce *services.ConflictError
	if errors.As(err, &ce) {
		return c.JSON(http.StatusConflict, map[string]any{"error": ce.Error(), "conflicts": refStrings(ce.Entities)})
	}
	return respondServiceError(c, err, "undo failed")
}

type agentSettings struct {
	RetentionDays *int `json:"retention_days"`
}

// GetSettings — GET /api/v1/admin/agents/settings
func (h *AgentsHandler) GetSettings(c echo.Context) error {
	return c.JSON(http.StatusOK, map[string]int{"retention_days": h.core.RetentionDays(c.Request().Context())})
}

// PutSettings — PUT /api/v1/admin/agents/settings {retention_days: 1..3650}
func (h *AgentsHandler) PutSettings(c echo.Context) error {
	var req agentSettings
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request body")
	}
	d := req.RetentionDays
	if d == nil || *d < services.MinRetentionDays || *d > services.MaxRetentionDays {
		return respondError(c, http.StatusUnprocessableEntity, "retention_days must be 1–3650")
	}
	if err := h.repo.SetSetting(c.Request().Context(), "agent_retention_days", strconv.Itoa(*d)); err != nil {
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	return c.JSON(http.StatusOK, map[string]int{"retention_days": *d})
}
