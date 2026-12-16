package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"folio/internal/config"
	"folio/internal/models"
)

// bookableBody is a valid bookable product: one variant, no options, two
// calendars (1 with a 30000 fee, 2 without).
func bookableBody() models.Product {
	return models.Product{
		Translations: []models.ProductTranslation{{LangCode: "en", Slug: "session", Title: "Session"}},
		Variants:     []models.ProductVariant{{SKU: "S30", PriceMinor: 120000, VATRateBP: 1800, Enabled: true}},
		Booking: &models.ProductBooking{DurationMin: 30, IntervalMin: 30,
			Calendars: []models.ProductCalendar{{CalendarID: 1, FeeMinor: 30000}, {CalendarID: 2, FeeMinor: 0}}},
	}
}

func TestValidateProduct_Booking(t *testing.T) {
	cases := []struct {
		name string
		mut  func(p *models.Product)
		want string
	}{
		{"duration 0", func(p *models.Product) { p.Booking.DurationMin = 0 }, "booking.duration_min"},
		{"duration > 1440", func(p *models.Product) { p.Booking.DurationMin = 1441 }, "booking.duration_min"},
		{"interval < 5", func(p *models.Product) { p.Booking.IntervalMin = 4 }, "booking.interval_min"},
		{"buffer > 240", func(p *models.Product) { p.Booking.BufferAfterMin = 241 }, "booking.buffer_after_min"},
		{"buffer negative", func(p *models.Product) { p.Booking.BufferAfterMin = -1 }, "booking.buffer_after_min"},
		{"no calendars", func(p *models.Product) { p.Booking.Calendars = nil }, "booking.calendars"},
		{"duplicate calendar", func(p *models.Product) { p.Booking.Calendars[1].CalendarID = 1 }, "booking.calendars"},
		{"calendar id 0", func(p *models.Product) { p.Booking.Calendars[1].CalendarID = 0 }, "booking.calendars"},
		{"negative fee", func(p *models.Product) { p.Booking.Calendars[0].FeeMinor = -1 }, "booking.fee_minor"},
		{"options", func(p *models.Product) {
			p.Options = []models.ProductOption{{Key: "len", Values: []models.ProductOptionValue{{Key: "a"}}}}
			p.Variants[0].ValueKeys = []string{"a"}
		}, "booking.variants"},
		{"two variants", func(p *models.Product) {
			p.Variants = append(p.Variants, models.ProductVariant{SKU: "S60", PriceMinor: 1, Enabled: true})
		}, "booking.variants"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := bookableBody()
			tc.mut(&p)
			err := validateProduct(p)
			if err == nil || !strings.HasPrefix(err.Error(), tc.want) {
				t.Fatalf("err = %v, want prefix %q", err, tc.want)
			}
		})
	}
	if err := validateProduct(bookableBody()); err != nil {
		t.Fatalf("valid bookable product: %v", err)
	}
}

