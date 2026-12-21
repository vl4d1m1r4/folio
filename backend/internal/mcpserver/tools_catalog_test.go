package mcpserver

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"folio/internal/commerce/commercetest"
	"folio/internal/services"
)

// newBookingEnv is newEnv with the commerce booking API served by a fake.
func newBookingEnv(t *testing.T) (*testEnv, *commercetest.Fake) {
	t.Helper()
	fake := commercetest.New(t, "s3cret")
	e := newEnvWith(t, 0, 0, nil, func(c *services.CoreConfig) { c.Booking = fake.Client() })
	return e, fake
}

type productRes struct {
	ChangeSetID string `json:"change_set_id"`
	Warnings    []string
	Product     struct {
		ID       float64  `json:"id"`
		Images   []string `json:"images"`
		Variants []struct {
			ID         float64 `json:"id"`
			SKU        string  `json:"sku"`
			PriceMinor float64 `json:"price_minor"`
		} `json:"variants"`
		Translations []struct {
			Title string `json:"title"`
		} `json:"translations"`
	} `json:"product"`
}

func TestCreateProductTool(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("catalog content")
	cs := e.client(tok)

	up := decode[uploadResult](t, call(t, cs, "upload_media", map[string]any{"base64": pngBase64(t), "filename": "mug.png"}))
	cat := decode[struct {
		Category struct {
			ID float64 `json:"id"`
		} `json:"category"`
	}](t, call(t, cs, "create_category", map[string]any{
		"translations": []any{map[string]any{"lang_code": "en", "slug": "mugs", "name": "Mugs"}}}))

	product := map[string]any{
		"translations": []any{map[string]any{"lang_code": "en", "slug": "mug", "title": "Mug", "description": "<p>Big</p>"}},
		"images":       []any{up.Media.URL},
		"category_ids": []any{cat.Category.ID},
		"options": []any{map[string]any{"key": "size", "names": map[string]any{"en": "Size"}, "values": []any{
			map[string]any{"key": "s", "labels": map[string]any{"en": "Small"}},
			map[string]any{"key": "l", "labels": map[string]any{"en": "Large"}},
		}}},
		"variants": []any{
			map[string]any{"sku": "MUG-S", "price_minor": 1200, "vat_rate_bp": 1800, "enabled": true, "value_keys": []any{"s"}},
			map[string]any{"sku": "MUG-L", "price_minor": 1500, "vat_rate_bp": 1800, "enabled": true, "value_keys": []any{"l"}},
		},
		"published_at": "now",
	}
	created := decode[productRes](t, call(t, cs, "create_product", map[string]any{"product": product}))
	p := created.Product
	if p.ID == 0 || len(p.Variants) != 2 || p.Variants[0].ID == 0 || p.Variants[1].ID == 0 {
		t.Fatalf("create_product = %+v", created)
	}
	if !strings.HasPrefix(created.ChangeSetID, "cs_") {
		t.Fatalf("change_set_id = %q", created.ChangeSetID)
	}
	if want := strings.TrimPrefix(up.Media.URL, "/uploads/"); len(p.Images) != 1 || p.Images[0] != want {
		t.Fatalf("images = %v, want [%s]", p.Images, want)
	}

	// update_product takes get_product's output back, with a change.
	got := decode[map[string]any](t, call(t, cs, "get_product", map[string]any{"product_id": p.ID}))
	full := got["product"].(map[string]any)
	full["variants"].([]any)[0].(map[string]any)["price_minor"] = 1300
	upd := decode[productRes](t, call(t, cs, "update_product", map[string]any{"product_id": p.ID, "base_version": got["version"], "product": full}))
	if len(upd.Product.Variants) != 2 || upd.Product.Variants[0].ID != p.Variants[0].ID || upd.Product.Variants[0].PriceMinor != 1300 {
		t.Fatalf("update_product = %+v", upd)
	}

	list := decode[struct {
		Total int `json:"total"`
	}](t, call(t, cs, "list_products", map[string]any{"category_id": cat.Category.ID}))
	if list.Total != 1 {
		t.Fatalf("list_products total = %d", list.Total)
	}
	decode[map[string]any](t, call(t, cs, "delete_product", map[string]any{"product_id": p.ID}))
	if res := call(t, cs, "get_product", map[string]any{"product_id": p.ID}); !res.IsError {
		t.Fatal("product still there")
	}
}

