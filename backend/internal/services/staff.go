package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"folio/internal/changes"
	"folio/internal/models"
)

// Staff profiles are linked to commerce calendars (staff.calendar_id): a
// profile's calendar and active flag decide which products are bookable with
// whom, so a change pushes those products to commerce like a product save.

// ── Staff entity ──────────────────────────────────────────────────────────────

// staffState is a staff profile as change sets snapshot it (no timestamps).
type staffState struct {
	ID           int64                     `json:"id"`
	CalendarID   int64                     `json:"calendar_id"`
	Active       bool                      `json:"active"`
	Image        string                    `json:"image"`
	Sort         int                       `json:"sort"`
	Translations []models.StaffTranslation `json:"translations"`
}

func staffRef(id int64) changes.Ref {
	return changes.Ref{Type: changes.Staff, Key: strconv.FormatInt(id, 10)}
}

func (c *Core) registerStaff() {
	c.register(changes.Staff, entityKind{
		state: func(ctx context.Context, r *models.Repository, key string) ([]byte, bool, error) {
			id, err := parseEntityID(key)
			if err != nil {
				return nil, false, err
			}
			s, err := r.GetStaff(ctx, id)
			if errors.Is(err, models.ErrNotFound) {
				return nil, false, nil
			}
			if err != nil {
				return nil, false, err
			}
			b, err := json.Marshal(staffState{
				ID: s.ID, CalendarID: s.CalendarID, Active: s.Active, Image: s.Image,
				Sort: s.Sort, Translations: s.Translations,
			})
			return b, err == nil, err
		},
		restore: func(ctx context.Context, r *models.Repository, key string, before []byte, exists bool) (string, error) {
			id, err := parseEntityID(key)
			if err != nil {
				return "", err
			}
			// Drop calendars left queued by an earlier undo that rolled back.
			c.staffResyncs.Delete(key)
			var calendars []int64
			cur, err := r.GetStaff(ctx, id)
			switch {
			case err == nil:
				calendars = append(calendars, cur.CalendarID)
			case !errors.Is(err, models.ErrNotFound):
				return "", err
			}
			if !exists {
				if cur != nil {
					if err := r.DeleteStaff(ctx, id); err != nil {
						return "", err
					}
				}
			} else {
				var s staffState
				if err := json.Unmarshal(before, &s); err != nil {
					return "", fmt.Errorf("staff %d snapshot: %w", id, err)
				}
				if err := r.RestoreStaff(ctx, models.Staff{
					ID: id, CalendarID: s.CalendarID, Active: s.Active, Image: s.Image,
					Sort: s.Sort, Translations: s.Translations,
				}); err != nil {
					if errors.Is(err, models.ErrDuplicate) {
						return "", &ConflictError{Entities: []changes.Ref{staffRef(id)},
							Reasons: []string{fmt.Sprintf("staff %d: calendar %d has another staff profile now", id, s.CalendarID)}}
					}
					return "", err
				}
				calendars = append(calendars, s.CalendarID)
			}
			c.staffResyncs.Store(key, calendars)
			return "", nil
		},
		// The products of the calendars the profile left and joined are
		// pushed again, as after an admin save.
		afterRestore: func(ctx context.Context, key string) error {
			v, ok := c.staffResyncs.LoadAndDelete(key)
			if !ok {
				return nil
			}
			return c.syncCalendarProducts(ctx, v.([]int64)...)
		},
	})
}

// ── Staff ─────────────────────────────────────────────────────────────────────

const duplicateStaffMessage = "this calendar already has a staff profile"

// StaffInUseCode is the error code of a staff write refused because a
// person-step product offers the profile's calendar.
const StaffInUseCode = "staff_in_use"

func staffInUse() *Error {
	return &Error{Status: http.StatusConflict, Code: StaffInUseCode,
		Message: "this person is offered by a product that asks the customer to choose a person; remove the calendar from that product first"}
}

// validateStaff checks a staff payload; the error text is user-facing.
func validateStaff(s models.Staff, defaultLang string) error {
	if s.CalendarID <= 0 {
		return Invalid("calendar_id is required")
	}
	hasName := false
	for _, t := range s.Translations {
		if t.LangCode == "" {
			return Invalid("every translation needs a lang_code")
		}
		if t.LangCode == defaultLang && strings.TrimSpace(t.Name) != "" {
			hasName = true
		}
	}
	if !hasName {
		return Invalid("a name in the default language (" + defaultLang + ") is required")
	}
	return nil
}

func trimStaff(s *models.Staff) {
	s.Image = strings.TrimSpace(s.Image)
	for i := range s.Translations {
		s.Translations[i].Name = strings.TrimSpace(s.Translations[i].Name)
		s.Translations[i].Description = strings.TrimSpace(s.Translations[i].Description)
	}
	if s.Translations == nil {
		s.Translations = []models.StaffTranslation{}
	}
}

// checkStaff trims s and validates it against the default language.
func (c *Core) checkStaff(ctx context.Context, s *models.Staff) error {
	trimStaff(s)
	_, def := c.catalogLanguages(ctx, c.repo)
	return validateStaff(*s, def)
}

