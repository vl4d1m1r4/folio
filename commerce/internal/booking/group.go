package booking

import (
	"sort"
	"time"
)

// Dayparts are the boundaries, in minutes after local midnight, where the
// afternoon and the evening begin. Earlier starts are morning.
type Dayparts struct{ AfternoonFrom, EveningFrom int }

// Slot is one bookable start as shown in a display zone.
type Slot struct {
	Start      time.Time `json:"start_utc"`
	End        time.Time `json:"end_utc"`
	LocalStart string    `json:"local_start"` // "13:30"
	LocalEnd   string    `json:"local_end"`   // "14:00"
	Offset     string    `json:"offset"`      // "+01:00"
	Daypart    string    `json:"daypart"`     // "morning" | "afternoon" | "evening"
}

// Day is the slots of one local date in the display zone.
type Day struct {
	Date  string `json:"date"` // "2006-01-02" in the display zone
	Slots []Slot `json:"slots"`
}

// Group arranges starts by local date in display, in order. Each slot ends at
// start+svc.Duration; the daypart comes from the start's local minute. A
// repeated wall time (DST fall-back) gives distinct slots told apart by Offset.
func Group(starts []time.Time, svc Service, display *time.Location, dp Dayparts) []Day {
	sorted := append([]time.Time(nil), starts...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Before(sorted[j]) })

	days := []Day{}
	for _, s := range sorted {
		ls := s.In(display)
		le := s.Add(svc.Duration).In(display)
		date := ls.Format(dateLayout)
		if len(days) == 0 || days[len(days)-1].Date != date {
			days = append(days, Day{Date: date, Slots: []Slot{}})
		}
		d := &days[len(days)-1]
		d.Slots = append(d.Slots, Slot{
			Start:      s.UTC(),
			End:        s.Add(svc.Duration).UTC(),
			LocalStart: ls.Format("15:04"),
			LocalEnd:   le.Format("15:04"),
			Offset:     ls.Format("-07:00"),
			Daypart:    daypart(ls.Hour()*60+ls.Minute(), dp),
		})
	}
	return days
}

func daypart(minute int, dp Dayparts) string {
	switch {
	case minute >= dp.EveningFrom:
		return "evening"
	case minute >= dp.AfternoonFrom:
		return "afternoon"
	default:
		return "morning"
	}
}
