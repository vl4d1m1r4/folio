package booking

import (
	"reflect"
	"testing"
	"time"
)

var testClock = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

var (
	svc30 = Service{Duration: 30 * time.Minute, Interval: 30 * time.Minute}
	svc50 = Service{Duration: 50 * time.Minute, Interval: 30 * time.Minute}
)

func wednesdayWindows(t *testing.T, extra ...Rule) []Interval {
	t.Helper()
	rules := append([]Rule{wednesdayShift()}, extra...)
	for i := range rules {
		rules[i].Position = i
	}
	return OpenWindows(rules, skopje(t), day(t, "2026-12-14"), day(t, "2026-12-21"))
}

// at returns the UTC instant of a Skopje wall time.
func at(t *testing.T, dayStr, hm string) time.Time {
	t.Helper()
	d := day(t, dayStr)
	c, err := time.Parse("15:04", hm)
	if err != nil {
		t.Fatal(err)
	}
	return time.Date(d.Year(), d.Month(), d.Day(), c.Hour(), c.Minute(), 0, 0, skopje(t)).UTC()
}

// localTimes formats starts as Skopje "15:04" wall times.
func localTimes(t *testing.T, starts []time.Time) []string {
	t.Helper()
	out := []string{}
	for _, s := range starts {
		out = append(out, s.In(skopje(t)).Format("15:04"))
	}
	return out
}

func wantTimes(t *testing.T, got []time.Time, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if g := localTimes(t, got); !reflect.DeepEqual(g, want) {
		t.Fatalf("got %v, want %v", g, want)
	}
}

func TestStarts_WednesdayExample(t *testing.T) {
	ws := wednesdayWindows(t)
	p := Policy{Now: testClock}
	got := Starts(ws, svc30, nil, p)
	wantTimes(t, got, "17:00", "17:30", "18:00", "18:30", "19:00", "19:30")
	for _, s := range got {
		if s.Location() != time.UTC {
			t.Fatalf("start %v not in UTC", s)
		}
	}
	wantTimes(t, Starts(ws, svc50, nil, p), "17:00", "17:30", "18:00", "18:30", "19:00")
}

func TestStarts_BookingKeepsGrid(t *testing.T) {
	busy := []Interval{{at(t, "2026-12-16", "17:30"), at(t, "2026-12-16", "18:20")}}
	got := Starts(wednesdayWindows(t), svc30, busy, Policy{Now: testClock})
	wantTimes(t, got, "17:00", "18:30", "19:00", "19:30")
}

func TestStarts_TouchingEndsAllowed(t *testing.T) {
	busy := []Interval{{at(t, "2026-12-16", "17:30"), at(t, "2026-12-16", "18:00")}}
	got := Starts(wednesdayWindows(t), svc30, busy, Policy{Now: testClock})
	wantTimes(t, got, "17:00", "18:00", "18:30", "19:00", "19:30")
}

func TestStarts_BufferAfter(t *testing.T) {
	svc := svc30
	svc.BufferAfter = 10 * time.Minute
	busy := []Interval{{at(t, "2026-12-16", "18:00"), at(t, "2026-12-16", "18:30")}}
	got := Starts(wednesdayWindows(t), svc, busy, Policy{Now: testClock})
	wantTimes(t, got, "17:00", "18:30", "19:00", "19:30")
}

func TestStarts_ClosedDate(t *testing.T) {
	closure := Rule{Type: DateRange, FromDate: "2026-12-16", ToDate: "2026-12-16", Priority: 5, Available: false}
	got := Starts(wednesdayWindows(t, closure), svc30, nil, Policy{Now: testClock})
	wantTimes(t, got)
}

func TestStarts_PastAndMinNotice(t *testing.T) {
	p := Policy{Now: time.Date(2026, 12, 16, 16, 40, 0, 0, time.UTC), MinNotice: 30 * time.Minute}
	got := Starts(wednesdayWindows(t), svc30, nil, p)
	wantTimes(t, got, "18:30", "19:00", "19:30")
}

func TestStarts_MaxAdvance(t *testing.T) {
	p := Policy{Now: testClock, MaxAdvance: 10 * 24 * time.Hour}
	got := Starts(wednesdayWindows(t), svc30, nil, p)
	wantTimes(t, got)
}

func allNight() []Rule {
	return []Rule{{Type: TimeAllWeek, FromTime: "00:00", ToTime: "06:00", Priority: 10, Available: true}}
}

func TestStarts_SpringForward(t *testing.T) {
	ws := OpenWindows(allNight(), skopje(t), day(t, "2027-03-28"), day(t, "2027-03-29"))
	p := Policy{Now: time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)}
	got := Starts(ws, svc30, nil, p)
	wantTimes(t, got, "00:00", "00:30", "01:00", "01:30", "03:00", "03:30", "04:00", "04:30", "05:00", "05:30")
}

func TestStarts_FallBack(t *testing.T) {
	ws := OpenWindows(allNight(), skopje(t), day(t, "2027-10-31"), day(t, "2027-11-01"))
	p := Policy{Now: time.Date(2027, 10, 1, 0, 0, 0, 0, time.UTC)}
	got := Starts(ws, svc30, nil, p)
	wantTimes(t, got, "00:00", "00:30", "01:00", "01:30", "02:00", "02:30", "02:00", "02:30",
		"03:00", "03:30", "04:00", "04:30", "05:00", "05:30")
	var twos []time.Time
	for _, s := range got {
		if s.In(skopje(t)).Format("15:04") == "02:00" {
			twos = append(twos, s)
		}
	}
	want := []time.Time{
		time.Date(2027, 10, 31, 0, 0, 0, 0, time.UTC),
		time.Date(2027, 10, 31, 1, 0, 0, 0, time.UTC),
	}
	if !reflect.DeepEqual(twos, want) {
		t.Fatalf("02:00 instants: got %v, want %v", twos, want)
	}
}

func TestStarts_ZeroInterval(t *testing.T) {
	svc := Service{Duration: 30 * time.Minute}
	if got := Starts(wednesdayWindows(t), svc, nil, Policy{Now: testClock}); len(got) != 0 {
		t.Fatalf("zero interval: want no starts, got %v", got)
	}
}

func TestFits(t *testing.T) {
	ws := wednesdayWindows(t)
	cases := []struct {
		hm   string
		want bool
	}{
		{"19:00", true},
		{"19:30", false}, // 19:30 + 50 min runs past 20:00
		{"17:10", false}, // off grid
		{"17:00", true},
		{"16:30", false}, // before the window
	}
	for _, c := range cases {
		if got := Fits(ws, svc50, at(t, "2026-12-16", c.hm)); got != c.want {
			t.Errorf("Fits 50-min at %s = %v, want %v", c.hm, got, c.want)
		}
	}
}
