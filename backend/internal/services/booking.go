package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"folio/internal/actor"
	"folio/internal/changes"
	"folio/internal/commerce"
	"folio/internal/models"
)

// Booking calendars, their rules and the booking settings live in commerce.
// Folio reaches them only through BookingAPI (commerce.Client, which
// allowlists the eight /internal/admin/booking/* routes). Change sets
// snapshot them as remote entities: writeRemote reads the before and after
// state over HTTP outside any transaction and records both in one short one.

// BookingAPI is the commerce booking API; *commerce.Client implements it.
type BookingAPI interface {
	ListCalendars(ctx context.Context) ([]commerce.Calendar, error)
	CreateCalendar(ctx context.Context, name, tz string) (commerce.Calendar, error)
	UpdateCalendar(ctx context.Context, id int64, name, tz string) (commerce.Calendar, []int64, error)
	DeleteCalendar(ctx context.Context, id int64) error
	GetRules(ctx context.Context, id int64) (json.RawMessage, error)
	PutRules(ctx context.Context, id int64, rules json.RawMessage) (json.RawMessage, []int64, error)
	GetBookingSettings(ctx context.Context) (json.RawMessage, error)
	PutBookingSettings(ctx context.Context, v json.RawMessage) (json.RawMessage, error)
}

// ErrBookingDisabled is returned by every booking call when commerce is off.
var ErrBookingDisabled = Unavailable("commerce_disabled", "Booking needs the shop service. Ask the developer to set COMMERCE_ENABLED=true (with COMMERCE_SECRET and COMMERCE_URL) and restart Folio.")

// UndoConflictCode is the error code of a ConflictError.
const UndoConflictCode = "undo_conflict"

// ConflictError refuses an undo: Entities changed since the change set, or
// can't be restored (Reasons says why, when known).
type ConflictError struct {
	Entities []changes.Ref
	Reasons  []string
}

func (e *ConflictError) Error() string {
	items := make([]string, len(e.Entities))
	for i, r := range e.Entities {
		items[i] = string(r.Type) + ":" + r.Key
	}
	msg := "undo refused: these entities changed since or can't be restored: " + strings.Join(items, ", ")
	if len(e.Reasons) > 0 {
		msg += " (" + strings.Join(e.Reasons, "; ") + ")"
	}
	return msg
}

// As lets AsError (and errors.As with **Error) see a ConflictError as a 409
// undo_conflict.
func (e *ConflictError) As(target any) bool {
	if p, ok := target.(**Error); ok {
		*p = &Error{Status: http.StatusConflict, Code: UndoConflictCode, Message: e.Error()}
		return true
	}
	return false
}

// bookingError turns a commerce client error into a service error. Commerce's
// 4xx answers keep their status, code and message (e.g. invalid_rule's
// "rule 2: invalid from_time"), so agents see what to fix.
func bookingError(err error) error {
	if err == nil {
		return nil
	}
	var ue *commerce.UnreachableError
	if errors.As(err, &ue) {
		return Unavailable("commerce_unreachable", "The shop service is unreachable. Try again shortly; if it persists, ask the developer to check that the commerce service is running.")
	}
	var ae *commerce.APIError
	if errors.As(err, &ae) {
		switch {
		case ae.Status == http.StatusUnauthorized:
			log.Printf("[services] booking: commerce refused the shared secret: %v", err)
			return Gateway("the shop service refused Folio's credentials; ask the developer to check COMMERCE_SECRET")
		case ae.Status >= 400 && ae.Status < 500:
			code := ae.Code
			if code == "" {
				code = "commerce_error"
			}
			msg := ae.Message
			if msg == "" {
				msg = http.StatusText(ae.Status)
			}
			se := &Error{Status: ae.Status, Code: code, Message: msg}
			if ae.Code == "invalid_field" {
				se.Path = ae.Field
			}
			return se
		}
		log.Printf("[services] booking: %v", err)
		return Gateway("the shop service failed (HTTP " + strconv.Itoa(ae.Status) + ")")
	}
	log.Printf("[services] booking: %v", err)
	return Gateway("unexpected answer from the shop service")
}

func (c *Core) bookingAPI() (BookingAPI, error) {
	if c.booking == nil {
		return nil, ErrBookingDisabled
	}
	return c.booking, nil
}

