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
