package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"folio/internal/actor"
	"folio/internal/commerce"
)

// addBookingTools registers the booking tools. They stay listed when
// commerce is off (each call then fails with commerce_disabled), so the tool
// list doesn't depend on the deployment.
func addBookingTools(s *mcp.Server, d Deps, scopes actor.ScopeSet) {
	addTool(s, scopes, actor.Booking, &mcp.Tool{
		Name:        "list_calendars",
		Description: "List the booking calendars (each one person's or resource's schedule): id, name, IANA time zone and upcoming appointment count.",
		Annotations: readOnly,
	}, func(ctx context.Context, in struct{}) (calendarsOut, error) { return listCalendars(ctx, d) })

	addTool(s, scopes, actor.Booking, &mcp.Tool{
		Name: "create_calendar",
		Description: "Create a booking calendar. Then open time with set_rules, add a staff profile for it (create_staff), and link it from a bookable product's booking.calendars. " +
			"Calendars can't be deleted with tools, but undo_change removes one the set created while nothing uses it. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in createCalendarIn) (calendarResult, error) {
		return createCalendar(ctx, d, in)
	})

	addTool(s, scopes, actor.Booking, &mcp.Tool{
		Name:        "update_calendar",
		Description: "Rename a calendar or change its time zone. flagged_appointments lists booked appointments a zone change left outside open time; tell the developer about them. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in updateCalendarIn) (calendarResult, error) {
		return updateCalendar(ctx, d, in)
	})

	addTool(s, scopes, actor.Booking, &mcp.Tool{
		Name:        "get_rules",
		Description: "A calendar's availability rules, in order (the shape set_rules takes).",
		Annotations: readOnly,
	}, func(ctx context.Context, in calendarIDIn) (rulesOut, error) { return getRules(ctx, d, in) })

	addTool(s, scopes, actor.Booking, &mcp.Tool{
		Name: "set_rules",
		Description: "Replace a calendar's availability rules with the list you send. Everything starts closed; at each moment the covering rule with the lowest priority (default 10) wins, a later rule winning a tie, and its available flag opens or closes the time. " +
			"Each rule is {type, title?, available, priority?, …fields of its type}, wall times in the calendar's zone: " +
			"weekday_time {weekday 1=Mon..7=Sun, from_time, to_time \"HH:MM\" (to_time may be \"24:00\")}; time_all_week {from_time, to_time}; time_date_range {from_date, to_date \"YYYY-MM-DD\", from_time, to_time}; " +
			"date_range {from_date, to_date}; datetime_range {from_datetime, to_datetime \"YYYY-MM-DDTHH:MM\"}; weekdays {from_weekday, to_weekday}; weeks {from_week, to_week, ISO 1-53}; months {from_month, to_month, 1-12}. " +
			"Example: Mon-Fri 09:00-17:00 is five weekday_time rules with available true. flagged_appointments lists booked appointments now outside open time. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in setRulesIn) (rulesOut, error) { return setRules(ctx, d, in) })

	addTool(s, scopes, actor.Booking, &mcp.Tool{
		Name:        "get_booking_settings",
		Description: "The shop-wide booking settings (hold minutes, unpaid limit, minimum notice, how far ahead buyers can book, display time zone, …).",
		Annotations: readOnly,
	}, func(ctx context.Context, in struct{}) (bookingSettingsOut, error) { return getBookingSettings(ctx, d) })

	addTool(s, scopes, actor.Booking, &mcp.Tool{
		Name:        "set_booking_settings",
		Description: "Change booking settings: patch holds only the keys to change (get_booking_settings lists them); unknown keys are refused. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in setBookingSettingsIn) (bookingSettingsOut, error) {
		return setBookingSettings(ctx, d, in)
	})
}

type calendarsOut struct {
	Calendars []commerce.Calendar `json:"calendars"`
}

func listCalendars(ctx context.Context, d Deps) (calendarsOut, error) {
	cals, err := d.Core.ListCalendars(ctx)
	if err != nil {
		return calendarsOut{}, err
	}
	if cals == nil {
		cals = []commerce.Calendar{}
	}
	return calendarsOut{Calendars: cals}, nil
}

type calendarResult struct {
	WriteMeta
	Calendar            commerce.Calendar `json:"calendar"`
	FlaggedAppointments []int64           `json:"flagged_appointments,omitempty"`
}

type createCalendarIn struct {
	ChangeArg
	Name     string `json:"name" jsonschema:"Usually the person's name, e.g. Dr. Ana Petrova"`
	TimeZone string `json:"time_zone" jsonschema:"IANA time zone of the rules' wall times, e.g. Europe/Skopje"`
}

func createCalendar(ctx context.Context, d Deps, in createCalendarIn) (calendarResult, error) {
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "create_calendar")
	if err != nil {
		return calendarResult{}, err
	}
	defer done()
	cal, res, err := d.Core.CreateCalendar(ctx, in.Name, in.TimeZone)
	if err != nil {
		return calendarResult{}, err
	}
	return calendarResult{WriteMeta: writeMeta(res), Calendar: cal}, nil
}

type updateCalendarIn struct {
	ChangeArg
	CalendarID int64  `json:"calendar_id"`
	Name       string `json:"name"`
	TimeZone   string `json:"time_zone" jsonschema:"IANA time zone, e.g. Europe/Skopje"`
}

func updateCalendar(ctx context.Context, d Deps, in updateCalendarIn) (calendarResult, error) {
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "update_calendar")
	if err != nil {
		return calendarResult{}, err
	}
	defer done()
	cal, flagged, res, err := d.Core.UpdateCalendar(ctx, in.CalendarID, in.Name, in.TimeZone)
	if err != nil {
		return calendarResult{}, err
	}
	return calendarResult{WriteMeta: writeMeta(res), Calendar: cal, FlaggedAppointments: flagged}, nil
}