// calendarAPI is bookingAPI for a call on calendar id, which must be positive
// (the client's route allowlist refuses any other).
func (c *Core) calendarAPI(id int64) (BookingAPI, error) {
	api, err := c.bookingAPI()
	if err == nil && id <= 0 {
		err = NotFound("calendar not found")
	}
	return api, err
}

// ── Remote entities ───────────────────────────────────────────────────────────

func calendarRef(id int64) changes.Ref {
	return changes.Ref{Type: changes.Calendar, Key: strconv.FormatInt(id, 10)}
}

func calendarRulesRef(id int64) changes.Ref {
	return changes.Ref{Type: changes.CalendarRules, Key: strconv.FormatInt(id, 10)}
}

var bookingSettingsRef = changes.Ref{Type: changes.BookingSettings, Key: "-"}

// calendarState is a calendar as change sets snapshot it: live_appointments
// is commerce's business, not an edit, so it is left out.
type calendarState struct {
	Name     string `json:"name"`
	TimeZone string `json:"time_zone"`
}

// rulesState drops the ids and positions commerce assigns on every save (the
// list order is the order), so a restored list hashes like the original.
func rulesState(rules json.RawMessage) ([]byte, error) {
	var rs []map[string]json.RawMessage
	if err := json.Unmarshal(rules, &rs); err != nil {
		return nil, fmt.Errorf("rules: %w", err)
	}
	if rs == nil {
		rs = []map[string]json.RawMessage{}
	}
	for _, r := range rs {
		delete(r, "id")
		delete(r, "position")
	}
	return json.Marshal(rs)
}

// calendarReferences lists why Folio still needs calendar id: a staff profile
// or product booking settings that point at it. Undo may delete a calendar it
// created only when this is empty (Task 15 also checks commerce's
// live_appointments before restoring anything).
func calendarReferences(ctx context.Context, r *models.Repository, id int64) ([]string, error) {
	var reasons []string
	staff, err := r.StaffByCalendar(ctx)
	if err != nil {
		return nil, err
	}
	if s, ok := staff[id]; ok {
		reasons = append(reasons, fmt.Sprintf("calendar %d has staff profile %d", id, s.ID))
	}
	products, err := r.ProductIDsUsingCalendar(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(products) > 0 {
		ps := make([]string, len(products))
		for i, p := range products {
			ps[i] = strconv.FormatInt(p, 10)
		}
		reasons = append(reasons, fmt.Sprintf("calendar %d is bookable in product(s) %s", id, strings.Join(ps, ", ")))
	}
	return reasons, nil
}

func (c *Core) registerBooking() {
	c.register(changes.Calendar, entityKind{
		remote: true,
		state: func(ctx context.Context, _ *models.Repository, key string) ([]byte, bool, error) {
			id, err := parseEntityID(key)
			if err != nil {
				return nil, false, err
			}
			api, err := c.bookingAPI()
			if err != nil {
				return nil, false, err
			}
			cals, err := api.ListCalendars(ctx)
			if err != nil {
				return nil, false, bookingError(err)
			}
			for _, cal := range cals {
				if cal.ID == id {
					b, err := json.Marshal(calendarState{Name: cal.Name, TimeZone: cal.TimeZone})
					return b, err == nil, err
				}
			}
			return nil, false, nil
		},
		restore: func(ctx context.Context, r *models.Repository, key string, before []byte, exists bool) (string, error) {
			id, err := parseEntityID(key)
			if err != nil {
				return "", err
			}
			api, err := c.bookingAPI()
			if err != nil {
				return "", err
			}
			if !exists {
				reasons, err := calendarReferences(ctx, r, id)
				if err != nil {
					return "", err
				}
				if len(reasons) > 0 {
					return "", &ConflictError{Entities: []changes.Ref{calendarRef(id)}, Reasons: reasons}
				}
				err = api.DeleteCalendar(ctx, id)
				var ae *commerce.APIError
				if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
					return "", nil // already gone
				}
				return "", bookingError(err)
			}
			var s calendarState
			if err := json.Unmarshal(before, &s); err != nil {
				return "", fmt.Errorf("calendar %d snapshot: %w", id, err)
			}
			_, flagged, err := api.UpdateCalendar(ctx, id, s.Name, s.TimeZone)
			if err != nil {
				return "", bookingError(err)
			}
			return flaggedNote(fmt.Sprintf("calendar %d", id), flagged), nil
		},
	})
	c.register(changes.CalendarRules, entityKind{
		remote: true,
		state: func(ctx context.Context, _ *models.Repository, key string) ([]byte, bool, error) {
			id, err := parseEntityID(key)
			if err != nil {
				return nil, false, err
			}
			api, err := c.bookingAPI()
			if err != nil {
				return nil, false, err
			}
			rules, err := api.GetRules(ctx, id)
			var ae *commerce.APIError
			if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
				return nil, false, nil
			}
			if err != nil {
				return nil, false, bookingError(err)
			}
			b, err := rulesState(rules)
			return b, err == nil, err
		},
		restore: func(ctx context.Context, _ *models.Repository, key string, before []byte, exists bool) (string, error) {
			// Rules exist exactly while their calendar does; the calendar's
			// own restore deletes it.
			if !exists {
				return "", nil
			}
			id, err := parseEntityID(key)
			if err != nil {
				return "", err
			}
			api, err := c.bookingAPI()
			if err != nil {
				return "", err
			}
			_, flagged, err := api.PutRules(ctx, id, before)
			if err != nil {
				return "", bookingError(err)
			}
			return flaggedNote(fmt.Sprintf("the rules of calendar %d", id), flagged), nil
		},
	})
	c.register(changes.BookingSettings, entityKind{
		remote: true,
		state: func(ctx context.Context, _ *models.Repository, _ string) ([]byte, bool, error) {
			api, err := c.bookingAPI()
			if err != nil {
				return nil, false, err
			}
			v, err := api.GetBookingSettings(ctx)
			if err != nil {
				return nil, false, bookingError(err)
			}
			return v, true, nil
		},
		restore: func(ctx context.Context, _ *models.Repository, _ string, before []byte, exists bool) (string, error) {
			if !exists {
				return "", nil
			}
			api, err := c.bookingAPI()
			if err != nil {
				return "", err
			}
			_, err = api.PutBookingSettings(ctx, before)
			return "", bookingError(err)
		},
	})
}

