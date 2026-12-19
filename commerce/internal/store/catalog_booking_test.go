package store_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"folio-commerce/internal/store"
)

const bookingVector = `{"product_id":7,"variants":[{"variant_id":70,"sku":"S30","titles":{"mk":"Кратко советување"},"price_minor":120000,"sale_price_minor":null,"vat_rate_bp":1800,"enabled":true,"published_at":"2026-11-01T00:00:00Z"}],"booking":{"duration_min":30,"interval_min":30,"buffer_after_min":0,"choose_person":true,"calendars":[{"calendar_id":1,"fee_minor":30000,"active":true},{"calendar_id":2,"fee_minor":0,"active":true}]}}`

func vectorProduct(t *testing.T) store.CatalogProduct {
	t.Helper()
	var p store.CatalogProduct
	if err := json.Unmarshal([]byte(bookingVector), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCatalogBooking_VectorRoundTrip(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	p := vectorProduct(t)
	out, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != bookingVector {
		t.Fatalf("marshal differs:\n%s", out)
	}
	if err := st.PutProduct(ctx, p); err != nil {
		t.Fatal(err)
	}
	b, err := st.ProductBooking(ctx, 7)
	if err != nil || b == nil {
		t.Fatalf("booking = %v, %v", b, err)
	}
	if b.ProductID != 7 || !reflect.DeepEqual(b.CatalogBooking, *p.Booking) {
		t.Fatalf("got %+v", b)
	}
	if l, ok := b.CalendarLink(2); !ok || l.FeeMinor != 0 {
		t.Fatalf("link 2 = %+v %v", l, ok)
	}
	if _, ok := b.CalendarLink(9); ok {
		t.Fatal("unlinked calendar found")
	}
}

func TestCatalogBooking_InactiveCalendarHasNoLink(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	p := vectorProduct(t)
	p.Booking.Calendars[1].Active = false
	if err := st.PutProduct(ctx, p); err != nil {
		t.Fatal(err)
	}
	b, _ := st.ProductBooking(ctx, 7)
	if _, ok := b.CalendarLink(2); ok {
		t.Fatal("inactive calendar linked")
	}
	if len(b.Calendars) != 2 || b.Calendars[1].Active {
		t.Fatalf("calendars = %+v", b.Calendars)
	}
}

func TestCatalogBooking_RemovedWhenAbsent(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	p := vectorProduct(t)
	if err := st.PutProduct(ctx, p); err != nil {
		t.Fatal(err)
	}
	p.Booking = nil
	if err := st.PutProduct(ctx, p); err != nil {
		t.Fatal(err)
	}
	if b, err := st.ProductBooking(ctx, 7); err != nil || b != nil {
		t.Fatalf("booking = %v, %v", b, err)
	}
}

func TestCatalogBooking_PutCatalogReplacesAll(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	if err := st.PutProduct(ctx, vectorProduct(t)); err != nil {
		t.Fatal(err)
	}
	other := vectorProduct(t)
	other.ProductID = 8
	other.Variants[0].VariantID = 80
	if err := st.PutCatalog(ctx, "MKD", []store.CatalogProduct{other}); err != nil {
		t.Fatal(err)
	}
	if b, _ := st.ProductBooking(ctx, 7); b != nil {
		t.Fatal("product 7 booking survived")
	}
	if b, _ := st.ProductBooking(ctx, 8); b == nil || len(b.Calendars) != 2 {
		t.Fatalf("product 8 booking = %+v", b)
	}
}

func TestCatalogBooking_DeleteProduct(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	if err := st.PutProduct(ctx, vectorProduct(t)); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteProduct(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if b, _ := st.ProductBooking(ctx, 7); b != nil {
		t.Fatal("booking survived delete")
	}
}
