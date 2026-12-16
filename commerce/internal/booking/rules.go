// Package booking is the pure scheduling engine for appointments: calendar
// rules, open windows and, later, the start grid. It does no I/O.
package booking

import (
	"strconv"
	"time"
)

// RuleType selects which fields of a Rule apply.
type RuleType string

const (
	DateRange     RuleType = "date_range"      // FromDate..ToDate, whole days, inclusive
	DateTimeRange RuleType = "datetime_range"  // FromDateTime..ToDateTime ("2006-01-02T15:04"), one block
	Months        RuleType = "months"          // FromMonth..ToMonth (1-12), whole months, every year, may wrap
	Weeks         RuleType = "weeks"           // FromWeek..ToWeek (ISO 1-53), whole weeks, every year, may wrap
	Weekdays      RuleType = "weekdays"        // FromWeekday..ToWeekday (1=Mon..7=Sun), whole days, may wrap
	TimeAllWeek   RuleType = "time_all_week"   // FromTime..ToTime every day
	TimeDateRange RuleType = "time_date_range" // FromTime..ToTime on each day FromDate..ToDate
	WeekdayTime   RuleType = "weekday_time"    // FromTime..ToTime every Weekday
)

// Rule is one row of a calendar's availability rules. Wall-clock values are
// in the calendar's time zone.
type Rule struct {
	ID        int64    `json:"id"`
	Position  int      `json:"position"`
	Type      RuleType `json:"type"`
	Title     string   `json:"title"`
	Priority  int      `json:"priority"`
	Available bool     `json:"available"`

	FromDate     string `json:"from_date,omitempty"`     // "2006-01-02"
	ToDate       string `json:"to_date,omitempty"`       // "2006-01-02"
	FromDateTime string `json:"from_datetime,omitempty"` // "2006-01-02T15:04"
	ToDateTime   string `json:"to_datetime,omitempty"`   // "2006-01-02T15:04"
	FromTime     string `json:"from_time,omitempty"`     // "15:04"
	ToTime       string `json:"to_time,omitempty"`       // "15:04"; "24:00" allowed
	FromMonth    int    `json:"from_month,omitempty"`    // 1-12
	ToMonth      int    `json:"to_month,omitempty"`      // 1-12
	FromWeek     int    `json:"from_week,omitempty"`     // ISO 1-53
	ToWeek       int    `json:"to_week,omitempty"`       // ISO 1-53
	FromWeekday  int    `json:"from_weekday,omitempty"`  // 1=Mon..7=Sun
	ToWeekday    int    `json:"to_weekday,omitempty"`    // 1=Mon..7=Sun
	Weekday      int    `json:"weekday,omitempty"`       // 1=Mon..7=Sun
}

const (
	dateLayout     = "2006-01-02"
	dateTimeLayout = "2006-01-02T15:04"
	minutesPerDay  = 24 * 60
)

// ValidateRule returns "" or the name of the first invalid field.
func ValidateRule(r Rule) string {
	switch r.Type {
	case DateRange, DateTimeRange, Months, Weeks, Weekdays, TimeAllWeek, TimeDateRange, WeekdayTime:
	default:
		return "type"
	}
	if r.Priority < 0 {
		return "priority"
	}
	switch r.Type {
	case DateRange:
		return validDates(r.FromDate, r.ToDate)
	case DateTimeRange:
		from, ok := parseCanonical(dateTimeLayout, r.FromDateTime)
		if !ok {
			return "from_datetime"
		}
		to, ok := parseCanonical(dateTimeLayout, r.ToDateTime)
		if !ok || !to.After(from) {
			return "to_datetime"
		}
	case Months:
		return validRange(r.FromMonth, r.ToMonth, 12, "from_month", "to_month")
	case Weeks:
		return validRange(r.FromWeek, r.ToWeek, 53, "from_week", "to_week")
	case Weekdays:
		return validRange(r.FromWeekday, r.ToWeekday, 7, "from_weekday", "to_weekday")
	case TimeAllWeek:
		return validTimes(r.FromTime, r.ToTime)
	case TimeDateRange:
		if f := validDates(r.FromDate, r.ToDate); f != "" {
			return f
		}
		return validTimes(r.FromTime, r.ToTime)
	case WeekdayTime:
		if r.Weekday < 1 || r.Weekday > 7 {
			return "weekday"
		}
		return validTimes(r.FromTime, r.ToTime)
	}
	return ""
}

