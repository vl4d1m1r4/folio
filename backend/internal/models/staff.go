package models

import "errors"

// ErrNotFound is returned when the requested row does not exist.
var ErrNotFound = errors.New("not found")

// ErrDuplicate is returned when a write breaks a uniqueness rule.
var ErrDuplicate = errors.New("duplicate")

// StaffTranslation is a staff member's public text in one language.
type StaffTranslation struct {
	LangCode    string `json:"lang_code"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Staff is the public profile of a person whose bookings live in a commerce
// calendar (CalendarID).
type Staff struct {
	ID           int64              `json:"id"`
	CalendarID   int64              `json:"calendar_id"`
	Active       bool               `json:"active"`
	Image        string             `json:"image"` // media filename, "" = none
	Sort         int                `json:"sort"`
	Translations []StaffTranslation `json:"translations"`
}

// PublicStaff is the single-language staff profile served to the site.
type PublicStaff struct {
	ID          int64       `json:"id"`
	CalendarID  int64       `json:"calendar_id"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Image       *CoverImage `json:"image"` // nil when the profile has no image
}