func TestProductValidationMessage(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("catalog")
	cs := e.client(tok)
	res := call(t, cs, "create_product", map[string]any{"product": map[string]any{
		"translations": []any{map[string]any{"lang_code": "en", "slug": "mug", "title": ""}},
		"variants":     []any{map[string]any{"sku": "MUG", "price_minor": 100, "enabled": true}},
	}})
	if !res.IsError || !strings.Contains(resultText(res), `translation "en" requires slug and title`) {
		t.Fatalf("missing title: %v %s", res.IsError, resultText(res))
	}
	// A failed write leaves no change set behind.
	if sets, total, _ := e.repo.ListChangeSets(context.Background(), "", 10, 0); total != 0 {
		t.Fatalf("change sets left: %+v", sets)
	}
	res = call(t, cs, "create_product", map[string]any{"product": map[string]any{
		"translations": []any{map[string]any{"lang_code": "en", "slug": "mug", "title": "Mug"}},
		"images":       []any{"https://cdn.example.com/x.jpg"},
		"variants":     []any{map[string]any{"sku": "MUG", "price_minor": 100, "enabled": true}},
	}})
	if !res.IsError || !strings.Contains(resultText(res), "upload_media") || !strings.Contains(resultText(res), "product.images[0]") {
		t.Fatalf("foreign image: %v %s", res.IsError, resultText(res))
	}
}

func TestCategoryTools(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("catalog")
	cs := e.client(tok)
	type catRes struct {
		Category struct {
			ID   float64 `json:"id"`
			Sort float64 `json:"sort"`
		} `json:"category"`
	}
	a := decode[catRes](t, call(t, cs, "create_category", map[string]any{
		"translations": []any{map[string]any{"lang_code": "en", "slug": "a", "name": "A"}}}))
	b := decode[catRes](t, call(t, cs, "create_category", map[string]any{
		"translations": []any{map[string]any{"lang_code": "en", "slug": "b", "name": "B"}}}))
	upd := decode[catRes](t, call(t, cs, "update_category", map[string]any{"category_id": a.Category.ID,
		"translations": []any{map[string]any{"lang_code": "en", "slug": "a2", "name": "A2"}}}))
	if upd.Category.Sort != a.Category.Sort {
		t.Fatalf("sort changed: %v → %v", a.Category.Sort, upd.Category.Sort)
	}
	re := decode[struct {
		Categories []struct {
			ID float64 `json:"id"`
		} `json:"categories"`
	}](t, call(t, cs, "reorder_categories", map[string]any{"ids": []any{b.Category.ID, a.Category.ID}}))
	if len(re.Categories) != 2 || re.Categories[0].ID != b.Category.ID {
		t.Fatalf("reorder = %+v", re)
	}
	decode[map[string]any](t, call(t, cs, "delete_category", map[string]any{"category_id": a.Category.ID}))
	if res := call(t, cs, "delete_category", map[string]any{"category_id": a.Category.ID}); !res.IsError ||
		!strings.Contains(resultText(res), "not found") {
		t.Fatalf("second delete: %s", resultText(res))
	}
}

type calendarRes struct {
	ChangeSetID string `json:"change_set_id"`
	Calendar    struct {
		ID       float64 `json:"id"`
		Name     string  `json:"name"`
		TimeZone string  `json:"time_zone"`
	} `json:"calendar"`
}

type rulesRes struct {
	Rules []map[string]any `json:"rules"`
}

func TestCalendarFlow(t *testing.T) {
	e, _ := newBookingEnv(t)
	tok, _ := e.pat("booking")
	cs := e.client(tok)

	cal := decode[calendarRes](t, call(t, cs, "create_calendar", map[string]any{"name": "Ana", "time_zone": "Europe/Skopje"}))
	if cal.Calendar.ID == 0 || !strings.HasPrefix(cal.ChangeSetID, "cs_") {
		t.Fatalf("create_calendar = %+v", cal)
	}
	rule := map[string]any{"type": "weekday_time", "weekday": 1, "from_time": "09:00", "to_time": "17:00", "available": true}
	set := decode[rulesRes](t, call(t, cs, "set_rules", map[string]any{"calendar_id": cal.Calendar.ID, "rules": []any{rule}}))
	if len(set.Rules) != 1 || set.Rules[0]["from_time"] != "09:00" {
		t.Fatalf("set_rules = %+v", set)
	}
	got := decode[rulesRes](t, call(t, cs, "get_rules", map[string]any{"calendar_id": cal.Calendar.ID}))
	if len(got.Rules) != 1 || got.Rules[0]["type"] != "weekday_time" || got.Rules[0]["weekday"] != float64(1) {
		t.Fatalf("get_rules = %+v", got)
	}

	upd := decode[calendarRes](t, call(t, cs, "update_calendar", map[string]any{"calendar_id": cal.Calendar.ID,
		"name": "Ana P.", "time_zone": "Europe/Belgrade"}))
	if upd.Calendar.Name != "Ana P." || upd.Calendar.TimeZone != "Europe/Belgrade" {
		t.Fatalf("update_calendar = %+v", upd)
	}
	list := decode[struct {
		Calendars []map[string]any `json:"calendars"`
	}](t, call(t, cs, "list_calendars", map[string]any{}))
	if len(list.Calendars) != 1 {
		t.Fatalf("list_calendars = %+v", list)
	}

	st := decode[struct {
		Settings map[string]any `json:"settings"`
	}](t, call(t, cs, "set_booking_settings", map[string]any{"patch": map[string]any{"min_notice_minutes": 120}}))
	if st.Settings["min_notice_minutes"] != float64(120) || st.Settings["max_advance_days"] != float64(90) {
		t.Fatalf("set_booking_settings = %+v", st.Settings)
	}
	if res := call(t, cs, "set_booking_settings", map[string]any{"patch": map[string]any{"nope": 1}}); !res.IsError ||
		!strings.Contains(resultText(res), "unknown booking setting") {
		t.Fatalf("unknown key: %s", resultText(res))
	}
}

