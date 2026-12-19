package services

import (
	"strings"
	"testing"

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
