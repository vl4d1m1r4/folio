package booking

import (
	"testing"
	"time"
)

var testDayparts = Dayparts{AfternoonFrom: 720, EveningFrom: 1020}

func TestGroup_Dayparts(t *testing.T) {
	loc := skopje(t)
	starts := []time.Time{
		at(t, "2026-12-16", "11:30"),
		at(t, "2026-12-16", "12:00"),
		at(t, "2026-12-16", "13:30"),
		at(t, "2026-12-16", "16:30"),
		at(t, "2026-12-16", "17:00"),
	}
	days := Group(starts, svc30, loc, testDayparts)
	if len(days) != 1 || days[0].Date != "2026-12-16" {
		t.Fatalf("days = %+v", days)
	}
	slots := days[0].Slots
	want := []string{"morning", "afternoon", "afternoon", "afternoon", "evening"}
	if len(slots) != len(want) {
		t.Fatalf("got %d slots, want %d", len(slots), len(want))
	}
	for i, s := range slots {
		if s.Daypart != want[i] {
			t.Errorf("slot %s daypart = %s, want %s", s.LocalStart, s.Daypart, want[i])
		}
	}
	s := slots[2]
	if s.LocalStart != "13:30" || s.LocalEnd != "14:00" || s.Offset != "+01:00" {
		t.Fatalf("slot = %+v", s)
	}
	if !s.Start.Equal(at(t, "2026-12-16", "13:30")) || !s.End.Equal(at(t, "2026-12-16", "14:00")) {
		t.Fatalf("slot instants = %v..%v", s.Start, s.End)
	}
	if s.Start.Location() != time.UTC || s.End.Location() != time.UTC {
		t.Fatalf("slot instants not UTC: %v..%v", s.Start, s.End)
	}
}

func TestGroup_DisplayZoneAcrossMidnight(t *testing.T) {
	start := at(t, "2026-12-16", "00:30")
	if !start.Equal(time.Date(2026, 12, 15, 23, 30, 0, 0, time.UTC)) {
		t.Fatalf("fixture start = %v", start)
	}
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		loc                  *time.Location
		date, local, daypart string
	}{
		{ny, "2026-12-15", "18:30", "evening"},
		{skopje(t), "2026-12-16", "00:30", "morning"},
	}
	for _, c := range cases {
		days := Group([]time.Time{start}, svc30, c.loc, testDayparts)
		if len(days) != 1 || len(days[0].Slots) != 1 {
			t.Fatalf("%s: days = %+v", c.loc, days)
		}
		d, s := days[0], days[0].Slots[0]
		if d.Date != c.date || s.LocalStart != c.local || s.Daypart != c.daypart {
			t.Errorf("%s: got %s %s %s, want %s %s %s", c.loc, d.Date, s.LocalStart, s.Daypart, c.date, c.local, c.daypart)
		}
	}
}

func TestGroup_RepeatedHourDistinct(t *testing.T) {
	starts := []time.Time{
		time.Date(2027, 10, 31, 0, 0, 0, 0, time.UTC),
		time.Date(2027, 10, 31, 1, 0, 0, 0, time.UTC),
	}
	days := Group(starts, svc30, skopje(t), testDayparts)
	if len(days) != 1 || len(days[0].Slots) != 2 {
		t.Fatalf("days = %+v", days)
	}
	a, b := days[0].Slots[0], days[0].Slots[1]
	if a.LocalStart != "02:00" || b.LocalStart != "02:00" {
		t.Fatalf("local starts = %s, %s", a.LocalStart, b.LocalStart)
	}
	if a.Offset != "+02:00" || b.Offset != "+01:00" {
		t.Fatalf("offsets = %s, %s", a.Offset, b.Offset)
	}
	if a.Start.Equal(b.Start) {
		t.Fatal("slots share an instant")
	}
}

func TestGroup_SplitsDaysInOrder(t *testing.T) {
	starts := []time.Time{
		at(t, "2026-12-16", "17:00"),
		at(t, "2026-12-17", "09:00"),
		at(t, "2026-12-17", "09:30"),
	}
	days := Group(starts, svc30, skopje(t), testDayparts)
	if len(days) != 2 || days[0].Date != "2026-12-16" || days[1].Date != "2026-12-17" ||
		len(days[0].Slots) != 1 || len(days[1].Slots) != 2 {
		t.Fatalf("days = %+v", days)
	}
	if Group(nil, svc30, skopje(t), testDayparts) == nil {
		t.Fatal("Group(nil) should be an empty, non-nil slice")
	}
}