// flaggedNote is the undo note for the appointments a restore of what left
// outside open time (commerce's "flagged"), or "" when there are none. A
// normal write returns them to its caller; an undo must not drop them.
func flaggedNote(what string, flagged []int64) string {
	if len(flagged) == 0 {
		return ""
	}
	ids := make([]string, len(flagged))
	for i, id := range flagged {
		ids[i] = strconv.FormatInt(id, 10)
	}
	return fmt.Sprintf("restoring %s left appointment(s) %s outside open time; check them in the admin", what, strings.Join(ids, ", "))
}

// writeRemote runs call, a write to a commerce entity. With a change set on
// the actor it reads ref's before state first and its after state once call
// succeeded, then records both in one short transaction; the HTTP calls never
// run inside a Folio transaction, so the SQLite write lock isn't held across
// them. Only the set's first touch keeps its before (RecordEntityBefore
// ignores later ones).
//
// The whole sequence runs under bookingMu, so two writes to booking entities
// can't interleave: otherwise a second write could read its before after the
// first write's PUT but record it first, and the set would keep the wrong
// before (or a stale after-hash).
func (c *Core) writeRemote(ctx context.Context, ref changes.Ref, call func() error) error {
	c.bookingMu.Lock()
	defer c.bookingMu.Unlock()
	setID := actor.From(ctx).ChangeSetID
	if setID == "" {
		return call()
	}
	k, ok := c.entities[ref.Type]
	if !ok || !k.remote {
		return fmt.Errorf("services: %q is not a remote entity type", ref.Type)
	}
	// Refuse before calling commerce, so a write into a set an undo closed
	// changes nothing. Undo closes sets under bookingMu, which this holds, so
	// the set can't close between here and the record.
	if err := c.checkSetWritable(ctx, c.repo, setID); err != nil {
		return err
	}
	before, exists, err := k.state(ctx, c.repo, ref.Key)
	if err != nil {
		return err
	}
	if !exists {
		before = nil
	}
	if err := call(); err != nil {
		return err
	}
	return c.recordRemoteWrite(ctx, setID, ref, before, exists)
}