func TestBookingToolsWhenCommerceOff(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("booking")
	cs := e.client(tok)
	names := toolNames(t, cs)
	for _, n := range []string{"list_calendars", "create_calendar", "update_calendar", "get_rules", "set_rules",
		"get_booking_settings", "set_booking_settings"} {
		if !names[n] {
			t.Fatalf("%s not listed with commerce off", n)
		}
	}
	if names["delete_calendar"] || names["list_products"] {
		t.Fatal("unexpected tool listed")
	}
	for name, args := range map[string]any{
		"list_calendars":  map[string]any{},
		"create_calendar": map[string]any{"name": "Ana", "time_zone": "Europe/Skopje"},
		"set_rules":       map[string]any{"calendar_id": 1, "rules": []any{}},
	} {
		res := call(t, cs, name, args)
		if !res.IsError || resultText(res) != services.ErrBookingDisabled.Message {
			t.Fatalf("%s: %v %s", name, res.IsError, resultText(res))
		}
	}
	if _, total, _ := e.repo.ListChangeSets(context.Background(), "", 10, 0); total != 0 {
		t.Fatalf("%d change sets left behind", total)
	}
}

func TestStaffWithCalendarUndo(t *testing.T) {
	e, fake := newBookingEnv(t)
	tok, _ := e.pat("catalog booking")
	cs := e.client(tok)

	begun := decode[beginOut](t, call(t, cs, "begin_change", map[string]any{"label": "Add Ana"}))
	cal := decode[calendarRes](t, call(t, cs, "create_calendar", map[string]any{
		"change_set_id": begun.ChangeSetID, "name": "Ana", "time_zone": "Europe/Skopje"}))
	staff := decode[struct {
		ChangeSetID string `json:"change_set_id"`
		Staff       struct {
			ID         float64 `json:"id"`
			CalendarID float64 `json:"calendar_id"`
		} `json:"staff"`
	}](t, call(t, cs, "create_staff", map[string]any{"change_set_id": begun.ChangeSetID, "calendar_id": cal.Calendar.ID,
		"active": true, "translations": []any{map[string]any{"lang_code": "en", "name": "Ana"}}}))
	if staff.ChangeSetID != begun.ChangeSetID || staff.Staff.CalendarID != cal.Calendar.ID {
		t.Fatalf("create_staff = %+v", staff)
	}
	upd := decode[struct {
		Staff struct {
			Active bool `json:"active"`
		} `json:"staff"`
	}](t, call(t, cs, "update_staff", map[string]any{"change_set_id": begun.ChangeSetID, "staff_id": staff.Staff.ID,
		"calendar_id": cal.Calendar.ID, "active": false, "translations": []any{map[string]any{"lang_code": "en", "name": "Ana"}}}))
	if upd.Staff.Active {
		t.Fatal("update_staff kept active")
	}
	decode[endOut](t, call(t, cs, "end_change", map[string]any{"change_set_id": begun.ChangeSetID}))

	u := decode[undoOut](t, call(t, cs, "undo_change", map[string]any{"change_set_id": begun.ChangeSetID}))
	staffAt, calAt := -1, -1
	for i, r := range u.Restored {
		switch {
		case strings.HasPrefix(r, "staff:"):
			staffAt = i
		case strings.HasPrefix(r, "calendar:"):
			calAt = i
		}
	}
	if staffAt < 0 || calAt < 0 || staffAt > calAt {
		t.Fatalf("restored = %v, want staff before calendar", u.Restored)
	}
	if list := decode[staffListOut](t, call(t, cs, "list_staff", map[string]any{})); len(list.Staff) != 0 {
		t.Fatalf("staff left: %+v", list.Staff)
	}
	deleted := false
	for _, c := range fake.Calls() {
		if c.Method == http.MethodDelete && strings.HasPrefix(c.Path, "/internal/admin/booking/calendars/") {
			deleted = true
		}
	}
	if !deleted {
		t.Fatal("calendar not deleted in commerce")
	}
	if list := decode[calendarsOut](t, call(t, cs, "list_calendars", map[string]any{})); len(list.Calendars) != 0 {
		t.Fatalf("calendars left: %+v", list.Calendars)
	}
}
