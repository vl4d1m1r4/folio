package services

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"folio/internal/models"
)

func TestBuildCatalogProduct_TitlesAndFallback(t *testing.T) {
	past := time.Now().Add(-time.Hour)
	sale := int64(900)
	p := models.Product{
		ID:          12,
		PublishedAt: &past,
		Translations: []models.ProductTranslation{
			{LangCode: "en", Title: "Tee"}, {LangCode: "mk", Title: "Маица"},
		},
		Options: []models.ProductOption{{Key: "size", Values: []models.ProductOptionValue{
			{Key: "s", Labels: map[string]string{"en": "S", "mk": "С"}},
			{Key: "m", Labels: map[string]string{"en": "M"}}, // mk missing
		}}},
		Variants: []models.ProductVariant{
			{ID: 40, SKU: "TEE-M", PriceMinor: 1000, SalePriceMinor: &sale, VATRateBP: 1800, Enabled: true, ValueKeys: []string{"m"}},
		},
	}
	got := buildCatalogProduct(p, []string{"en", "mk"}, "en", nil)
	if got.ProductID != 12 || len(got.Variants) != 1 {
		t.Fatalf("got %+v", got)
	}
	v := got.Variants[0]
	if v.Titles["en"] != "Tee — M" || v.Titles["mk"] != "Маица — M" {
		t.Errorf("titles = %v", v.Titles)
	}
	wantPub := past.UTC().Format(time.RFC3339)
	if v.VariantID != 40 || v.SKU != "TEE-M" || v.PriceMinor != 1000 || v.SalePriceMinor == nil ||
		*v.SalePriceMinor != 900 || v.VATRateBP != 1800 || !v.Enabled || v.PublishedAt == nil || *v.PublishedAt != wantPub {
		t.Errorf("variant = %+v", v)
	}

	// Title falls back to the default language; two options join with " / ".
	p.Translations = p.Translations[:1]
	p.Options = append(p.Options, models.ProductOption{Key: "colour", Values: []models.ProductOptionValue{
		{Key: "red", Labels: map[string]string{"en": "Red", "mk": "Црвена"}},
	}})
	p.Variants[0].ValueKeys = []string{"red", "s"} // stored order differs from option order
	got = buildCatalogProduct(p, []string{"en", "mk"}, "en", nil)
	if got.Variants[0].Titles["mk"] != "Tee — С / Црвена" || got.Variants[0].Titles["en"] != "Tee — S / Red" {
		t.Errorf("titles = %v", got.Variants[0].Titles)
	}

	// Simple product: no suffix. A future publish time is sent as is (commerce
	// compares it at read time), in UTC; a draft sends null.
	future := time.Date(2027, 3, 1, 10, 0, 0, 0, time.FixedZone("CET", 3600))
	p.Options, p.Variants[0].ValueKeys, p.PublishedAt = nil, nil, &future
	got = buildCatalogProduct(p, []string{"en"}, "en", nil)
	if pa := got.Variants[0].PublishedAt; got.Variants[0].Titles["en"] != "Tee" || pa == nil || *pa != "2027-03-01T09:00:00Z" {
		t.Errorf("simple future = %+v", got.Variants[0])
	}
	p.PublishedAt = nil
	if buildCatalogProduct(p, []string{"en"}, "en", nil).Variants[0].PublishedAt != nil {
		t.Error("draft has published_at")
	}
}

// bookingVector is the Task 5 catalog vector, pinned byte-for-byte in
// commerce/internal/store/catalog_booking_test.go and internal/commerce.
const bookingVector = `{"product_id":7,"variants":[{"variant_id":70,"sku":"S30","titles":{"mk":"Кратко советување"},"price_minor":120000,"sale_price_minor":null,"vat_rate_bp":1800,"enabled":true,"published_at":"2026-11-01T00:00:00Z"}],"booking":{"duration_min":30,"interval_min":30,"buffer_after_min":0,"choose_person":true,"calendars":[{"calendar_id":1,"fee_minor":30000,"active":true},{"calendar_id":2,"fee_minor":0,"active":true}]}}`

