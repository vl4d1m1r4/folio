package booking

import (
	"reflect"
	"testing"
	"time"
)

func skopje(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Skopje")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// w builds the expected UTC interval for local wall times on a Skopje day.
// "24:00" means midnight at the start of the next day.
func w(t *testing.T, day, from, to string) Interval {
	t.Helper()
	loc := skopje(t)
	at := func(hm string) time.Time {
		d, err := time.ParseInLocation("2006-01-02", day, loc)
		if err != nil {
			t.Fatal(err)
		}
		if hm == "24:00" {
			return time.Date(d.Year(), d.Month(), d.Day()+1, 0, 0, 0, 0, loc).UTC()
		}
		c, err := time.Parse("15:04", hm)
		if err != nil {
			t.Fatal(err)
		}
		return time.Date(d.Year(), d.Month(), d.Day(), c.Hour(), c.Minute(), 0, 0, loc).UTC()
	}
	return Interval{Start: at(from), End: at(to)}
}

func day(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.ParseInLocation("2006-01-02", s, skopje(t))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// openAt reports whether the instant at falls inside one of the windows.
func openAt(ws []Interval, at time.Time) bool {
	for _, iv := range ws {
		if !at.Before(iv.Start) && at.Before(iv.End) {
			return true
		}
	}
	return false
}

func wednesdayShift() Rule {
	return Rule{Type: WeekdayTime, Weekday: 3, FromTime: "17:00", ToTime: "20:00", Priority: 10, Available: true}
}

func TestOpenWindows_StartsClosed(t *testing.T) {
	loc := skopje(t)
	got := OpenWindows(nil, loc, day(t, "2026-12-14"), day(t, "2026-12-21"))
	if len(got) != 0 {
		t.Fatalf("want no windows, got %v", got)
	}
}

func TestOpenWindows_WednesdayShift(t *testing.T) {
	loc := skopje(t)
	got := OpenWindows([]Rule{wednesdayShift()}, loc, day(t, "2026-12-14"), day(t, "2026-12-21"))
	want := []Interval{{
		Start: time.Date(2026, 12, 16, 16, 0, 0, 0, time.UTC),
		End:   time.Date(2026, 12, 16, 19, 0, 0, 0, time.UTC),
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got[0].Start.Location() != time.UTC {
		t.Fatalf("want UTC instants, got %v", got[0].Start.Location())
	}
}

func TestOpenWindows_SplitShiftAndBreak(t *testing.T) {
	loc := skopje(t)
	rules := []Rule{
		{Position: 0, Type: TimeAllWeek, FromTime: "09:00", ToTime: "17:00", Priority: 10, Available: true},
		{Position: 1, Type: TimeAllWeek, FromTime: "12:00", ToTime: "13:00", Priority: 10, Available: false},
	}
	got := OpenWindows(rules, loc, day(t, "2026-12-14"), day(t, "2026-12-16"))
	want := []Interval{
		w(t, "2026-12-14", "09:00", "12:00"), w(t, "2026-12-14", "13:00", "17:00"),
		w(t, "2026-12-15", "09:00", "12:00"), w(t, "2026-12-15", "13:00", "17:00"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestOpenWindows_LowerRowWins(t *testing.T) {
	loc := skopje(t)
	shift := wednesdayShift()
	closure := Rule{Type: DateRange, FromDate: "2026-12-16", ToDate: "2026-12-16", Priority: 10, Available: false}

	shift.Position, closure.Position = 0, 1
	got := OpenWindows([]Rule{shift, closure}, loc, day(t, "2026-12-14"), day(t, "2026-12-21"))
	if len(got) != 0 {
		t.Fatalf("closure lower in the list: want no window, got %v", got)
	}

	shift.Position, closure.Position = 1, 0
	got = OpenWindows([]Rule{closure, shift}, loc, day(t, "2026-12-14"), day(t, "2026-12-21"))
	want := []Interval{w(t, "2026-12-16", "17:00", "20:00")}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("shift lower in the list: got %v, want %v", got, want)
	}
}

func TestOpenWindows_LowerPriorityNumberWins(t *testing.T) {
	loc := skopje(t)
	shift := wednesdayShift()
	closure := Rule{Type: DateRange, FromDate: "2026-12-16", ToDate: "2026-12-16", Priority: 5, Available: false}
	for _, pos := range [][2]int{{0, 1}, {1, 0}} {
		shift.Position, closure.Position = pos[0], pos[1]
		got := OpenWindows([]Rule{shift, closure}, loc, day(t, "2026-12-14"), day(t, "2026-12-21"))
		if len(got) != 0 {
			t.Fatalf("positions %v: want no window, got %v", pos, got)
		}
	}
}

func TestOpenWindows_MonthsWrap(t *testing.T) {
	loc := skopje(t)
	rules := []Rule{{Type: Months, FromMonth: 11, ToMonth: 2, Priority: 10, Available: true}}
	got := OpenWindows(rules, loc, day(t, "2026-12-01"), day(t, "2027-03-31"))
	noon := func(s string) time.Time { return day(t, s).Add(12 * time.Hour) }
	if !openAt(got, noon("2026-12-31")) || !openAt(got, noon("2027-01-15")) {
		t.Fatalf("want open on 2026-12-31 and 2027-01-15, got %v", got)
	}
	if openAt(got, noon("2027-03-01")) {
		t.Fatalf("want closed on 2027-03-01, got %v", got)
	}
	want := []Interval{{Start: day(t, "2026-12-01").UTC(), End: day(t, "2027-03-01").UTC()}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestOpenWindows_WeeksISO(t *testing.T) {
	loc := skopje(t)
	rules := []Rule{{Type: Weeks, FromWeek: 53, ToWeek: 53, Priority: 10, Available: true}}
	got := OpenWindows(rules, loc, day(t, "2026-12-20"), day(t, "2027-01-10"))
	noon := func(s string) time.Time { return day(t, s).Add(12 * time.Hour) }
	if !openAt(got, noon("2027-01-02")) {
		t.Fatalf("want open on 2027-01-02, got %v", got)
	}
	if openAt(got, noon("2027-01-04")) {
		t.Fatalf("want closed on 2027-01-04, got %v", got)
	}
	want := []Interval{{Start: day(t, "2026-12-28").UTC(), End: day(t, "2027-01-04").UTC()}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestOpenWindows_WeekdaysWrap(t *testing.T) {
	loc := skopje(t)
	rules := []Rule{{Type: Weekdays, FromWeekday: 6, ToWeekday: 1, Priority: 10, Available: true}}
	// 2026-12-19 is a Saturday.
	got := OpenWindows(rules, loc, day(t, "2026-12-16"), day(t, "2026-12-24"))
	noon := func(s string) time.Time { return day(t, s).Add(12 * time.Hour) }
	for _, d := range []string{"2026-12-19", "2026-12-20", "2026-12-21"} {
		if !openAt(got, noon(d)) {
			t.Fatalf("want open on %s, got %v", d, got)
		}
	}
	for _, d := range []string{"2026-12-18", "2026-12-22"} {
		if openAt(got, noon(d)) {
			t.Fatalf("want closed on %s, got %v", d, got)
		}
	}
}

func TestOpenWindows_DateTimeRangeAcrossMidnight(t *testing.T) {
	loc := skopje(t)
	rules := []Rule{{Type: DateTimeRange, FromDateTime: "2026-12-16T22:00", ToDateTime: "2026-12-17T02:00", Priority: 10, Available: true}}
	got := OpenWindows(rules, loc, day(t, "2026-12-14"), day(t, "2026-12-21"))
	want := []Interval{{
		Start: time.Date(2026, 12, 16, 21, 0, 0, 0, time.UTC),
		End:   time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC),
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestOpenWindows_MergesAdjacent(t *testing.T) {
	loc := skopje(t)
	rules := []Rule{
		{Position: 0, Type: TimeDateRange, FromDate: "2026-12-16", ToDate: "2026-12-16", FromTime: "09:00", ToTime: "12:00", Priority: 10, Available: true},
		{Position: 1, Type: TimeDateRange, FromDate: "2026-12-16", ToDate: "2026-12-16", FromTime: "12:00", ToTime: "15:00", Priority: 10, Available: true},
	}
	got := OpenWindows(rules, loc, day(t, "2026-12-14"), day(t, "2026-12-21"))
	want := []Interval{w(t, "2026-12-16", "09:00", "15:00")}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestOpenWindows_ClipsToRange(t *testing.T) {
	loc := skopje(t)
	rules := []Rule{{Type: TimeAllWeek, FromTime: "09:00", ToTime: "17:00", Priority: 10, Available: true}}
	from := day(t, "2026-12-16").Add(10 * time.Hour)
	to := day(t, "2026-12-17").Add(11 * time.Hour)
	got := OpenWindows(rules, loc, from, to)
	want := []Interval{
		{Start: from.UTC(), End: w(t, "2026-12-16", "09:00", "17:00").End},
		{Start: w(t, "2026-12-17", "09:00", "17:00").Start, End: to.UTC()},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestOpenWindows_DSTDayLength(t *testing.T) {
	loc := skopje(t)
	rules := []Rule{{Type: TimeAllWeek, FromTime: "00:00", ToTime: "24:00", Priority: 10, Available: true}}
	for _, c := range []struct {
		day  string
		want time.Duration
	}{{"2027-03-28", 23 * time.Hour}, {"2027-10-31", 25 * time.Hour}} {
		start := day(t, c.day)
		end := time.Date(start.Year(), start.Month(), start.Day()+1, 0, 0, 0, 0, loc)
		got := OpenWindows(rules, loc, start, end)
		if len(got) != 1 || got[0].End.Sub(got[0].Start) != c.want {
			t.Fatalf("%s: got %v, want one window of %v", c.day, got, c.want)
		}
	}
}

func TestOpenWindows_SkipsNonexistentWallTime(t *testing.T) {
	loc := skopje(t)
	// 02:00-03:00 local does not exist on 2027-03-28 in Skopje.
	rules := []Rule{{Type: TimeDateRange, FromDate: "2027-03-28", ToDate: "2027-03-28", FromTime: "02:00", ToTime: "02:30", Priority: 10, Available: true}}
	got := OpenWindows(rules, loc, day(t, "2027-03-27"), day(t, "2027-03-30"))
	if len(got) != 0 {
		t.Fatalf("want no window for a nonexistent wall time, got %v", got)
	}
	rules[0].ToTime = "04:00"
	got = OpenWindows(rules, loc, day(t, "2027-03-27"), day(t, "2027-03-30"))
	want := []Interval{{Start: time.Date(2027, 3, 28, 1, 0, 0, 0, time.UTC), End: time.Date(2027, 3, 28, 2, 0, 0, 0, time.UTC)}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
