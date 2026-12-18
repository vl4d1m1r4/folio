package booking

import "testing"

func TestValidateRule(t *testing.T) {
	cases := []struct {
		name string
		r    Rule
		want string
	}{
		{"date_range ok", Rule{Type: DateRange, Priority: 10, FromDate: "2026-12-16", ToDate: "2026-12-16"}, ""},
		{"datetime_range ok", Rule{Type: DateTimeRange, Priority: 10, FromDateTime: "2026-12-16T22:00", ToDateTime: "2026-12-17T02:00"}, ""},
		{"months ok", Rule{Type: Months, Priority: 10, FromMonth: 3, ToMonth: 5}, ""},
		{"months wrap ok", Rule{Type: Months, Priority: 10, FromMonth: 11, ToMonth: 2}, ""},
		{"weeks ok", Rule{Type: Weeks, Priority: 10, FromWeek: 1, ToWeek: 53}, ""},
		{"weeks wrap ok", Rule{Type: Weeks, Priority: 10, FromWeek: 50, ToWeek: 3}, ""},
		{"weekdays ok", Rule{Type: Weekdays, Priority: 10, FromWeekday: 1, ToWeekday: 5}, ""},
		{"weekdays wrap ok", Rule{Type: Weekdays, Priority: 10, FromWeekday: 6, ToWeekday: 1}, ""},
		{"time_all_week ok", Rule{Type: TimeAllWeek, Priority: 10, FromTime: "09:00", ToTime: "17:00"}, ""},
		{"time_all_week to 24:00 ok", Rule{Type: TimeAllWeek, Priority: 0, FromTime: "00:00", ToTime: "24:00"}, ""},
		{"time_date_range ok", Rule{Type: TimeDateRange, Priority: 10, FromDate: "2026-12-01", ToDate: "2026-12-31", FromTime: "09:00", ToTime: "12:00"}, ""},
		{"weekday_time ok", Rule{Type: WeekdayTime, Priority: 10, Weekday: 3, FromTime: "17:00", ToTime: "20:00"}, ""},

		{"unknown type", Rule{Type: "fortnight", Priority: 10}, "type"},
		{"negative priority", Rule{Type: TimeAllWeek, Priority: -1, FromTime: "09:00", ToTime: "17:00"}, "priority"},
		{"from_time 25:00", Rule{Type: TimeAllWeek, Priority: 10, FromTime: "25:00", ToTime: "17:00"}, "from_time"},
		{"from_time 24:00", Rule{Type: TimeAllWeek, Priority: 10, FromTime: "24:00", ToTime: "24:00"}, "from_time"},
		{"to_time 24:30", Rule{Type: TimeAllWeek, Priority: 10, FromTime: "09:00", ToTime: "24:30"}, "to_time"},
		{"weekday_time to<=from", Rule{Type: WeekdayTime, Priority: 10, Weekday: 3, FromTime: "17:00", ToTime: "17:00"}, "to_time"},
		{"date_range to before from", Rule{Type: DateRange, Priority: 10, FromDate: "2026-12-16", ToDate: "2026-12-15"}, "to_date"},
		{"date_range bad from", Rule{Type: DateRange, Priority: 10, FromDate: "2026-13-01", ToDate: "2026-12-15"}, "from_date"},
		{"from_month 13", Rule{Type: Months, Priority: 10, FromMonth: 13, ToMonth: 2}, "from_month"},
		{"to_week 54", Rule{Type: Weeks, Priority: 10, FromWeek: 1, ToWeek: 54}, "to_week"},
		{"from_weekday 0", Rule{Type: Weekdays, Priority: 10, FromWeekday: 0, ToWeekday: 3}, "from_weekday"},
		{"weekday 0", Rule{Type: WeekdayTime, Priority: 10, Weekday: 0, FromTime: "17:00", ToTime: "20:00"}, "weekday"},
		{"to_datetime <= from_datetime", Rule{Type: DateTimeRange, Priority: 10, FromDateTime: "2026-12-16T22:00", ToDateTime: "2026-12-16T22:00"}, "to_datetime"},
		{"from_datetime one-digit hour", Rule{Type: DateTimeRange, Priority: 10, FromDateTime: "2026-12-16T9:00", ToDateTime: "2026-12-16T11:00"}, "from_datetime"},
		{"to_datetime one-digit hour", Rule{Type: DateTimeRange, Priority: 10, FromDateTime: "2026-12-16T08:00", ToDateTime: "2026-12-16T9:00"}, "to_datetime"},
		{"from_date one-digit month", Rule{Type: DateRange, Priority: 10, FromDate: "2026-1-05", ToDate: "2026-12-15"}, "from_date"},
		{"time_date_range bad to_date", Rule{Type: TimeDateRange, Priority: 10, FromDate: "2026-12-10", ToDate: "2026-12-01", FromTime: "09:00", ToTime: "12:00"}, "to_date"},
	}
	for _, c := range cases {
		if got := ValidateRule(c.r); got != c.want {
			t.Errorf("%s: ValidateRule = %q, want %q", c.name, got, c.want)
		}
	}
}