func TestBuildCatalogProduct_Booking(t *testing.T) {
	pub := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	p := models.Product{
		ID: 7, PublishedAt: &pub,
		Translations: []models.ProductTranslation{{LangCode: "mk", Title: "Кратко советување"}},
		Variants:     []models.ProductVariant{{ID: 70, SKU: "S30", PriceMinor: 120000, VATRateBP: 1800, Enabled: true}},
		Booking: &models.ProductBooking{DurationMin: 30, IntervalMin: 30, ChoosePerson: false,
			Calendars: []models.ProductCalendar{{CalendarID: 1, FeeMinor: 30000}, {CalendarID: 2, FeeMinor: 0}}},
	}
	staff := map[int64]models.Staff{1: {ID: 11, CalendarID: 1, Active: true}, 2: {ID: 12, CalendarID: 2, Active: true}}

	// choose_person is stored false, but two calendars force it on.
	out, err := json.Marshal(buildCatalogProduct(p, []string{"mk"}, "mk", staff))
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != bookingVector {
		t.Fatalf("payload\n got %s\nwant %s", out, bookingVector)
	}

	staff[2] = models.Staff{ID: 12, CalendarID: 2, Active: false}
	got := buildCatalogProduct(p, []string{"mk"}, "mk", staff).Booking
	if got == nil || !got.Calendars[0].Active || got.Calendars[1].Active {
		t.Fatalf("inactive B: %+v", got)
	}

	// One calendar without a staff profile: active, stored flag kept.
	p.Booking.Calendars = p.Booking.Calendars[:1]
	got = buildCatalogProduct(p, []string{"mk"}, "mk", map[int64]models.Staff{}).Booking
	if got.ChoosePerson || len(got.Calendars) != 1 || !got.Calendars[0].Active {
		t.Fatalf("single: %+v", got)
	}
	p.Booking.ChoosePerson = true
	if got = buildCatalogProduct(p, []string{"mk"}, "mk", staff).Booking; !got.ChoosePerson {
		t.Fatalf("stored choose_person lost: %+v", got)
	}

	// An ordinary product omits booking.
	p.Booking = nil
	out, _ = json.Marshal(buildCatalogProduct(p, []string{"mk"}, "mk", staff))
	if strings.Contains(string(out), "booking") {
		t.Fatalf("ordinary product: %s", out)
	}
}

// A person-step product never offers a calendar that has no staff profile;
// a single calendar without the person step stays active.
func TestBuildCatalogProduct_PersonStepNeedsProfile(t *testing.T) {
	pub := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	p := models.Product{
		ID: 7, PublishedAt: &pub,
		Translations: []models.ProductTranslation{{LangCode: "mk", Title: "Т"}},
		Variants:     []models.ProductVariant{{ID: 70, SKU: "S", PriceMinor: 1, VATRateBP: 1800, Enabled: true}},
		Booking: &models.ProductBooking{DurationMin: 30, IntervalMin: 30,
			Calendars: []models.ProductCalendar{{CalendarID: 1}, {CalendarID: 2}}},
	}
	staff := map[int64]models.Staff{1: {ID: 11, CalendarID: 1, Active: true}}
	got := buildCatalogProduct(p, []string{"mk"}, "mk", staff).Booking
	if !got.Calendars[0].Active || got.Calendars[1].Active {
		t.Fatalf("two calendars: %+v", got.Calendars)
	}

	p.Booking.Calendars = p.Booking.Calendars[1:]
	p.Booking.ChoosePerson = true
	if got = buildCatalogProduct(p, []string{"mk"}, "mk", staff).Booking; got.Calendars[0].Active {
		t.Fatalf("choose_person without profile: %+v", got.Calendars)
	}
	p.Booking.ChoosePerson = false
	if got = buildCatalogProduct(p, []string{"mk"}, "mk", staff).Booking; !got.Calendars[0].Active {
		t.Fatalf("single without profile: %+v", got.Calendars)
	}
}
