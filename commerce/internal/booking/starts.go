package booking

import "time"

// Service is the timing of one bookable product.
type Service struct{ Duration, Interval, BufferAfter time.Duration }

// Policy holds the booking-window limits relative to Now.
type Policy struct {
	Now        time.Time
	MinNotice  time.Duration
	MaxAdvance time.Duration // 0 = unlimited
}

// Starts returns the bookable starts (UTC, ascending) for the service in the
// windows, after removing busy intervals and the policy limits.
//
// The grid is counted from each window's Start at svc.Interval in real elapsed
// time, before any conflict is removed, so a booking never shifts the grid. A
// start is kept when [start, start+Duration) fits in its window, it is not
// before Now+MinNotice, not after Now+MaxAdvance (when MaxAdvance > 0), and
// [start, start+Duration+BufferAfter) overlaps no busy interval. Touching ends
// don't overlap. windows must be sorted and disjoint, as OpenWindows returns.
func Starts(windows []Interval, svc Service, busy []Interval, p Policy) []time.Time {
	if svc.Interval <= 0 || svc.Duration <= 0 {
		return nil
	}
	earliest := p.Now.Add(p.MinNotice)
	var out []time.Time
	for _, w := range windows {
		for t := w.Start; !t.Add(svc.Duration).After(w.End); t = t.Add(svc.Interval) {
			if t.Before(earliest) {
				continue
			}
			if p.MaxAdvance > 0 && t.After(p.Now.Add(p.MaxAdvance)) {
				continue
			}
			if overlapsAny(t, t.Add(svc.Duration+svc.BufferAfter), busy) {
				continue
			}
			out = append(out, t.UTC())
		}
	}
	return out
}

// Fits reports whether [start, start+svc.Duration) lies inside one window and
// start is on that window's grid. Used for checks of a requested start. It
// ignores busy time and policy.
func Fits(windows []Interval, svc Service, start time.Time) bool {
	if svc.Interval <= 0 || svc.Duration <= 0 {
		return false
	}
	for _, w := range windows {
		if start.Before(w.Start) || !start.Before(w.End) {
			continue
		}
		return start.Sub(w.Start)%svc.Interval == 0 && !start.Add(svc.Duration).After(w.End)
	}
	return false
}

// overlapsAny reports whether [s, e) overlaps any interval in busy.
func overlapsAny(s, e time.Time, busy []Interval) bool {
	for _, b := range busy {
		if s.Before(b.End) && b.Start.Before(e) {
			return true
		}
	}
	return false
}