// checkSetWritable is Writer.checkSet for the commerce writes, which run
// outside a Folio write transaction.
func (c *Core) checkSetWritable(ctx context.Context, r *models.Repository, setID string) error {
	if err := r.CheckChangeSetWritable(ctx, setID); err != nil {
		if errors.Is(err, models.ErrChangeSetUnavailable) {
			return ChangeSetUnavailable(setID)
		}
		return internalError("failed to load the change set", err)
	}
	return nil
}

// unknownAfterHash marks an after state that couldn't be read; it matches no
// state, so undo treats the entity as changed since.
const unknownAfterHash = "unknown"

// recordRemote records ref's before (first touch only) and its current
// after-hash in setID. It runs after the remote write succeeded, so a failure
// to read the after state is logged rather than reported as a failed write.
// Undo uses it to record its own (already closed) set.
func (c *Core) recordRemote(ctx context.Context, setID string, ref changes.Ref, before []byte, exists bool) error {
	return c.recordRemoteEntity(ctx, setID, ref, before, exists, false)
}

// recordRemoteWrite is recordRemote for an agent's write: the set must
// still be writable, and an entity the set already holds is tainted when
// before (its state just before this write) isn't the set's last after
// state, as Writer.Track does.
func (c *Core) recordRemoteWrite(ctx context.Context, setID string, ref changes.Ref, before []byte, exists bool) error {
	return c.recordRemoteEntity(ctx, setID, ref, before, exists, true)
}

func (c *Core) recordRemoteEntity(ctx context.Context, setID string, ref changes.Ref, before []byte, exists, write bool) error {
	hash := unknownAfterHash
	if after, aExists, err := c.entities[ref.Type].state(ctx, c.repo, ref.Key); err != nil {
		log.Printf("[services] change set %s: read %s:%s after write: %v", setID, ref.Type, ref.Key, err)
	} else {
		hash = changes.Hash(after, aExists)
	}
	err := c.repo.InTx(ctx, func(tx *models.Repository) error {
		if write {
			if err := c.checkSetWritable(ctx, tx, setID); err != nil {
				return err
			}
		}
		first, err := tx.RecordEntityBefore(ctx, setID, string(ref.Type), ref.Key, before, exists)
		if err != nil {
			return err
		}
		if write && !first {
			if err := tx.TaintEntityIfChanged(ctx, setID, string(ref.Type), ref.Key, changes.Hash(before, exists)); err != nil {
				return err
			}
		}
		if err := tx.SetEntityAfterHash(ctx, setID, string(ref.Type), ref.Key, hash); err != nil {
			return err
		}
		return tx.TouchChangeSet(ctx, setID)
	})
	if err != nil {
		return internalError("the shop service saved the change, but it could not be recorded in the change set", err)
	}
	return nil
}

// ── Calendars ─────────────────────────────────────────────────────────────────

// ListCalendars returns every commerce calendar.
func (c *Core) ListCalendars(ctx context.Context) ([]commerce.Calendar, error) {
	api, err := c.bookingAPI()
	if err != nil {
		return nil, err
	}
	cals, err := api.ListCalendars(ctx)
	if err != nil {
		return nil, bookingError(err)
	}
	return cals, nil
}

// CreateCalendar creates a commerce calendar, recorded as absent before.
func (c *Core) CreateCalendar(ctx context.Context, name, tz string) (commerce.Calendar, WriteResult, error) {
	api, err := c.bookingAPI()
	if err != nil {
		return commerce.Calendar{}, WriteResult{}, err
	}
	c.bookingMu.Lock()
	defer c.bookingMu.Unlock()
	setID := actor.From(ctx).ChangeSetID
	if setID != "" {
		// As in writeRemote: refuse before commerce creates anything.
		if err := c.checkSetWritable(ctx, c.repo, setID); err != nil {
			return commerce.Calendar{}, WriteResult{}, err
		}
	}
	cal, err := api.CreateCalendar(ctx, name, tz)
	if err != nil {
		return commerce.Calendar{}, WriteResult{}, bookingError(err)
	}
	if setID != "" {
		if err := c.recordRemoteWrite(ctx, setID, calendarRef(cal.ID), nil, false); err != nil {
			return cal, WriteResult{}, err
		}
	}
	return cal, WriteResult{ChangeSetID: setID}, nil
}