type calendarIDIn struct {
	CalendarID int64 `json:"calendar_id" jsonschema:"The calendar id (list_calendars)"`
}

type rulesOut struct {
	WriteMeta
	CalendarID          int64   `json:"calendar_id"`
	Rules               []any   `json:"rules"`
	FlaggedAppointments []int64 `json:"flagged_appointments,omitempty"`
}

func getRules(ctx context.Context, d Deps, in calendarIDIn) (rulesOut, error) {
	rules, err := d.Core.GetRules(ctx, in.CalendarID)
	if err != nil {
		return rulesOut{}, err
	}
	return rulesOut{CalendarID: in.CalendarID, Rules: jsonList(rules)}, nil
}

type setRulesIn struct {
	ChangeArg
	CalendarID int64            `json:"calendar_id"`
	Rules      []map[string]any `json:"rules" jsonschema:"The whole rule list, in order; [] closes the calendar"`
}

func setRules(ctx context.Context, d Deps, in setRulesIn) (rulesOut, error) {
	rules := in.Rules
	if rules == nil {
		rules = []map[string]any{}
	}
	body, err := encodeInput(rules, "rules")
	if err != nil {
		return rulesOut{}, err
	}
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "set_rules")
	if err != nil {
		return rulesOut{}, err
	}
	defer done()
	saved, flagged, res, err := d.Core.SetRules(ctx, in.CalendarID, body)
	if err != nil {
		return rulesOut{}, err
	}
	return rulesOut{WriteMeta: writeMeta(res), CalendarID: in.CalendarID, Rules: jsonList(saved), FlaggedAppointments: flagged}, nil
}

type bookingSettingsOut struct {
	WriteMeta
	Settings map[string]any `json:"settings"`
}

func getBookingSettings(ctx context.Context, d Deps) (bookingSettingsOut, error) {
	v, err := d.Core.GetBookingSettings(ctx)
	if err != nil {
		return bookingSettingsOut{}, err
	}
	return bookingSettingsOut{Settings: jsonObject(v)}, nil
}

type setBookingSettingsIn struct {
	ChangeArg
	Patch map[string]any `json:"patch" jsonschema:"Only the keys to change, e.g. {\"min_notice_minutes\": 120, \"max_advance_days\": 60}"`
}

func setBookingSettings(ctx context.Context, d Deps, in setBookingSettingsIn) (bookingSettingsOut, error) {
	body, err := encodeInput(in.Patch, "patch")
	if err != nil {
		return bookingSettingsOut{}, err
	}
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "set_booking_settings")
	if err != nil {
		return bookingSettingsOut{}, err
	}
	defer done()
	v, res, err := d.Core.SetBookingSettings(ctx, body)
	if err != nil {
		return bookingSettingsOut{}, err
	}
	return bookingSettingsOut{WriteMeta: writeMeta(res), Settings: jsonObject(v)}, nil
}