func validDates(from, to string) string {
	f, ok := parseCanonical(dateLayout, from)
	if !ok {
		return "from_date"
	}
	t, ok := parseCanonical(dateLayout, to)
	if !ok || t.Before(f) {
		return "to_date"
	}
	return ""
}

// parseCanonical parses s and accepts it only in the layout's exact form
// (time.Parse alone would take a one-digit hour), so the engine can compare
// and slice these strings safely.
func parseCanonical(layout, s string) (time.Time, bool) {
	t, err := time.Parse(layout, s)
	if err != nil || t.Format(layout) != s {
		return time.Time{}, false
	}
	return t, true
}

func validRange(from, to, max int, fromName, toName string) string {
	if from < 1 || from > max {
		return fromName
	}
	if to < 1 || to > max {
		return toName
	}
	return ""
}

func validTimes(from, to string) string {
	f, ok := parseClock(from)
	if !ok || f >= minutesPerDay {
		return "from_time"
	}
	t, ok := parseClock(to)
	if !ok || t <= f {
		return "to_time"
	}
	return ""
}

// parseClock parses "HH:MM" into minutes after midnight, accepting "24:00".
func parseClock(s string) (int, bool) {
	if len(s) != 5 || s[2] != ':' {
		return 0, false
	}
	h, err1 := strconv.Atoi(s[:2])
	m, err2 := strconv.Atoi(s[3:])
	if err1 != nil || err2 != nil || h < 0 || m < 0 || m > 59 {
		return 0, false
	}
	if h == 24 && m == 0 {
		return minutesPerDay, true
	}
	if h > 23 {
		return 0, false
	}
	return h*60 + m, true
}

// inWrapRange reports whether x lies in from..to inclusive, wrapping past the
// maximum when from > to.
func inWrapRange(x, from, to int) bool {
	if from <= to {
		return from <= x && x <= to
	}
	return x >= from || x <= to
}

// isoWeekday returns 1=Monday..7=Sunday.
func isoWeekday(d time.Time) int {
	wd := int(d.Weekday())
	if wd == 0 {
		return 7
	}
	return wd
}

// segment is a span of minutes [start, end) on one local day covered by a rule.
type segment struct {
	start, end int
	priority   int
	position   int
	available  bool
}

// daySegments returns the part of day d (a local date at midnight, its wall
// date given as the "2006-01-02" string ds) that rule r covers. Invalid rules
// cover nothing.
func daySegments(r Rule, d time.Time, ds string) (start, end int, ok bool) {
	if ValidateRule(r) != "" {
		return 0, 0, false
	}
	whole := func(cond bool) (int, int, bool) { return 0, minutesPerDay, cond }
	clock := func(cond bool) (int, int, bool) {
		if !cond {
			return 0, 0, false
		}
		f, _ := parseClock(r.FromTime)
		t, _ := parseClock(r.ToTime)
		return f, t, true
	}
	switch r.Type {
	case DateRange:
		return whole(r.FromDate <= ds && ds <= r.ToDate)
	case Months:
		return whole(inWrapRange(int(d.Month()), r.FromMonth, r.ToMonth))
	case Weeks:
		_, wk := d.ISOWeek()
		return whole(inWrapRange(wk, r.FromWeek, r.ToWeek))
	case Weekdays:
		return whole(inWrapRange(isoWeekday(d), r.FromWeekday, r.ToWeekday))
	case TimeAllWeek:
		return clock(true)
	case TimeDateRange:
		return clock(r.FromDate <= ds && ds <= r.ToDate)
	case WeekdayTime:
		return clock(isoWeekday(d) == r.Weekday)
	case DateTimeRange:
		fd, fc := r.FromDateTime[:10], r.FromDateTime[11:]
		td, tc := r.ToDateTime[:10], r.ToDateTime[11:]
		if ds < fd || ds > td {
			return 0, 0, false
		}
		start, end = 0, minutesPerDay
		if ds == fd {
			start, _ = parseClock(fc)
		}
		if ds == td {
			end, _ = parseClock(tc)
		}
		return start, end, end > start
	}
	return 0, 0, false
}
