package models

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// ChangeSet groups the writes an agent made for one request (spec §6).
type ChangeSet struct {
	ID, Label, Owner, Kind, Undoes, UndoneBy, Status string
	UserID                                           int64
	CreatedAt, LastWriteAt                           time.Time
	ClosedAt                                         *time.Time
	Entities                                         int
}

// ChangeEntity is one entity a change set touched: its state before the
// set's first write to it, and the hash of its state after the last one.
// Tainted is set when something outside the set changed it between two of
// the set's writes, so Before no longer holds only the set's own work.
type ChangeEntity struct {
	Type, Key    string
	Before       []byte
	BeforeExists bool
	AfterHash    string
	Seq          int
	Tainted      bool
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// CreateChangeSet inserts cs. Kind defaults to "agent"; a zero UserID is
// stored as NULL. Status and timestamps take their column defaults.
func (r *Repository) CreateChangeSet(ctx context.Context, cs ChangeSet) error {
	kind := cs.Kind
	if kind == "" {
		kind = "agent"
	}
	var userID any
	if cs.UserID != 0 {
		userID = cs.UserID
	}
	_, err := r.q.ExecContext(ctx,
		`INSERT INTO change_sets (id, label, owner, user_id, kind, undoes) VALUES (?, ?, ?, ?, ?, ?)`,
		cs.ID, cs.Label, cs.Owner, userID, kind, nullIfEmpty(cs.Undoes))
	return err
}

const changeSetColumns = `cs.id, cs.label, cs.owner, cs.user_id, cs.kind, cs.undoes, cs.undone_by, cs.status,
	cs.created_at, cs.last_write_at, cs.closed_at,
	(SELECT COUNT(*) FROM change_set_entities e WHERE e.change_set_id = cs.id)`

func scanChangeSet(s interface{ Scan(...any) error }) (ChangeSet, error) {
	var cs ChangeSet
	var userID sql.NullInt64
	var undoes, undoneBy, closedAt sql.NullString
	var createdAt, lastWriteAt string
	if err := s.Scan(&cs.ID, &cs.Label, &cs.Owner, &userID, &cs.Kind, &undoes, &undoneBy, &cs.Status,
		&createdAt, &lastWriteAt, &closedAt, &cs.Entities); err != nil {
		return cs, err
	}
	cs.UserID = userID.Int64
	cs.Undoes = undoes.String
	cs.UndoneBy = undoneBy.String
	cs.CreatedAt = parseDateTime(createdAt)
	cs.LastWriteAt = parseDateTime(lastWriteAt)
	cs.ClosedAt = parseDateTimePtr(closedAt)
	return cs, nil
}

// GetChangeSet returns the set, or nil when it does not exist.
func (r *Repository) GetChangeSet(ctx context.Context, id string) (*ChangeSet, error) {
	cs, err := scanChangeSet(r.q.QueryRowContext(ctx,
		`SELECT `+changeSetColumns+` FROM change_sets cs WHERE cs.id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &cs, nil
}

// ListChangeSets returns sets newest first, filtered by owner unless owner
// is "", with the total count for pagination.
func (r *Repository) ListChangeSets(ctx context.Context, owner string, limit, offset int) ([]ChangeSet, int, error) {
	where, args := "", []any{}
	if owner != "" {
		where, args = ` WHERE cs.owner = ?`, append(args, owner)
	}
	var total int
	if err := r.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM change_sets cs`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.q.QueryContext(ctx,
		`SELECT `+changeSetColumns+` FROM change_sets cs`+where+
			` ORDER BY cs.created_at DESC, cs.rowid DESC LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []ChangeSet{}
	for rows.Next() {
		cs, err := scanChangeSet(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, cs)
	}
	return out, total, rows.Err()
}

// RecordEntityBefore stores the before snapshot of an entity the first time
// set setID touches it; later calls change nothing and return first=false.
// A nil before with exists=false records an absent entity.
func (r *Repository) RecordEntityBefore(ctx context.Context, setID string, typ, key string, before []byte, exists bool) (bool, error) {
	var beforeJSON any
	if before != nil {
		beforeJSON = string(before)
	}
	res, err := r.q.ExecContext(ctx,
		`INSERT OR IGNORE INTO change_set_entities
		   (change_set_id, entity_type, entity_key, before_json, before_exists, seq)
		 VALUES (?, ?, ?, ?, ?, (SELECT COUNT(*) + 1 FROM change_set_entities WHERE change_set_id = ?))`,
		setID, typ, key, beforeJSON, boolToInt(exists), setID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// SetEntityAfterHash stores the hash of an entity's state after a write.
func (r *Repository) SetEntityAfterHash(ctx context.Context, setID, typ, key, hash string) error {
	_, err := r.q.ExecContext(ctx,
		`UPDATE change_set_entities SET after_hash = ?
		 WHERE change_set_id = ? AND entity_type = ? AND entity_key = ?`,
		hash, setID, typ, key)
	return err
}

// TaintEntityIfChanged marks the entity tainted when currentHash, its state
// just before a new write of set setID, differs from the after-hash the
// set's previous write stored: someone else changed it in between. An entity
// with no after-hash yet (recorded earlier in this same transaction) is left
// alone.
func (r *Repository) TaintEntityIfChanged(ctx context.Context, setID, typ, key, currentHash string) error {
	_, err := r.q.ExecContext(ctx,
		`UPDATE change_set_entities SET tainted = 1
		 WHERE change_set_id = ? AND entity_type = ? AND entity_key = ?
		   AND after_hash != '' AND after_hash != ?`,
		setID, typ, key, currentHash)
	return err
}

// ErrChangeSetUnavailable is returned by CheckChangeSetWritable for a set
// that is closed, undone or gone.
var ErrChangeSetUnavailable = errors.New("change set is not open")

// CheckChangeSetWritable fails with ErrChangeSetUnavailable unless set id
// exists, is open and has not been undone. Writes call it inside their
// transaction, so a set closed by an undo can't take a write that was
// checked before the undo started.
func (r *Repository) CheckChangeSetWritable(ctx context.Context, id string) error {
	var status string
	var undoneBy sql.NullString
	err := r.q.QueryRowContext(ctx, `SELECT status, undone_by FROM change_sets WHERE id = ?`, id).Scan(&status, &undoneBy)
	if err == sql.ErrNoRows {
		return ErrChangeSetUnavailable
	}
	if err != nil {
		return err
	}
	if status != "open" || undoneBy.Valid && undoneBy.String != "" {
		return ErrChangeSetUnavailable
	}
	return nil
}

// ListChangeEntities returns the set's entities in the order first touched.
func (r *Repository) ListChangeEntities(ctx context.Context, setID string) ([]ChangeEntity, error) {
	rows, err := r.q.QueryContext(ctx,
		`SELECT entity_type, entity_key, before_json, before_exists, after_hash, seq, tainted
		 FROM change_set_entities WHERE change_set_id = ? ORDER BY seq`, setID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChangeEntity
	for rows.Next() {
		var e ChangeEntity
		var before sql.NullString
		var exists, tainted int
		if err := rows.Scan(&e.Type, &e.Key, &before, &exists, &e.AfterHash, &e.Seq, &tainted); err != nil {
			return nil, err
		}
		e.Tainted = tainted != 0
		if before.Valid {
			e.Before = []byte(before.String)
		}
		e.BeforeExists = exists != 0
		out = append(out, e)
	}
	return out, rows.Err()
}

// TouchChangeSet records a write now, which keeps an open set from idling out.
func (r *Repository) TouchChangeSet(ctx context.Context, id string) error {
	_, err := r.q.ExecContext(ctx,
		`UPDATE change_sets SET last_write_at = CURRENT_TIMESTAMP WHERE id = ?`, id)
	return err
}

// CloseChangeSet closes an open set; closing a closed one changes nothing.
func (r *Repository) CloseChangeSet(ctx context.Context, id string) error {
	_, err := r.q.ExecContext(ctx,
		`UPDATE change_sets SET status = 'closed', closed_at = CURRENT_TIMESTAMP
		 WHERE id = ? AND status = 'open'`, id)
	return err
}

// DeleteChangeSetIfEmpty deletes set id when no entity was recorded in it,
// so a write that failed or changed nothing leaves no empty set behind. It
// reports whether the set was deleted.
func (r *Repository) DeleteChangeSetIfEmpty(ctx context.Context, id string) (bool, error) {
	res, err := r.q.ExecContext(ctx,
		`DELETE FROM change_sets WHERE id = ?
		 AND NOT EXISTS (SELECT 1 FROM change_set_entities WHERE change_set_id = ?)`, id, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// MarkChangeSetUndone records that set undoID undid set id.
func (r *Repository) MarkChangeSetUndone(ctx context.Context, id, undoID string) error {
	_, err := r.q.ExecContext(ctx, `UPDATE change_sets SET undone_by = ? WHERE id = ?`, undoID, id)
	return err
}

// CloseIdleChangeSets closes open sets whose last write is before before.
func (r *Repository) CloseIdleChangeSets(ctx context.Context, before time.Time) (int, error) {
	res, err := r.q.ExecContext(ctx,
		`UPDATE change_sets SET status = 'closed', closed_at = CURRENT_TIMESTAMP
		 WHERE status = 'open' AND last_write_at < ?`,
		before.UTC().Format(sqliteDatetimeLayout))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// PurgeChangeSets deletes sets created before before, with their entities.
func (r *Repository) PurgeChangeSets(ctx context.Context, before time.Time) (int, error) {
	res, err := r.q.ExecContext(ctx,
		`DELETE FROM change_sets WHERE created_at < ?`,
		before.UTC().Format(sqliteDatetimeLayout))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// ChangeSetOwnerLabels maps change-set owners ("pat:<id>", "grant:<id>",
// "admin:<uid>") to a name to show: the PAT's name, the OAuth client's name
// or the admin's username. Revoked credentials keep their label; an owner
// that no longer resolves is left out.
func (r *Repository) ChangeSetOwnerLabels(ctx context.Context, owners []string) (map[string]string, error) {
	out := map[string]string{}
	for _, o := range owners {
		if _, done := out[o]; done {
			continue
		}
		kind, id, ok := strings.Cut(o, ":")
		if !ok {
			continue
		}
		var q string
		switch kind {
		case "pat":
			q = `SELECT name FROM agent_tokens WHERE id = ? AND kind = 'pat'`
		case "grant":
			q = `SELECT c.client_name FROM agent_grants g JOIN oauth_clients c ON c.client_id = g.client_id WHERE g.id = ?`
		case "admin":
			q = `SELECT username FROM admin_users WHERE id = ?`
		default:
			continue
		}
		var label string
		err := r.q.QueryRowContext(ctx, q, id).Scan(&label)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[o] = label
	}
	return out, nil
}
