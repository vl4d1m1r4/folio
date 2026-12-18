package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"testing"
	"time"

	"folio-commerce/internal/store"
)

var clock = time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

// seedShop puts variant 40 (120000, 18 %) and 41 (sale 50000, 5 %) in the
// catalog and sets the MK zone to 15000, free over freeOver (nil: never).
func seedShop(t *testing.T, st *store.Store, freeOver *int64) {
	t.Helper()
	ctx := context.Background()
	sale := int64(50000)
	err := st.PutProduct(ctx, store.CatalogProduct{ProductID: 12, Variants: []store.CatalogVariant{
		{VariantID: 40, SKU: "TEE-M", Titles: map[string]string{"en": "Tee — M", "mk": "Маица — M"},
			PriceMinor: 120000, VATRateBP: 1800, Enabled: true, PublishedAt: strp("2026-01-01T00:00:00Z")},
		{VariantID: 41, SKU: "TEE-L", Titles: map[string]string{"en": "Tee — L"},
			PriceMinor: 80000, SalePriceMinor: &sale, VATRateBP: 500, Enabled: true, PublishedAt: strp("2026-01-01T00:00:00Z")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`UPDATE shipping_zones SET rate_minor = 15000, free_over_minor = ?`, freeOver); err != nil {
		t.Fatal(err)
	}
}

func newCart(t *testing.T, st *store.Store, lines map[int64]int) int64 {
	t.Helper()
	ctx := context.Background()
	var id int64
	for vid, qty := range lines {
		var err error
		if id == 0 {
			id, _, err = st.AddToNewCart(ctx, vid, qty, clock)
		} else {
			err = st.AddToCart(ctx, id, vid, qty, clock)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func input(total int64) store.CheckoutInput {
	return store.CheckoutInput{
		Lang:    "mk",
		Buyer:   store.Buyer{Name: "Ana", Email: "ana@example.com", Phone: "+38970000000"},
		Address: store.Address{Line1: "Ul. 1", City: "Skopje", PostalCode: "1000", Country: "MK"},
		Note:    "ring twice", PaymentMethod: "cod", ExpectedTotalMinor: total, Now: clock,
	}
}

func TestPlaceOrder_SnapshotAndOutbox(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	seedShop(t, st, nil)
	if _, err := st.SetStock(ctx, 40, true, 5); err != nil {
		t.Fatal(err)
	}
	cart := newCart(t, st, map[int64]int{40: 3, 41: 2})
	// 360000 + 100000 + 15000 shipping.
	o, err := st.PlaceOrder(ctx, cart, input(475000))
	if err != nil {
		t.Fatal(err)
	}
	if o.Number != 1001 || o.Status != store.StatusAwaitingFulfillment || o.Lang != "mk" || o.Currency != "MKD" ||
		o.PaymentMethod != "cod" || o.CreatedAt != "2026-12-08T12:00:00Z" || o.PaidAt != nil || o.ShippingZone != "North Macedonia" {
		t.Fatalf("order = %+v", o)
	}
	if !regexp.MustCompile(`^[A-Za-z0-9_-]{32}$`).MatchString(o.Token) {
		t.Fatalf("token %q", o.Token)
	}
	// Line VAT: 54915 (18 % of 360000) + 4762 (5 % of 100000); shipping 2288.
	if o.Subtotal != 460000 || o.Shipping != 15000 || o.ShippingVAT != 2288 || o.VATTotal != 54915+4762+2288 || o.Total != 475000 {
		t.Fatalf("totals = %+v", o)
	}
	if len(o.Lines) != 2 {
		t.Fatalf("lines = %+v", o.Lines)
	}
	byVariant := map[int64]store.OrderLine{}
	for _, l := range o.Lines {
		byVariant[l.VariantID] = l
	}
	if l := byVariant[40]; l.Title != "Маица — M" || l.SKU != "TEE-M" || l.ProductID != 12 || l.Qty != 3 ||
		l.UnitPriceMinor != 120000 || l.LineTotalMinor != 360000 || l.VATRateBP != 1800 || l.VATMinor != 54915 {
		t.Fatalf("line 40 = %+v", l)
	}
	if l := byVariant[41]; l.Title != "Tee — L" || l.UnitPriceMinor != 50000 || l.VATMinor != 4762 {
		t.Fatalf("line 41 = %+v", l)
	}

	var reserved, items, events int
	st.DB.QueryRow(`SELECT reserved FROM stock WHERE variant_id = 40`).Scan(&reserved)
	st.DB.QueryRow(`SELECT COUNT(*) FROM cart_items WHERE cart_id = ?`, cart).Scan(&items)
	st.DB.QueryRow(`SELECT COUNT(*) FROM order_events WHERE order_id = ? AND from_status IS NULL AND to_status = 'awaiting_fulfillment'`, o.ID).Scan(&events)
	if reserved != 3 || items != 0 || events != 1 {
		t.Fatalf("reserved %d, items %d, events %d", reserved, items, events)
	}
	var n int
	st.DB.QueryRow(`SELECT COUNT(*) FROM stock WHERE variant_id = 41`).Scan(&n)
	if n != 0 {
		t.Fatal("untracked variant got a stock row")
	}

	var id, typ, payload, createdAt, next string
	if err := st.DB.QueryRow(`SELECT id, type, payload, created_at, next_attempt_at FROM outbox`).
		Scan(&id, &typ, &payload, &createdAt, &next); err != nil {
		t.Fatal(err)
	}
	var p struct {
		ID        string      `json:"id"`
		Type      string      `json:"type"`
		CreatedAt string      `json:"created_at"`
		Order     store.Order `json:"order"`
	}
	if err := json.Unmarshal([]byte(payload), &p); err != nil {
		t.Fatal(err)
	}
	uuidRe := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	if typ != "order.created" || p.Type != typ || p.ID != id || !uuidRe.MatchString(id) ||
		p.CreatedAt != "2026-12-08T12:00:00Z" || createdAt != p.CreatedAt || next != createdAt {
		t.Fatalf("outbox row %s %s %s %s", id, typ, createdAt, payload)
	}
	if p.Order.ID != o.ID || p.Order.Buyer.Email != "ana@example.com" || p.Order.Address.City != "Skopje" ||
		p.Order.Note != "ring twice" || len(p.Order.Lines) != 2 || p.Order.Total != 475000 {
		t.Fatalf("payload order = %+v", p.Order)
	}
	var raw map[string]map[string]any
	json.Unmarshal([]byte(payload), &raw)
	for _, k := range []string{"id", "number", "token", "status", "lang", "currency", "payment_method", "created_at",
		"lines", "subtotal_minor", "shipping_minor", "vat_total_minor", "total_minor", "buyer", "address", "note",
		"shipping_zone", "shipping_vat_minor", "internal_note", "paid_at"} {
		if _, ok := raw["order"][k]; !ok {
			t.Errorf("payload order lacks %q", k)
		}
	}

	got, err := st.OrderByToken(ctx, o.Token)
	if err != nil || got.ID != o.ID || len(got.Lines) != 2 {
		t.Fatalf("by token = %+v, %v", got, err)
	}
	if _, err := st.OrderByToken(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown token: %v", err)
	}

	// The next order takes the next number.
	cart2 := newCart(t, st, map[int64]int{41: 1})
	o2, err := st.PlaceOrder(ctx, cart2, input(65000))
	if err != nil || o2.Number != 1002 {
		t.Fatalf("second order = %+v, %v", o2, err)
	}
}

func TestPlaceOrder_FailureLeavesNothing(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	seedShop(t, st, nil)
	st.SetStock(ctx, 40, true, 5)
	cart := newCart(t, st, map[int64]int{40: 3})
	if _, err := st.PlaceOrder(ctx, cart, input(1)); !errors.Is(err, store.ErrCartChanged) {
		t.Fatalf("err = %v", err)
	}
	st.SetStock(ctx, 40, true, 2)
	_, err := st.PlaceOrder(ctx, cart, input(375000))
	var ins *store.InsufficientStockError
	if !errors.As(err, &ins) || ins.VariantID != 40 || ins.Available != 2 {
		t.Fatalf("err = %v", err)
	}
	var orders, outbox, reserved, items int
	var next string
	st.DB.QueryRow(`SELECT COUNT(*) FROM orders`).Scan(&orders)
	st.DB.QueryRow(`SELECT COUNT(*) FROM outbox`).Scan(&outbox)
	st.DB.QueryRow(`SELECT reserved FROM stock WHERE variant_id = 40`).Scan(&reserved)
	st.DB.QueryRow(`SELECT COUNT(*) FROM cart_items`).Scan(&items)
	st.DB.QueryRow(`SELECT value FROM settings WHERE key = 'next_order_number'`).Scan(&next)
	if orders != 0 || outbox != 0 || reserved != 0 || items != 1 || next != "1001" {
		t.Fatalf("orders %d outbox %d reserved %d items %d next %s", orders, outbox, reserved, items, next)
	}
}

func TestComputeTotals(t *testing.T) {
	free := int64(300000)
	lines := []store.OrderLine{{LineTotalMinor: 360000, VATMinor: 54915}}
	got := store.ComputeTotals(lines, store.Zone{RateMinor: 15000, FreeOverMinor: &free}, 1800)
	if got != (store.Totals{Subtotal: 360000, Shipping: 0, ShippingVAT: 0, VATTotal: 54915, Total: 360000}) {
		t.Fatalf("free over = %+v", got)
	}
	got = store.ComputeTotals(lines, store.Zone{RateMinor: 15000}, 1800)
	if got != (store.Totals{Subtotal: 360000, Shipping: 15000, ShippingVAT: 2288, VATTotal: 57203, Total: 375000}) {
		t.Fatalf("no free over = %+v", got)
	}
	// The threshold is inclusive.
	free = 360000
	if got := store.ComputeTotals(lines, store.Zone{RateMinor: 15000, FreeOverMinor: &free}, 1800); got.Shipping != 0 {
		t.Fatalf("at threshold = %+v", got)
	}
}

func TestZoneFor_FirstBySortThenID(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	st.DB.Exec(`INSERT INTO shipping_zones (name, countries, rate_minor, sort) VALUES ('Balkans', 'AL, MK,RS', 30000, 0)`)
	st.DB.Exec(`INSERT INTO shipping_zones (name, countries, rate_minor, sort) VALUES ('Early', 'RS', 1, -1)`)
	zones, err := st.Zones(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(zones) != 3 || zones[0].Name != "Early" || zones[1].Name != "North Macedonia" {
		t.Fatalf("zones = %+v", zones)
	}
	if z, ok := store.ZoneFor(zones, "MK"); !ok || z.Name != "North Macedonia" {
		t.Fatalf("MK -> %+v", z)
	}
	if z, ok := store.ZoneFor(zones, "AL"); !ok || z.Name != "Balkans" || len(z.Countries) != 3 || z.Countries[1] != "MK" {
		t.Fatalf("AL -> %+v", z)
	}
	if z, ok := store.ZoneFor(zones, "RS"); !ok || z.Name != "Early" {
		t.Fatalf("RS -> %+v", z)
	}
	if _, ok := store.ZoneFor(zones, "DE"); ok {
		t.Fatal("DE has a zone")
	}
}

func TestSettings_Defaults(t *testing.T) {
	st := newStore(t)
	s, err := st.Settings(context.Background())
	if err != nil || s != (store.ShopSettings{Currency: "MKD", ShippingVATRateBP: 1800, CODEnabled: true}) {
		t.Fatalf("settings = %+v, %v", s, err)
	}
	if m := s.PaymentMethods(); len(m) != 1 || m[0] != "cod" {
		t.Fatalf("methods = %v", m)
	}
	st.DB.Exec(`UPDATE settings SET value = 'false' WHERE key = 'cod_enabled'`)
	s, _ = st.Settings(context.Background())
	if m := s.PaymentMethods(); len(m) != 0 || m == nil {
		t.Fatalf("methods = %#v", m)
	}
}

func TestPlaceOrder_BadOrderNumberSetting(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	seedShop(t, st, nil)
	cart := newCart(t, st, map[int64]int{40: 1})
	st.DB.Exec(`UPDATE settings SET value = 'abc' WHERE key = 'next_order_number'`)
	if _, err := st.PlaceOrder(ctx, cart, input(135000)); err == nil {
		t.Fatal("placed an order with an unparseable next_order_number")
	}
	var orders, items int
	st.DB.QueryRow(`SELECT COUNT(*) FROM orders`).Scan(&orders)
	st.DB.QueryRow(`SELECT COUNT(*) FROM cart_items`).Scan(&items)
	if orders != 0 || items != 1 {
		t.Fatalf("orders %d items %d", orders, items)
	}
}

func TestCart_UpdatedAtUsesClock(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	seedShop(t, st, nil)
	cart := newCart(t, st, map[int64]int{40: 1})
	var at string
	st.DB.QueryRow(`SELECT updated_at FROM carts WHERE id = ?`, cart).Scan(&at)
	if at != "2026-12-08T12:00:00Z" {
		t.Fatalf("after add: %s", at)
	}
	in := input(135000)
	in.Now = clock.Add(time.Hour)
	if _, err := st.PlaceOrder(ctx, cart, in); err != nil {
		t.Fatal(err)
	}
	st.DB.QueryRow(`SELECT updated_at FROM carts WHERE id = ?`, cart).Scan(&at)
	if at != "2026-12-08T13:00:00Z" {
		t.Fatalf("after checkout: %s", at)
	}
}

// bookingInput is a bank-transfer checkout with no address at the clock now.
func bookingInput(total int64, now time.Time) store.CheckoutInput {
	in := input(total)
	in.Address = store.Address{}
	in.PaymentMethod = store.PaymentMethodBankTransfer
	in.Now = now
	return in
}

// bookingShop is a store with bank transfer enabled, the Wednesday-shift
// calendar and bookable product 1 (variant 10, 120000 + fee 30000).
func bookingShop(t *testing.T) (*store.Store, store.Calendar) {
	t.Helper()
	st := newStore(t)
	c := shiftCalendar(t, st)
	bookableProduct(t, st, 1, 30, c.ID)
	if _, err := st.UpdateSettings(context.Background(), 1800, true, true); err != nil {
		t.Fatal(err)
	}
	return st, c
}

func mustHold(t *testing.T, st *store.Store, in store.HoldInput) store.Hold {
	t.Helper()
	h, err := st.HoldSlot(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

type apptState struct {
	Status, PayBy, HoldExpires   string
	OrderID, OrderLineID, CartID int64
	BaseMinor, FeeMinor          int64
}

func apptOf(t *testing.T, st *store.Store, id int64) apptState {
	t.Helper()
	var a apptState
	if err := st.DB.QueryRow(`SELECT status, COALESCE(pay_by, ''), COALESCE(hold_expires_at, ''),
		COALESCE(order_id, 0), COALESCE(order_line_id, 0), COALESCE(cart_id, 0), base_price_minor, fee_minor
		FROM appointments WHERE id = ?`, id).Scan(&a.Status, &a.PayBy, &a.HoldExpires, &a.OrderID,
		&a.OrderLineID, &a.CartID, &a.BaseMinor, &a.FeeMinor); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestPlaceOrder_BookingOnlyNoAddress(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	h := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-booking-1"))
	now := bookingClock.Add(time.Minute)
	o, err := st.PlaceOrder(ctx, h.CartID, bookingInput(150000, now))
	if err != nil {
		t.Fatal(err)
	}
	if o.Shipping != 0 || o.ShippingVAT != 0 || o.ShippingZone != "" || o.Total != 150000 || o.NeedsShipping ||
		o.PaymentMethod != "bank_transfer" || o.Address != (store.Address{}) || o.PaymentReview {
		t.Fatalf("order = %+v", o)
	}
	if len(o.Lines) != 1 || o.Lines[0].Appointment == nil || o.Lines[0].UnitPriceMinor != 150000 {
		t.Fatalf("lines = %+v", o.Lines)
	}
	ap := o.Lines[0].Appointment
	wantPayBy := "2026-12-03T09:01:00Z"
	if ap.ID != h.AppointmentID || ap.CalendarID != c.ID || ap.Start != "2026-12-16T16:30:00Z" ||
		ap.End != "2026-12-16T17:00:00Z" || ap.CalendarTZ != "Europe/Skopje" || ap.BuyerTZ != "Europe/Skopje" ||
		ap.DurationMin != 30 || ap.BaseMinor != 120000 || ap.FeeMinor != 30000 || ap.Status != "pending" ||
		ap.PayBy == nil || *ap.PayBy != wantPayBy || ap.NeedsReview != "" {
		t.Fatalf("appointment = %+v", ap)
	}
	var lineID, lineAppt int64
	st.DB.QueryRow(`SELECT id, appointment_id FROM order_lines WHERE order_id = ?`, o.ID).Scan(&lineID, &lineAppt)
	a := apptOf(t, st, h.AppointmentID)
	if a.Status != "pending" || a.OrderID != o.ID || a.OrderLineID != lineID || lineAppt != h.AppointmentID ||
		a.PayBy != wantPayBy || a.HoldExpires != "" {
		t.Fatalf("row = %+v (line %d appt %d)", a, lineID, lineAppt)
	}
	var items int
	st.DB.QueryRow(`SELECT COUNT(*) FROM cart_items`).Scan(&items)
	if items != 0 {
		t.Fatalf("cart items = %d", items)
	}
	// The order event carries the appointment.
	var payload string
	st.DB.QueryRow(`SELECT payload FROM outbox WHERE type = 'order.created'`).Scan(&payload)
	var ev store.Event
	if err := json.Unmarshal([]byte(payload), &ev); err != nil || len(ev.Order.Lines) != 1 ||
		ev.Order.Lines[0].Appointment == nil || ev.Order.Lines[0].Appointment.ID != h.AppointmentID {
		t.Fatalf("event = %s, %v", payload, err)
	}
	// The slot stays taken once the hold would have expired.
	days, err := st.Availability(ctx, func() store.AvailabilityQuery {
		q := dayQuery(t, 1, c.ID, "2026-12-16")
		q.Now = bookingClock.Add(time.Hour)
		return q
	}())
	if err != nil {
		t.Fatal(err)
	}
	wantDay(t, days, "2026-12-16", "17:00", "18:00", "18:30", "19:00", "19:30")
}

func TestPlaceOrder_PayByCappedAtStart(t *testing.T) {
	st, c := bookingShop(t)
	now := time.Date(2026, 12, 16, 11, 30, 0, 0, time.UTC)
	in := holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-soon-0001")
	in.Now = now
	h := mustHold(t, st, in)
	o, err := st.PlaceOrder(context.Background(), h.CartID, bookingInput(150000, now))
	if err != nil {
		t.Fatal(err)
	}
	if p := o.Lines[0].Appointment.PayBy; p == nil || *p != "2026-12-16T16:30:00Z" {
		t.Fatalf("pay_by = %v", p)
	}
}

func TestPlaceOrder_CODRefusedWithBooking(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	h := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-cod-00001"))
	in := bookingInput(150000, bookingClock)
	in.PaymentMethod = store.PaymentMethodCOD
	if _, err := st.PlaceOrder(ctx, h.CartID, in); !errors.Is(err, store.ErrMethodUnavailable) {
		t.Fatalf("err = %v", err)
	}
	if a := apptOf(t, st, h.AppointmentID); a.Status != "held" || a.OrderID != 0 {
		t.Fatalf("appointment = %+v", a)
	}
	// COD still works for an ordinary cart.
	seedShop(t, st, nil)
	cart := newCart(t, st, map[int64]int{40: 1})
	if _, err := st.PlaceOrder(ctx, cart, input(135000)); err != nil {
		t.Fatal(err)
	}
}

func TestPlaceOrder_ExpiredHoldStillFree(t *testing.T) {
	st, c := bookingShop(t)
	h := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-expired-1"))
	now := bookingClock.Add(20 * time.Minute)
	o, err := st.PlaceOrder(context.Background(), h.CartID, bookingInput(150000, now))
	if err != nil {
		t.Fatal(err)
	}
	if ap := o.Lines[0].Appointment; ap == nil || ap.ID != h.AppointmentID || ap.Status != "pending" {
		t.Fatalf("appointment = %+v", ap)
	}
	var n int
	st.DB.QueryRow(`SELECT COUNT(*) FROM appointments`).Scan(&n)
	if n != 1 {
		t.Fatalf("appointments = %d", n)
	}
}

func TestPlaceOrder_ExpiredHoldTaken(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	start := skopje(t, "2026-12-16", "17:30")
	mine := mustHold(t, st, holdIn(0, 1, c.ID, start, "key-mine-0001"))
	later := bookingClock.Add(20 * time.Minute)
	other := holdIn(0, 1, c.ID, start, "key-other-001")
	other.Now = later
	mustHold(t, st, other)

	_, err := st.PlaceOrder(ctx, mine.CartID, bookingInput(150000, later.Add(time.Minute)))
	var taken *store.SlotTakenError
	if !errors.As(err, &taken) || taken.LineID != mine.LineID {
		t.Fatalf("err = %v", err)
	}
	var orders, outbox, items int
	st.DB.QueryRow(`SELECT COUNT(*) FROM orders`).Scan(&orders)
	st.DB.QueryRow(`SELECT COUNT(*) FROM outbox`).Scan(&outbox)
	st.DB.QueryRow(`SELECT COUNT(*) FROM cart_items WHERE cart_id = ?`, mine.CartID).Scan(&items)
	if orders != 0 || outbox != 0 || items != 1 {
		t.Fatalf("orders %d outbox %d items %d", orders, outbox, items)
	}
	if a := apptOf(t, st, mine.AppointmentID); a.Status != "held" || a.OrderID != 0 {
		t.Fatalf("appointment = %+v", a)
	}
}

func TestPlaceOrder_MixedCartShipsPhysical(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	free := int64(200000)
	seedShop(t, st, &free)
	h := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-mixed-001"))
	if err := st.AddToCart(ctx, h.CartID, 40, 1, bookingClock); err != nil {
		t.Fatal(err)
	}
	// Bank transfer with no address: the tee needs one.
	if _, err := st.PlaceOrder(ctx, h.CartID, bookingInput(285000, bookingClock)); !errors.Is(err, store.ErrNoShipping) {
		t.Fatalf("no address: %v", err)
	}
	in := input(285000)
	in.PaymentMethod = store.PaymentMethodBankTransfer
	in.Now = bookingClock
	// 120000 + 150000; the booking line does not count towards free shipping.
	o, err := st.PlaceOrder(ctx, h.CartID, in)
	if err != nil {
		t.Fatal(err)
	}
	if !o.NeedsShipping || o.Shipping != 15000 || o.Subtotal != 270000 || o.Total != 285000 ||
		o.ShippingZone != "North Macedonia" || o.Address.City != "Skopje" || len(o.Lines) != 2 {
		t.Fatalf("order = %+v", o)
	}
	booked := 0
	for _, l := range o.Lines {
		if l.Appointment != nil {
			booked++
		}
	}
	if booked != 1 {
		t.Fatalf("lines = %+v", o.Lines)
	}
}

func TestPlaceOrder_TwoSlotsTwoLines(t *testing.T) {
	st, c := bookingShop(t)
	h1 := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-two-00001"))
	h2 := mustHold(t, st, holdIn(h1.CartID, 1, c.ID, skopje(t, "2026-12-16", "18:30"), "key-two-00002"))
	o, err := st.PlaceOrder(context.Background(), h1.CartID, bookingInput(300000, bookingClock))
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Lines) != 2 || o.Lines[0].Appointment == nil || o.Lines[1].Appointment == nil ||
		o.Lines[0].Appointment.ID != h1.AppointmentID || o.Lines[1].Appointment.ID != h2.AppointmentID {
		t.Fatalf("lines = %+v", o.Lines)
	}
	a1, a2 := apptOf(t, st, h1.AppointmentID), apptOf(t, st, h2.AppointmentID)
	if a1.OrderLineID == 0 || a2.OrderLineID == 0 || a1.OrderLineID == a2.OrderLineID ||
		a1.Status != "pending" || a2.Status != "pending" {
		t.Fatalf("appointments %+v %+v", a1, a2)
	}
}

func TestPlaceOrder_PriceDriftCartChanged(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	h := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-drift-001"))
	// A catalog push raises the fee after the hold.
	pub := "2026-11-01T00:00:00Z"
	if err := st.PutProduct(ctx, store.CatalogProduct{ProductID: 1,
		Booking: &store.CatalogBooking{DurationMin: 30, IntervalMin: 30, ChoosePerson: true,
			Calendars: []store.CatalogBookingCalendar{{CalendarID: c.ID, FeeMinor: 50000, Active: true}}},
		Variants: []store.CatalogVariant{{VariantID: 10, SKU: "S", Titles: map[string]string{"en": "Session"},
			PriceMinor: 120000, VATRateBP: 1800, Enabled: true, PublishedAt: &pub}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PlaceOrder(ctx, h.CartID, bookingInput(150000, bookingClock)); !errors.Is(err, store.ErrCartChanged) {
		t.Fatalf("err = %v", err)
	}
	lines, err := st.CartLines(ctx, h.CartID, bookingClock)
	if err != nil || len(lines) != 1 || lines[0].UnitPriceMinor != 170000 || lines[0].Booking.FeeMinor != 50000 {
		t.Fatalf("cart = %+v, %v", lines, err)
	}
	o, err := st.PlaceOrder(ctx, h.CartID, bookingInput(170000, bookingClock))
	if err != nil {
		t.Fatal(err)
	}
	if o.Lines[0].UnitPriceMinor != 170000 || o.Lines[0].Appointment.FeeMinor != 50000 || o.Lines[0].Appointment.BaseMinor != 120000 {
		t.Fatalf("line = %+v", o.Lines[0])
	}
	if a := apptOf(t, st, h.AppointmentID); a.FeeMinor != 50000 || a.BaseMinor != 120000 {
		t.Fatalf("snapshot = %+v", a)
	}
}

func TestPlaceOrder_UnlinkedCalendarUnavailable(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	h := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-unlink-01"))
	pub := "2026-11-01T00:00:00Z"
	if err := st.PutProduct(ctx, store.CatalogProduct{ProductID: 1,
		Booking: &store.CatalogBooking{DurationMin: 30, IntervalMin: 30,
			Calendars: []store.CatalogBookingCalendar{{CalendarID: c.ID, FeeMinor: 30000, Active: false}}},
		Variants: []store.CatalogVariant{{VariantID: 10, SKU: "S", Titles: map[string]string{"en": "Session"},
			PriceMinor: 120000, VATRateBP: 1800, Enabled: true, PublishedAt: &pub}}}); err != nil {
		t.Fatal(err)
	}
	lines, err := st.CartLines(ctx, h.CartID, bookingClock)
	if err != nil || len(lines) != 1 || lines[0].Available() {
		t.Fatalf("cart = %+v, %v", lines, err)
	}
	// As for any unsellable line: alone it leaves nothing to buy, next to
	// another line it is unavailable.
	if _, err := st.PlaceOrder(ctx, h.CartID, bookingInput(150000, bookingClock)); !errors.Is(err, store.ErrCartEmpty) {
		t.Fatalf("alone: %v", err)
	}
	seedShop(t, st, nil)
	if err := st.AddToCart(ctx, h.CartID, 40, 1, bookingClock); err != nil {
		t.Fatal(err)
	}
	in := input(285000)
	in.PaymentMethod = store.PaymentMethodBankTransfer
	in.Now = bookingClock
	if _, err := st.PlaceOrder(ctx, h.CartID, in); !errors.Is(err, store.ErrUnavailable) {
		t.Fatalf("with another line: %v", err)
	}
	if a := apptOf(t, st, h.AppointmentID); a.Status != "held" {
		t.Fatalf("appointment = %+v", a)
	}
}

func TestChangeStatus_BookingOnlyCompletesWithoutShipping(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	h := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-status-01"))
	o, err := st.PlaceOrder(ctx, h.CartID, bookingInput(150000, bookingClock))
	if err != nil {
		t.Fatal(err)
	}
	var te *store.TransitionError
	if _, err := st.ChangeStatus(ctx, o.ID, store.StatusShipped, "", bookingClock); !errors.As(err, &te) {
		t.Fatalf("ship: %v", err)
	}
	if _, err := st.MarkPaid(ctx, o.ID, bookingClock); err != nil {
		t.Fatal(err)
	}
	o, err = st.ChangeStatus(ctx, o.ID, store.StatusCompleted, "", bookingClock)
	if err != nil || o.Status != store.StatusCompleted || o.PaidAt == nil {
		t.Fatalf("complete: %+v, %v", o, err)
	}
	// An order that ships still cannot skip shipping.
	seedShop(t, st, nil)
	cart := newCart(t, st, map[int64]int{40: 1})
	o2, err := st.PlaceOrder(ctx, cart, input(135000))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ChangeStatus(ctx, o2.ID, store.StatusCompleted, "", clock); !errors.As(err, &te) {
		t.Fatalf("complete unshipped: %v", err)
	}
}
