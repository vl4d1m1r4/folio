package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"folio/internal/actor"
	"folio/internal/changes"
	"folio/internal/models"
)

// Undo restores the before state of every entity a change set touched
// (spec §6). It refuses the whole undo when any entity changed since the set
// (ConflictError); Folio entities are restored in one transaction, then the
// commerce ones.

// UndoPartialCode is the error code of a PartialUndoError.
const UndoPartialCode = "undo_partial"

// PartialUndoError reports an undo whose Folio side committed but whose
// commerce side failed part-way: Restored and NotRestored list exactly which
// entities are back to their before state.
type PartialUndoError struct {
	Restored, NotRestored []changes.Ref
	Cause                 error
}

func refList(refs []changes.Ref) string {
	items := make([]string, len(refs))
	for i, r := range refs {
		items[i] = string(r.Type) + ":" + r.Key
	}
	return strings.Join(items, ", ")
}

func (e *PartialUndoError) Error() string {
	restored := refList(e.Restored)
	if restored == "" {
		restored = "nothing"
	}
	return fmt.Sprintf("undo incomplete: restored %s; not restored %s: %v", restored, refList(e.NotRestored), e.Cause)
}

func (e *PartialUndoError) Unwrap() error { return e.Cause }

// As lets AsError see a PartialUndoError as a 502 undo_partial.
func (e *PartialUndoError) As(target any) bool {
	if p, ok := target.(**Error); ok {
		*p = &Error{Status: http.StatusBadGateway, Code: UndoPartialCode, Message: e.Error()}
		return true
	}
	return false
}

// UndoResult describes a completed (or partial) undo.
type UndoResult struct {
	UndoChangeSetID string
	Restored        []changes.Ref
	Notes           []string
	BuildID         int64
}

// undoScope is the scope an agent needs to undo a change to ref.
func undoScope(ref changes.Ref) (actor.Scope, bool) {
	switch ref.Type {
	case changes.Page, changes.Article, changes.Media:
		return actor.Content, true
	case changes.Setting:
		s, ok := SettingScope[ref.Key]
		return s, ok
	case changes.Product, changes.Category, changes.Staff:
		return actor.Catalog, true
	case changes.Calendar, changes.CalendarRules, changes.BookingSettings:
		return actor.Booking, true
	}
	return "", false
}

// checkUndoAccess lets an agent undo only its own sets, and only when it
// holds the scope of every entity in them. Admins may undo any set.
func checkUndoAccess(a actor.Actor, set *models.ChangeSet, ents []models.ChangeEntity) error {
	if a.Kind != actor.Agent {
		return nil
	}
	if set.Owner != a.Owner {
		return Forbidden("this change set was made with another credential; only that credential or the admin can undo it")
	}
	var missing []string
	for _, e := range ents {
		ref := changes.Ref{Type: changes.EntityType(e.Type), Key: e.Key}
		sc, ok := undoScope(ref)
		if !ok {
			return Forbidden(fmt.Sprintf("%s:%s can only be undone by the admin", e.Type, e.Key))
		}
		if !a.Scopes.Has(sc) && !slices.Contains(missing, string(sc)) {
			missing = append(missing, string(sc))
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return Forbidden("undoing this change set needs the scope(s): " + strings.Join(missing, ", "))
	}
	return nil
}

func entityRef(e models.ChangeEntity) changes.Ref {
	return changes.Ref{Type: changes.EntityType(e.Type), Key: e.Key}
}

// remoteNow is a commerce entity's state read before the undo.
type remoteNow struct {
	state  []byte
	exists bool
}

// restoreFailure turns a Folio restore error into the undo's answer: a
// conflict when the entity can't be put back (a uniqueness rule another
// entity now holds), otherwise an internal error. Either way the transaction
// rolls back, so nothing is restored.
func restoreFailure(ref changes.Ref, err error) error {
	var ce *ConflictError
	if errors.As(err, &ce) {
		return ce
	}
	if errors.Is(err, models.ErrDuplicate) || errors.Is(err, models.ErrDuplicateSKU) ||
		strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return &ConflictError{Entities: []changes.Ref{ref},
			Reasons: []string{fmt.Sprintf("%s %s can't be restored: another entity now uses its unique value (%v)", ref.Type, ref.Key, err)}}
	}
	return internalError("the undo failed; nothing was restored", fmt.Errorf("restore %s:%s: %w", ref.Type, ref.Key, err))
}