// UpdateCalendar renames a calendar or changes its time zone. flagged lists
// the appointments a zone change left outside open time.
func (c *Core) UpdateCalendar(ctx context.Context, id int64, name, tz string) (cal commerce.Calendar, flagged []int64, res WriteResult, err error) {
	api, err := c.calendarAPI(id)
	if err != nil {
		return cal, nil, res, err
	}
	err = c.writeRemote(ctx, calendarRef(id), func() error {
		var err error
		cal, flagged, err = api.UpdateCalendar(ctx, id, name, tz)
		return bookingError(err)
	})
	if err != nil {
		return commerce.Calendar{}, nil, WriteResult{}, err
	}
	return cal, flagged, WriteResult{ChangeSetID: actor.From(ctx).ChangeSetID}, nil
}

// ── Rules ─────────────────────────────────────────────────────────────────────

// GetRules returns a calendar's rules array.
func (c *Core) GetRules(ctx context.Context, id int64) (json.RawMessage, error) {
	api, err := c.calendarAPI(id)
	if err != nil {
		return nil, err
	}
	rules, err := api.GetRules(ctx, id)
	if err != nil {
		return nil, bookingError(err)
	}
	return rules, nil
}

// SetRules replaces a calendar's rules (a JSON array; commerce validates each
// rule) and returns the saved rules and the appointments now outside open
// time.
func (c *Core) SetRules(ctx context.Context, id int64, rules json.RawMessage) (saved json.RawMessage, flagged []int64, res WriteResult, err error) {
	api, err := c.calendarAPI(id)
	if err != nil {
		return nil, nil, res, err
	}
	var list []json.RawMessage
	if err := json.Unmarshal(rules, &list); err != nil || list == nil {
		return nil, nil, res, Invalid("rules must be a JSON array of rule objects")
	}
	err = c.writeRemote(ctx, calendarRulesRef(id), func() error {
		var err error
		saved, flagged, err = api.PutRules(ctx, id, rules)
		return bookingError(err)
	})
	if err != nil {
		return nil, nil, WriteResult{}, err
	}
	return saved, flagged, WriteResult{ChangeSetID: actor.From(ctx).ChangeSetID}, nil
}

// ── Booking settings ──────────────────────────────────────────────────────────

// GetBookingSettings returns the booking settings object.
func (c *Core) GetBookingSettings(ctx context.Context) (json.RawMessage, error) {
	api, err := c.bookingAPI()
	if err != nil {
		return nil, err
	}
	v, err := api.GetBookingSettings(ctx)
	if err != nil {
		return nil, bookingError(err)
	}
	return v, nil
}

// SetBookingSettings applies patch (a JSON object of setting keys) over the
// current settings. Only the patch's keys are sent: commerce keeps the keys a
// PUT leaves out, so concurrent patches of different keys both survive.
// Unknown keys are refused, since commerce would silently ignore them.
func (c *Core) SetBookingSettings(ctx context.Context, patch json.RawMessage) (out json.RawMessage, res WriteResult, err error) {
	api, err := c.bookingAPI()
	if err != nil {
		return nil, res, err
	}
	var p map[string]json.RawMessage
	if err := json.Unmarshal(patch, &p); err != nil || p == nil {
		return nil, res, Invalid("booking settings must be a JSON object")
	}
	cur, err := api.GetBookingSettings(ctx)
	if err != nil {
		return nil, res, bookingError(err)
	}
	var current map[string]json.RawMessage
	if err := json.Unmarshal(cur, &current); err != nil || current == nil {
		return nil, res, bookingError(fmt.Errorf("booking settings: %s is not an object", cur))
	}
	keys := make([]string, 0, len(p))
	for k := range p {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if _, ok := current[k]; !ok {
			known := make([]string, 0, len(current))
			for m := range current {
				known = append(known, m)
			}
			sort.Strings(known)
			e := Invalid("unknown booking setting; known: " + strings.Join(known, ", "))
			e.Path = k
			return nil, res, e
		}
	}
	body, err := json.Marshal(p)
	if err != nil {
		return nil, res, err
	}
	err = c.writeRemote(ctx, bookingSettingsRef, func() error {
		var err error
		out, err = api.PutBookingSettings(ctx, body)
		return bookingError(err)
	})
	if err != nil {
		return nil, WriteResult{}, err
	}
	return out, WriteResult{ChangeSetID: actor.From(ctx).ChangeSetID}, nil
}
