package booking

import (
	"sort"
	"time"
)

// Interval is a half-open span of time [Start, End), in UTC.
type Interval struct{ Start, End time.Time }

// OpenWindows resolves rules (in loc) over [from, to) into maximal open
// intervals, sorted, as UTC instants.
//
// Everything starts closed. For each moment the covering rule with the lowest
// Priority wins; on equal priority the one with the higher Position (lower in
// the list) wins, and its Available decides. Rules are evaluated per local
// calendar day in minutes; a wall time that does not exist (spring-forward
// gap) maps to the instant the gap ends, so the missing hour is skipped.
func OpenWindows(rules []Rule, loc *time.Location, from, to time.Time) []Interval {
	if !to.After(from) {
		return nil
	}
	lf, lt := from.In(loc), to.In(loc)
	first := time.Date(lf.Year(), lf.Month(), lf.Day(), 0, 0, 0, 0, time.UTC)
	last := time.Date(lt.Year(), lt.Month(), lt.Day(), 0, 0, 0, 0, time.UTC)

	var out []Interval
	// Day arithmetic runs on UTC dates so DST never shifts the calendar date.
	for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
		ds := d.Format(dateLayout)
		var segs []segment
		bounds := []int{0, minutesPerDay}
		for _, r := range rules {
			s, e, ok := daySegments(r, d, ds)
			if !ok || e <= s {
				continue
			}
			segs = append(segs, segment{s, e, r.Priority, r.Position, r.Available})
			bounds = append(bounds, s, e)
		}
		if len(segs) == 0 {
			continue
		}
		sort.Ints(bounds)
		for i := 0; i+1 < len(bounds); i++ {
			a, b := bounds[i], bounds[i+1]
			if a == b {
				continue
			}
			var win *segment
			for j := range segs {
				sg := &segs[j]
				if sg.start > a || sg.end < b {
					continue
				}
				if win == nil || sg.priority < win.priority ||
					(sg.priority == win.priority && sg.position > win.position) {
					win = sg
				}
			}
			if win == nil || !win.available {
				continue
			}
			s, e := wallInstant(d, a, loc), wallInstant(d, b, loc)
			if e.After(s) {
				out = append(out, Interval{s, e})
			}
		}
	}
	return clip(merge(out), from.UTC(), to.UTC())
}

// wallInstant converts minute m of the local date d (given as a UTC
// midnight) to a UTC instant in loc. m = 1440 is the next day's midnight.
// A wall time inside a DST gap maps to the end of the gap.
func wallInstant(d time.Time, m int, loc *time.Location) time.Time {
	y, mo, dd := d.Date()
	t := time.Date(y, mo, dd, m/60, m%60, 0, 0, loc)
	want := time.Date(y, mo, dd, m/60, m%60, 0, 0, time.UTC)
	lt := t.In(loc)
	got := time.Date(lt.Year(), lt.Month(), lt.Day(), lt.Hour(), lt.Minute(), 0, 0, time.UTC)
	switch {
	case got.After(want): // normalised forward past the gap
		start, _ := t.ZoneBounds()
		t = start
	case got.Before(want): // normalised backward into the old offset
		_, end := t.ZoneBounds()
		t = end
	}
	return t.UTC()
}

// merge joins touching or overlapping intervals, returning them sorted.
func merge(in []Interval) []Interval {
	if len(in) == 0 {
		return nil
	}
	sort.Slice(in, func(i, j int) bool { return in[i].Start.Before(in[j].Start) })
	out := []Interval{in[0]}
	for _, iv := range in[1:] {
		lastIv := &out[len(out)-1]
		if !iv.Start.After(lastIv.End) {
			if iv.End.After(lastIv.End) {
				lastIv.End = iv.End
			}
			continue
		}
		out = append(out, iv)
	}
	return out
}

// clip trims intervals to [from, to) and drops empty ones.
func clip(in []Interval, from, to time.Time) []Interval {
	var out []Interval
	for _, iv := range in {
		if iv.Start.Before(from) {
			iv.Start = from
		}
		if iv.End.After(to) {
			iv.End = to
		}
		if iv.End.After(iv.Start) {
			out = append(out, iv)
		}
	}
	return out
}