// Undo undoes change set setID (see the algorithm in spec §6). On a commerce
// failure after the Folio side committed it returns the result so far with a
// *PartialUndoError.
func (c *Core) Undo(ctx context.Context, setID string) (UndoResult, error) {
	a := actor.From(ctx)
	set, err := c.repo.GetChangeSet(ctx, setID)
	if err != nil {
		return UndoResult{}, internalError("failed to load the change set", err)
	}
	if set == nil {
		return UndoResult{}, NotFound("change set not found")
	}
	if set.UndoneBy != "" {
		return UndoResult{}, Conflict("already undone")
	}
	ents, err := c.repo.ListChangeEntities(ctx, setID)
	if err != nil {
		return UndoResult{}, internalError("failed to load the change set", err)
	}
	if err := checkUndoAccess(a, set, ents); err != nil {
		return UndoResult{}, err
	}
	var folio, remote []models.ChangeEntity
	for _, e := range ents {
		k, ok := c.entities[changes.EntityType(e.Type)]
		if !ok || k.state == nil || k.restore == nil {
			return UndoResult{}, internalError("the undo failed; nothing was restored",
				fmt.Errorf("entity type %q can't be restored", e.Type))
		}
		if k.remote {
			remote = append(remote, e)
		} else {
			folio = append(folio, e)
		}
	}
	// No booking write may slip in between reading the commerce state and
	// restoring it. The lock is taken before the set is closed, even for a
	// set with no commerce entity yet: a commerce write checks that its set
	// is open under this lock before calling commerce, so it either runs
	// before the close (and the re-list below sees it) or is refused.
	c.bookingMu.Lock()
	defer c.bookingMu.Unlock()
	if err := c.repo.CloseChangeSet(ctx, setID); err != nil {
		return UndoResult{}, internalError("failed to close the change set", err)
	}

	conflict := &ConflictError{}
	// A tainted entity was changed outside the set between two of its
	// writes: its before would undo that change too.
	for _, e := range ents {
		if e.Tainted {
			conflict.add(entityRef(e), fmt.Sprintf("%s %s was also changed outside this change set while it was open", e.Type, e.Key))
		}
	}
	now, deleteCals, err := c.readRemoteForUndo(ctx, remote, conflict)
	if err != nil {
		return UndoResult{}, err
	}
	if err := c.checkProductAppointments(ctx, folio, conflict); err != nil {
		return UndoResult{}, err
	}

	owner := a.Owner
	if a.Kind == actor.Admin {
		owner = "admin:" + strconv.FormatInt(a.UserID, 10)
	}
	if owner == "" {
		owner = "system"
	}
	undoID := changes.NewSetID()
	ua := a
	ua.ChangeSetID = undoID
	uctx := actor.With(ctx, ua)

	res := UndoResult{UndoChangeSetID: undoID}
	_, err = c.write(uctx, func(w *Writer) error {
		// Re-check inside the write lock: a concurrent undo of the same set
		// commits before this transaction starts.
		cur, err := w.Repo.GetChangeSet(ctx, setID)
		if err != nil {
			return internalError("failed to load the change set", err)
		}
		if cur == nil {
			return NotFound("change set not found")
		}
		if cur.UndoneBy != "" {
			return Conflict("already undone")
		}
		// A write that committed after the entities were listed (before the
		// set was closed) is not in ents: refuse rather than miss it.
		again, err := w.Repo.ListChangeEntities(ctx, setID)
		if err != nil {
			return internalError("failed to load the change set", err)
		}
		if !sameEntities(again, ents) {
			return Conflict("the change set changed while it was being undone; try the undo again")
		}
		if err := w.Repo.CreateChangeSet(ctx, models.ChangeSet{
			ID: undoID, Label: "Undo: " + set.Label, Owner: owner, UserID: a.UserID, Kind: "undo", Undoes: setID,
		}); err != nil {
			return internalError("failed to record the undo", err)
		}
		current := map[changes.Ref][]byte{}
		for _, e := range folio {
			if e.Tainted {
				continue
			}
			state, exists, err := c.entities[changes.EntityType(e.Type)].state(ctx, w.Repo, e.Key)
			if err != nil {
				return internalError("failed to read the current state", err)
			}
			if changes.Hash(state, exists) != e.AfterHash {
				conflict.add(entityRef(e), "")
			}
			if exists {
				current[entityRef(e)] = state
			}
		}
		if len(conflict.Entities) > 0 {
			return conflict
		}
		for i := len(folio) - 1; i >= 0; i-- {
			e := folio[i]
			ref := entityRef(e)
			if err := w.Track(ref); err != nil {
				return err
			}
			note, err := c.entities[ref.Type].restore(ctx, w.Repo, e.Key, e.Before, e.BeforeExists)
			if err != nil {
				return restoreFailure(ref, err)
			}
			if note != "" {
				res.Notes = append(res.Notes, note)
			}
			res.Restored = append(res.Restored, ref)
		}
		// The restored catalog must pass the booking rules the normal
		// writes enforce; undo is all or nothing, so a violation refuses it.
		if err := checkRestoredBooking(ctx, w.Repo, folio, current, conflict); err != nil {
			return err
		}
		if len(conflict.Entities) > 0 {
			return conflict
		}
		// A calendar the set created is deleted only if nothing in Folio
		// still points at it once the Folio entities are restored.
		for _, id := range deleteCals {
			reasons, err := calendarReferences(ctx, w.Repo, id)
			if err != nil {
				return internalError("failed to check calendar references", err)
			}
			if len(reasons) > 0 {
				conflict.Entities = append(conflict.Entities, calendarRef(id))
				conflict.Reasons = append(conflict.Reasons, reasons...)
			}
		}
		if len(conflict.Entities) > 0 {
			return conflict
		}
		if err := w.Repo.CloseChangeSet(ctx, undoID); err != nil {
			return internalError("failed to record the undo", err)
		}
		if err := w.Repo.MarkChangeSetUndone(ctx, setID, undoID); err != nil {
			return internalError("failed to record the undo", err)
		}
		return nil
	})
	if err != nil {
		c.discardPendingRestores(folio)
		return UndoResult{}, err
	}

	partial := c.restoreRemote(ctx, undoID, remote, now, deleteCals, &res)

	for i := len(folio) - 1; i >= 0; i-- {
		e := folio[i]
		if hook := c.entities[changes.EntityType(e.Type)].afterRestore; hook != nil {
			if err := hook(ctx, e.Key); err != nil {
				log.Printf("[services] undo %s: after restoring %s:%s: %v", setID, e.Type, e.Key, err)
				res.Notes = append(res.Notes, fmt.Sprintf("%s %s was restored, but a follow-up step failed: %v", e.Type, e.Key, err))
			}
		}
	}
	res.BuildID, _ = c.rebuild(ctx, true)
	if partial != nil {
		return res, partial
	}
	return res, nil
}