func loadStaff(ctx context.Context, r *models.Repository, id int64) (*models.Staff, error) {
	s, err := r.GetStaff(ctx, id)
	if errors.Is(err, models.ErrNotFound) {
		return nil, NotFound("staff not found")
	}
	if err != nil {
		return nil, internalError("failed to load staff", err)
	}
	return s, nil
}

// ListStaff returns every staff profile, by sort then id.
func (c *Core) ListStaff(ctx context.Context) ([]models.Staff, error) {
	items, err := c.repo.ListStaff(ctx)
	if err != nil {
		return nil, internalError("failed to load staff", err)
	}
	return items, nil
}

// GetStaff returns one staff profile, or a not-found error.
func (c *Core) GetStaff(ctx context.Context, id int64) (*models.Staff, error) {
	return loadStaff(ctx, c.repo, id)
}

// CreateStaff stores a new staff profile and pushes the products of its
// calendar. A failed push is a *SyncError (a warning for agents); the profile
// is stored either way. REST rebuilds the site itself; agents get a build.
func (c *Core) CreateStaff(ctx context.Context, s models.Staff) (*models.Staff, WriteResult, error) {
	if err := c.checkStaff(ctx, &s); err != nil {
		return nil, WriteResult{}, err
	}
	s.ID = 0
	var created *models.Staff
	res, err := c.write(ctx, func(w *Writer) error {
		id, err := w.Repo.CreateStaff(ctx, s)
		if errors.Is(err, models.ErrDuplicate) {
			return Conflict(duplicateStaffMessage)
		}
		if err != nil {
			return internalError("failed to create staff", err)
		}
		if err := w.Created(staffRef(id)); err != nil {
			return err
		}
		created, err = loadStaff(ctx, w.Repo, id)
		return err
	})
	if err != nil {
		return nil, WriteResult{}, err
	}
	syncErr := c.syncCalendarProducts(ctx, created.CalendarID)
	c.startBuild(ctx, &res, false)
	return created, res, syncResult(ctx, &res, syncErr, false, nil)
}

// UpdateStaff overwrites a staff profile. Moving it off a calendar that a
// person-step product offers is refused with StaffInUseCode. When the
// calendar or the active flag changed, the affected products are pushed.
func (c *Core) UpdateStaff(ctx context.Context, s models.Staff) (*models.Staff, WriteResult, error) {
	if err := c.checkStaff(ctx, &s); err != nil {
		return nil, WriteResult{}, err
	}
	var existing, updated *models.Staff
	res, err := c.write(ctx, func(w *Writer) error {
		var err error
		if existing, err = loadStaff(ctx, w.Repo, s.ID); err != nil {
			return err
		}
		// Moving the profile off its calendar leaves that calendar without a
		// public face, which a person-step product may not offer (as on delete).
		if s.CalendarID != existing.CalendarID {
			inUse, err := w.Repo.CalendarInPersonStepUse(ctx, existing.CalendarID)
			if err != nil {
				return internalError("failed to update staff", err)
			}
			if inUse {
				return staffInUse()
			}
		}
		if err := w.Track(staffRef(s.ID)); err != nil {
			return err
		}
		if err := w.Repo.UpdateStaff(ctx, s); err != nil {
			switch {
			case errors.Is(err, models.ErrDuplicate):
				return Conflict(duplicateStaffMessage)
			case errors.Is(err, models.ErrNotFound):
				return NotFound("staff not found")
			}
			return internalError("failed to update staff", err)
		}
		updated, err = loadStaff(ctx, w.Repo, s.ID)
		return err
	})
	if err != nil {
		return nil, WriteResult{}, err
	}
	var syncErr error
	if existing.Active != updated.Active || existing.CalendarID != updated.CalendarID {
		syncErr = c.syncCalendarProducts(ctx, existing.CalendarID, updated.CalendarID)
	}
	c.startBuild(ctx, &res, false)
	return updated, res, syncResult(ctx, &res, syncErr, false, nil)
}

// DeleteStaff removes a staff profile unless a person-step product offers
// its calendar (StaffInUseCode), and pushes that calendar's products.
func (c *Core) DeleteStaff(ctx context.Context, id int64) (WriteResult, error) {
	var existing *models.Staff
	res, err := c.write(ctx, func(w *Writer) error {
		var err error
		if existing, err = loadStaff(ctx, w.Repo, id); err != nil {
			return err
		}
		inUse, err := w.Repo.CalendarInPersonStepUse(ctx, existing.CalendarID)
		if err != nil {
			return internalError("failed to delete staff", err)
		}
		if inUse {
			return staffInUse()
		}
		if err := w.Track(staffRef(id)); err != nil {
			return err
		}
		if err := w.Repo.DeleteStaff(ctx, id); err != nil {
			if errors.Is(err, models.ErrNotFound) {
				return NotFound("staff not found")
			}
			return internalError("failed to delete staff", err)
		}
		return nil
	})
	if err != nil {
		return WriteResult{}, err
	}
	syncErr := c.syncCalendarProducts(ctx, existing.CalendarID)
	c.startBuild(ctx, &res, false)
	return res, syncResult(ctx, &res, syncErr, true, nil)
}