func TestUpdateProduct_BookingPersonStepNeedsStaff(t *testing.T) {
	h, repo := newProductsTestHandler(t)
	ctx := context.Background()
	if _, err := repo.CreateStaff(ctx, staffBody(1, true)); err != nil {
		t.Fatal(err)
	}

	// Two calendars, calendar 2 has no staff profile.
	rec := call(t, h.CreateProduct, http.MethodPost, "/admin/products", bookableBody(), nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(errMsg(t, rec), "calendar 2") {
		t.Fatalf("create two calendars: %d %s", rec.Code, rec.Body)
	}

	// One calendar without a profile and no person step is fine.
	single := bookableBody()
	single.Booking.Calendars = single.Booking.Calendars[1:]
	created := createProduct(t, h, single)

	// choose_person on a single profile-less calendar is refused on update.
	created.Booking.ChoosePerson = true
	rec = putProduct(t, h, created)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(errMsg(t, rec), "calendar 2") {
		t.Fatalf("update choose_person: %d %s", rec.Code, rec.Body)
	}

	// With a profile for calendar 2 the two-calendar product saves.
	if _, err := repo.CreateStaff(ctx, staffBody(2, false)); err != nil {
		t.Fatal(err)
	}
	both := bookableBody()
	both.ID = created.ID
	both.UpdatedAt = created.UpdatedAt
	both.Translations = created.Translations
	both.Variants[0].ID = created.Variants[0].ID
	if rec := putProduct(t, h, both); rec.Code != http.StatusOK {
		t.Fatalf("update with staff: %d %s", rec.Code, rec.Body)
	}
}

func TestPublicProduct_BookingPeopleAndFromPrice(t *testing.T) {
	h, repo := newProductsTestHandler(t)
	h.cfg = &config.Config{Languages: []config.Language{{Code: "mk", Default: true}, {Code: "en"}}}
	ctx := context.Background()
	if err := repo.SetSetting(ctx, "shop", `{"catalog_enabled":true}`); err != nil {
		t.Fatal(err)
	}
	a := models.Staff{CalendarID: 1, Active: true, Image: "a.webp", Translations: []models.StaffTranslation{
		{LangCode: "mk", Name: "Терапевт А", Description: "Опис"}, {LangCode: "en", Name: "Therapist A", Description: "About A"}}}
	b := models.Staff{CalendarID: 2, Active: true, Translations: []models.StaffTranslation{
		{LangCode: "mk", Name: "Терапевт Б"}}} // no en: falls back to mk, the default
	aID, err := repo.CreateStaff(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	bID, err := repo.CreateStaff(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	p := bookableBody()
	p.PublishedAt = &past
	created := createProduct(t, h, p)

	get := func() models.PublicProduct {
		t.Helper()
		rec := call(t, h.PublicGetProduct, http.MethodGet, "/products/session?lang=en", nil, map[string]string{"slug": "session"})
		if rec.Code != http.StatusOK {
			t.Fatalf("get: %d %s", rec.Code, rec.Body)
		}
		var out models.PublicProduct
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	got := get()
	if got.Booking == nil || got.Booking.DurationMin != 30 || !got.Booking.ChoosePerson || got.Booking.CalendarID != 0 {
		t.Fatalf("booking = %+v", got.Booking)
	}
	people := got.Booking.People
	if len(people) != 2 ||
		people[0] != (models.PublicBookingPerson{CalendarID: 1, StaffID: aID, Name: "Therapist A", Description: "About A",
			Image: people[0].Image, FeeMinor: 30000}) || people[0].Image == nil || people[0].Image.Src != "a.webp" ||
		people[1] != (models.PublicBookingPerson{CalendarID: 2, StaffID: bID, Name: "Терапевт Б", FeeMinor: 0}) {
		t.Fatalf("people = %+v", people)
	}
	if got.PriceMinMinor != 120000 || got.PriceMaxMinor != 150000 {
		t.Errorf("prices = %d..%d, want 120000..150000", got.PriceMinMinor, got.PriceMaxMinor)
	}

	// The list endpoint carries the same booking.
	rec := call(t, h.PublicListProducts, http.MethodGet, "/products?lang=en", nil, nil)
	var list models.PaginatedPublicProducts
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Items) != 1 || list.Items[0].Booking == nil || len(list.Items[0].Booking.People) != 2 ||
		list.Items[0].PriceMaxMinor != 150000 {
		t.Fatalf("list = %s", rec.Body)
	}

	// With A inactive, A is absent and both prices are the base price.
	a.ID, a.Active = aID, false
	if err := repo.UpdateStaff(ctx, a); err != nil {
		t.Fatal(err)
	}
	got = get()
	if len(got.Booking.People) != 1 || got.Booking.People[0].CalendarID != 2 {
		t.Fatalf("people = %+v", got.Booking.People)
	}
	if got.PriceMinMinor != 120000 || got.PriceMaxMinor != 120000 {
		t.Errorf("prices = %d..%d, want 120000..120000", got.PriceMinMinor, got.PriceMaxMinor)
	}

	// A single calendar without the person step names the calendar.
	single := created
	single.UpdatedAt = got.UpdatedAt
	single.Booking = &models.ProductBooking{DurationMin: 30, IntervalMin: 30,
		Calendars: []models.ProductCalendar{{CalendarID: 2, FeeMinor: 5000}}}
	if rec := putProduct(t, h, single); rec.Code != http.StatusOK {
		t.Fatalf("single: %d %s", rec.Code, rec.Body)
	}
	got = get()
	if got.Booking.ChoosePerson || got.Booking.CalendarID != 2 || got.PriceMinMinor != 125000 || got.PriceMaxMinor != 125000 {
		t.Fatalf("single = %+v, prices %d..%d", got.Booking, got.PriceMinMinor, got.PriceMaxMinor)
	}

	// An ordinary product has booking null and its plain prices.
	plain := validProduct()
	plain.PublishedAt = &past
	createProduct(t, h, plain)
	raw := call(t, h.PublicGetProduct, http.MethodGet, "/products/tee?lang=en", nil, map[string]string{"slug": "tee"}).Body.String()
	if !strings.Contains(raw, `"booking":null`) || !strings.Contains(raw, `"price_max_minor":1000`) {
		t.Fatalf("plain = %s", raw)
	}
}

func TestPublicStaff_FallsBackToConfigDefaultLanguage(t *testing.T) {
	h, repo := newProductsTestHandler(t)
	h.cfg = &config.Config{Languages: []config.Language{{Code: "mk", Default: true}, {Code: "en"}}}
	ctx := context.Background()
	// The stored languages setting names en as default; the public product
	// endpoints use the config default (mk), and so must staff.
	if err := repo.SetSetting(ctx, "languages", `[{"code":"en","default":true},{"code":"mk"}]`); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetSetting(ctx, "shop", `{"catalog_enabled":true}`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateStaff(ctx, models.Staff{CalendarID: 1, Active: true, Translations: []models.StaffTranslation{
		{LangCode: "mk", Name: "Ана"}, {LangCode: "en", Name: "Ana"}}}); err != nil {
		t.Fatal(err)
	}
	rec := call(t, h.PublicListStaff, http.MethodGet, "/staff?lang=de", nil, nil)
	var items []models.PublicStaff
	_ = json.Unmarshal(rec.Body.Bytes(), &items)
	if len(items) != 1 || items[0].Name != "Ана" {
		t.Fatalf("items = %s", rec.Body)
	}
}