// readRemoteForUndo reads the current state of the set's commerce entities
// and adds to conflict those that changed since the set, plus the calendars
// it created that still have live appointments. It returns the states and
// the calendars to delete. A failed read (commerce off or down) is returned
// as is: nothing has been restored yet.
func (c *Core) readRemoteForUndo(ctx context.Context, remote []models.ChangeEntity, conflict *ConflictError) (map[changes.Ref]remoteNow, []int64, error) {
	now := map[changes.Ref]remoteNow{}
	var deleteCals []int64
	for _, e := range remote {
		ref := entityRef(e)
		if e.Tainted {
			continue // already a conflict
		}
		state, exists, err := c.entities[ref.Type].state(ctx, c.repo, e.Key)
		if err != nil {
			return nil, nil, err
		}
		now[ref] = remoteNow{state, exists}
		if changes.Hash(state, exists) != e.AfterHash {
			conflict.Entities = append(conflict.Entities, ref)
			continue
		}
		if ref.Type != changes.Calendar {
			continue
		}
		id, err := parseEntityID(e.Key)
		if err != nil {
			return nil, nil, internalError("the undo failed; nothing was restored", err)
		}
		switch {
		case !e.BeforeExists && exists:
			deleteCals = append(deleteCals, id)
		case e.BeforeExists && !exists:
			// An undo deleted it (this is an undo of that undo).
			conflict.Entities = append(conflict.Entities, ref)
			conflict.Reasons = append(conflict.Reasons, fmt.Sprintf("calendar %d was deleted and can't be re-created", id))
		}
	}
	if len(deleteCals) > 0 {
		cals, err := c.ListCalendars(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, cal := range cals {
			if slices.Contains(deleteCals, cal.ID) && cal.LiveAppointments > 0 {
				conflict.Entities = append(conflict.Entities, calendarRef(cal.ID))
				conflict.Reasons = append(conflict.Reasons,
					fmt.Sprintf("calendar %d has %d upcoming appointment(s)", cal.ID, cal.LiveAppointments))
			}
		}
	}
	return now, deleteCals, nil
}

// restoreRemote restores the set's commerce entities after the Folio side
// committed: in reverse order, with the deletes of calendars the set created
// last. Rules of those calendars are not restored (the delete removes them).
// Every entity it changes is recorded in the undo set. It returns a
// *PartialUndoError when any restore failed.
func (c *Core) restoreRemote(ctx context.Context, undoID string, remote []models.ChangeEntity, now map[changes.Ref]remoteNow, deleteCals []int64, res *UndoResult) *PartialUndoError {
	deleting := func(e models.ChangeEntity) bool {
		id, err := parseEntityID(e.Key)
		return err == nil && slices.Contains(deleteCals, id) &&
			(e.Type == string(changes.Calendar) || e.Type == string(changes.CalendarRules))
	}
	var order []models.ChangeEntity
	for i := len(remote) - 1; i >= 0; i-- {
		if !deleting(remote[i]) {
			order = append(order, remote[i])
		}
	}
	var deletes []models.ChangeEntity
	for i := len(remote) - 1; i >= 0; i-- {
		if remote[i].Type == string(changes.Calendar) && deleting(remote[i]) {
			deletes = append(deletes, remote[i])
		}
	}
	order = append(order, deletes...)

	var restored, failed []changes.Ref
	var cause error
	for _, e := range order {
		ref := entityRef(e)
		k := c.entities[ref.Type]
		note, err := k.restore(ctx, c.repo, e.Key, e.Before, e.BeforeExists)
		if note != "" {
			res.Notes = append(res.Notes, note)
		}
		cur := now[ref]
		if rerr := c.recordRemote(ctx, undoID, ref, cur.state, cur.exists); rerr != nil {
			res.Notes = append(res.Notes, fmt.Sprintf("%s %s: could not be recorded in the undo change set", ref.Type, ref.Key))
		}
		// The rules of a deleted calendar share its fate.
		group := []changes.Ref{ref}
		if ref.Type == changes.Calendar && deleting(e) {
			rules := calendarRulesRef(mustID(e.Key))
			if _, ok := now[rules]; ok {
				group = append(group, rules)
			}
		}
		if err != nil {
			log.Printf("[services] undo %s: restore %s:%s: %v", undoID, ref.Type, ref.Key, err)
			failed = append(failed, group...)
			if cause == nil {
				cause = err
			}
			continue
		}
		restored = append(restored, group...)
	}
	res.Restored = append(res.Restored, restored...)
	if cause == nil {
		return nil
	}
	return &PartialUndoError{Restored: slices.Clone(res.Restored), NotRestored: failed, Cause: cause}
}

func mustID(key string) int64 {
	id, _ := parseEntityID(key)
	return id
}

// discardPendingRestores drops the follow-up work that restores queued for
// after the commit (media files to remove, staff products to push), once the
// undo's transaction rolled back.
func (c *Core) discardPendingRestores(folio []models.ChangeEntity) {
	for _, e := range folio {
		switch changes.EntityType(e.Type) {
		case changes.Media:
			c.mediaRemovals.Delete(e.Key)
		case changes.Staff:
			c.staffResyncs.Delete(e.Key)
		}
	}
}

// ── Auto-close and retention ──────────────────────────────────────────────────

// changeSetIdle is how long an open change set may go without a write.
const changeSetIdle = 30 * time.Minute

// defaultRetentionDays is used when agent_retention_days is unset or invalid.
const defaultRetentionDays = 90

// CloseIdleChangeSets closes the open change sets with no write in the last
// 30 minutes. The scheduler runs it every minute.
func (c *Core) CloseIdleChangeSets(ctx context.Context) error {
	if _, err := c.repo.CloseIdleChangeSets(ctx, time.Now().Add(-changeSetIdle)); err != nil {
		return fmt.Errorf("close idle change sets: %w", err)
	}
	return nil
}

// MinRetentionDays and MaxRetentionDays bound agent_retention_days.
const (
	MinRetentionDays = 1
	MaxRetentionDays = 3650
)

// RetentionDays reads agent_retention_days (1..3650), else the default.
func (c *Core) RetentionDays(ctx context.Context) int {
	v, err := c.repo.GetSetting(ctx, "agent_retention_days")
	if err != nil {
		return defaultRetentionDays
	}
	n, err := strconv.Atoi(strings.Trim(strings.TrimSpace(v), `"`))
	if err != nil || n < MinRetentionDays || n > MaxRetentionDays {
		return defaultRetentionDays
	}
	return n
}

// PurgeChangeSets deletes the change sets older than agent_retention_days
// (default 90). The scheduler runs it every minute.
func (c *Core) PurgeChangeSets(ctx context.Context) error {
	days := c.RetentionDays(ctx)
	n, err := c.repo.PurgeChangeSets(ctx, time.Now().AddDate(0, 0, -days))
	if err != nil {
		return fmt.Errorf("purge change sets: %w", err)
	}
	if n > 0 {
		log.Printf("[services] purged %d change set(s) older than %d days", n, days)
	}
	return nil
}

// add records ref as a conflict, once, with reason when it isn't "".
func (e *ConflictError) add(ref changes.Ref, reason string) {
	if !slices.Contains(e.Entities, ref) {
		e.Entities = append(e.Entities, ref)
	}
	if reason != "" {
		e.Reasons = append(e.Reasons, reason)
	}
}

// sameEntities reports whether two listings of a set's entities match.
func sameEntities(a, b []models.ChangeEntity) bool {
	return slices.EqualFunc(a, b, func(x, y models.ChangeEntity) bool {
		return x.Type == y.Type && x.Key == y.Key && x.AfterHash == y.AfterHash && x.Tainted == y.Tainted
	})
}

func productCalendarIDs(b *models.ProductBooking) []int64 {
	if b == nil {
		return nil
	}
	ids := make([]int64, len(b.Calendars))
	for i, c := range b.Calendars {
		ids[i] = c.CalendarID
	}
	return ids
}

// checkProductAppointments adds to conflict the products whose restore
// would stop offering a calendar (deleting a product the set created, or
// taking off a calendar the set added) while that calendar has upcoming
// appointments, which customers may have booked through the product.
// Commerce counts appointments per calendar only, so an appointment for
// another product on the same calendar also refuses the undo; erring that
// way never strands a customer's booking. Orders are not checked: the
// commerce client has no route to them, and an order keeps its own copy of
// what was bought. A product that changed since the set is left to the
// transaction's conflict check. It runs before the transaction, since it
// calls commerce.
func (c *Core) checkProductAppointments(ctx context.Context, folio []models.ChangeEntity, conflict *ConflictError) error {
	type dropped struct {
		ref  changes.Ref
		cals []int64
	}
	var drops []dropped
	for _, e := range folio {
		if e.Type != string(changes.Product) || e.Tainted {
			continue
		}
		ref := entityRef(e)
		state, exists, err := c.entities[changes.Product].state(ctx, c.repo, e.Key)
		if err != nil {
			return internalError("failed to read the current state", err)
		}
		if !exists || changes.Hash(state, exists) != e.AfterHash {
			continue
		}
		var cur, before productState
		if err := json.Unmarshal(state, &cur); err != nil {
			return internalError("failed to read the current state", err)
		}
		if e.BeforeExists {
			if err := json.Unmarshal(e.Before, &before); err != nil {
				return internalError("the undo failed; nothing was restored", fmt.Errorf("product %s snapshot: %w", e.Key, err))
			}
		}
		keep := productCalendarIDs(before.Booking)
		var gone []int64
		for _, id := range productCalendarIDs(cur.Booking) {
			if !slices.Contains(keep, id) {
				gone = append(gone, id)
			}
		}
		if len(gone) > 0 {
			drops = append(drops, dropped{ref, gone})
		}
	}
	if len(drops) == 0 {
		return nil
	}
	cals, err := c.ListCalendars(ctx)
	if errors.Is(err, ErrBookingDisabled) {
		return nil // no commerce, so no appointments
	}
	if err != nil {
		return err
	}
	live := map[int64]int{}
	for _, cal := range cals {
		live[cal.ID] = cal.LiveAppointments
	}
	for _, d := range drops {
		for _, id := range d.cals {
			if n := live[id]; n > 0 {
				conflict.add(d.ref, fmt.Sprintf("product %s is bookable on calendar %d, which has %d upcoming appointment(s) that may be bookings of it; cancel or move them in the admin first", d.ref.Key, id, n))
			}
		}
	}
	return nil
}

// checkRestoredBooking runs, on the restored catalog, the checks the staff
// and product writes make: a calendar that a person-step product offers
// keeps a staff profile (DeleteStaff, UpdateStaff), and a restored
// person-step product has a profile for each of its calendars
// (checkBookingStaff). current holds the pre-restore state of the folio
// entities that existed. It runs after every restore, so entities restored
// together (a product and the profile it needs) are judged as a whole.
func checkRestoredBooking(ctx context.Context, r *models.Repository, folio []models.ChangeEntity, current map[changes.Ref][]byte, conflict *ConflictError) error {
	var staff map[int64]models.Staff
	loadStaff := func() error {
		if staff != nil {
			return nil
		}
		var err error
		staff, err = r.StaffByCalendar(ctx)
		if err != nil {
			return internalError("failed to load staff", err)
		}
		return nil
	}
	for _, e := range folio {
		ref := entityRef(e)
		if ref.Type == changes.Staff {
			prev, ok := current[ref]
			if !ok {
				continue // it didn't exist, so it left no calendar
			}
			var s staffState
			if err := json.Unmarshal(prev, &s); err != nil {
				return internalError("failed to read the current state", err)
			}
			if err := loadStaff(); err != nil {
				return err
			}
			if _, ok := staff[s.CalendarID]; ok {
				continue // the calendar still (or again) has a profile
			}
			inUse, err := r.CalendarInPersonStepUse(ctx, s.CalendarID)
			if err != nil {
				return internalError("failed to check staff use", err)
			}
			if inUse {
				conflict.add(ref, fmt.Sprintf("staff %s: calendar %d is offered by a product that asks the customer to choose a person, so its profile can't be removed or moved; remove the calendar from that product first", e.Key, s.CalendarID))
			}
		}
	}
	for _, e := range folio {
		if e.Type != string(changes.Product) || !e.BeforeExists {
			continue
		}
		id, err := parseEntityID(e.Key)
		if err != nil {
			return internalError("the undo failed; nothing was restored", err)
		}
		p, err := r.GetProductByID(ctx, id)
		if err != nil {
			return internalError("failed to load product", err)
		}
		if p == nil {
			continue
		}
		if err := checkBookingStaff(ctx, r, *p); err != nil {
			se, ok := AsError(err)
			if !ok || se.Status != http.StatusUnprocessableEntity {
				return err
			}
			conflict.add(entityRef(e), fmt.Sprintf("product %s can't be restored: %s", e.Key, se.Message))
		}
	}
	return nil
}
