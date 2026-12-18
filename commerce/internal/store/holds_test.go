package store_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"folio-commerce/internal/store"
)

// skopje returns the UTC instant of a Skopje wall-clock time (winter, +01:00).
func skopje(t *testing.T, date, hhmm string) time.Time {
	t.Helper()
	v, err := time.ParseInLocation("2006-01-02 15:04", date+" "+hhmm, skopjeLoc(t))
	if err != nil {
		t.Fatal(err)
	}
	return v.UTC()
}

func holdIn(cartID, productID, calID int64, start time.Time, key string) store.HoldInput {
	return store.HoldInput{CartID: cartID, ProductID: productID, CalendarID: calID, Start: start,
		BuyerTZ: "Europe/Skopje", ClientKey: key, Now: bookingClock}
}

func appointmentRow(t *testing.T, st *store.Store, id int64) (status, expires, start, blockEnd string, base, fee, cart int64) {
	t.Helper()
	if err := st.DB.QueryRow(`SELECT status, COALESCE(hold_expires_at, ''), start_utc, block_end_utc,
		base_price_minor, fee_minor, COALESCE(cart_id, 0) FROM appointments WHERE id = ?`, id).
		Scan(&status, &expires, &start, &blockEnd, &base, &fee, &cart); err != nil {
		t.Fatal(err)
	}
	return
}

func TestHold_CreatesHeldAppointment(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	c := shiftCalendar(t, st)
	bookableProduct(t, st, 1, 30, c.ID)

	start := skopje(t, "2026-12-16", "17:30")
	h, err := st.HoldSlot(ctx, holdIn(0, 1, c.ID, start, "key-aaaa-1"))
	if err != nil {
		t.Fatal(err)
	}
	if h.CartID == 0 || h.CartToken == "" || h.LineID == 0 || h.AppointmentID == 0 {
		t.Fatalf("hold = %+v", h)
	}
	if id, err := st.CartByToken(ctx, h.CartToken); err != nil || id != h.CartID {
		t.Fatalf("token cart = %d, %v", id, err)
	}
	if !h.Start.Equal(start) || !h.End.Equal(start.Add(30*time.Minute)) ||
		!h.ExpiresAt.Equal(bookingClock.Add(10*time.Minute)) || h.BaseMinor != 120000 || h.FeeMinor != 30000 {
		t.Fatalf("hold = %+v", h)
	}
	status, expires, startS, _, base, fee, cart := appointmentRow(t, st, h.AppointmentID)
	if status != "held" || expires != "2026-12-01T09:10:00Z" || startS != "2026-12-16T16:30:00Z" ||
		base != 120000 || fee != 30000 || cart != h.CartID {
		t.Fatalf("appointment: %s %s %s %d %d %d", status, expires, startS, base, fee, cart)
	}

	lines, err := st.CartLines(ctx, h.CartID, bookingClock)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1 {
		t.Fatalf("lines = %+v", lines)
	}
	l := lines[0]
	if l.LineID != h.LineID || l.Qty != 1 || l.VariantID != 10 || l.UnitPriceMinor != 150000 || l.Booking == nil {
		t.Fatalf("line = %+v", l)
	}
	b := l.Booking
	if b.AppointmentID != h.AppointmentID || b.CalendarID != c.ID || !b.Start.Equal(start) ||
		b.CalendarTZ != "Europe/Skopje" || b.BuyerTZ != "Europe/Skopje" || b.DurationMin != 30 ||
		b.FeeMinor != 30000 || b.Status != "held" || b.ExpiresAt == nil || !b.Live {
		t.Fatalf("booking = %+v", b)
	}
	// After the hold expires the line stays but is no longer live.
	lines, _ = st.CartLines(ctx, h.CartID, bookingClock.Add(11*time.Minute))
	if len(lines) != 1 || lines[0].Booking.Live {
		t.Fatalf("expired: %+v", lines)
	}

	// The held time is no longer offered.
	days, err := st.Availability(ctx, dayQuery(t, 1, c.ID, "2026-12-16"))
	if err != nil {
		t.Fatal(err)
	}
	wantDay(t, days, "2026-12-16", "17:00", "18:00", "18:30", "19:00", "19:30")
}

// Two buyers can never hold overlapping time on one calendar, whichever
// products they book; another calendar is independent.
func TestHold_ConcurrentOverlapAcrossProducts(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	c1 := shiftCalendar(t, st)
	c2 := shiftCalendar(t, st)
	bookableProduct(t, st, 1, 30, c1.ID, c2.ID)
	bookableProduct(t, st, 2, 50, c1.ID)

	p1Start := skopje(t, "2026-12-16", "17:30")
	p2Start := skopje(t, "2026-12-16", "17:00")
	const n = 20
	var wg sync.WaitGroup
	errs := make([]error, n)
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			in := holdIn(0, 1, c1.ID, p1Start, fmt.Sprintf("client-key-%02d", i))
			if i%2 == 1 {
				in = holdIn(0, 2, c1.ID, p2Start, fmt.Sprintf("client-key-%02d", i))
			}
			_, errs[i] = st.HoldSlot(ctx, in)
		}(i)
	}
	var other error
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		_, other = st.HoldSlot(ctx, holdIn(0, 1, c2.ID, p1Start, "other-calendar"))
	}()
	close(start)
	wg.Wait()

	ok := 0
	for i, err := range errs {
		var taken *store.SlotTakenError
		switch {
		case err == nil:
			ok++
		case errors.As(err, &taken):
			if taken.LineID != 0 {
				t.Fatalf("goroutine %d: LineID %d", i, taken.LineID)
			}
		default:
			t.Fatalf("goroutine %d: %v", i, err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d holds succeeded, want exactly 1", ok)
	}
	if other != nil {
		t.Fatalf("calendar 2 hold: %v", other)
	}
	var held int
	st.DB.QueryRow(`SELECT COUNT(*) FROM appointments WHERE calendar_id = ? AND status = 'held'`, c1.ID).Scan(&held)
	if held != 1 {
		t.Fatalf("held on calendar 1 = %d", held)
	}
	// Failed holds leave no empty carts behind.
	if carts, items := cartCount(t, st); carts != 2 || items != 2 {
		t.Fatalf("carts %d / items %d, want 2 / 2", carts, items)
	}
}

func TestHold_SameClientKeyReturnsSameHold(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	c := shiftCalendar(t, st)
	bookableProduct(t, st, 1, 30, c.ID)
	start := skopje(t, "2026-12-16", "18:00")

	h1, err := st.HoldSlot(ctx, holdIn(0, 1, c.ID, start, "double-click"))
	if err != nil {
		t.Fatal(err)
	}
	h2, err := st.HoldSlot(ctx, holdIn(h1.CartID, 1, c.ID, start, "double-click"))
	if err != nil {
		t.Fatal(err)
	}
	if h2.LineID != h1.LineID || h2.AppointmentID != h1.AppointmentID || h2.CartID != h1.CartID ||
		h2.CartToken != "" || !h2.ExpiresAt.Equal(h1.ExpiresAt) || h2.FeeMinor != 30000 {
		t.Fatalf("h1 %+v / h2 %+v", h1, h2)
	}
	lines, _ := st.CartLines(ctx, h1.CartID, bookingClock)
	var appts int
	st.DB.QueryRow(`SELECT COUNT(*) FROM appointments`).Scan(&appts)
	if len(lines) != 1 || appts != 1 {
		t.Fatalf("lines %d, appointments %d", len(lines), appts)
	}

	// The same key for a different slot is a client error, not a second hold.
	_, err = st.HoldSlot(ctx, holdIn(h1.CartID, 1, c.ID, skopje(t, "2026-12-16", "19:00"), "double-click"))
	var fe *store.FieldError
	if !errors.As(err, &fe) || fe.Field != "client_key" {
		t.Fatalf("reused key: %v", err)
	}
}

func TestHold_InvalidClientKey(t *testing.T) {
	st := newStore(t)
	c := shiftCalendar(t, st)
	bookableProduct(t, st, 1, 30, c.ID)
	start := skopje(t, "2026-12-16", "18:00")
	for _, key := range []string{"", "short", string(make([]byte, 65))} {
		_, err := st.HoldSlot(context.Background(), holdIn(0, 1, c.ID, start, key))
		var fe *store.FieldError
		if !errors.As(err, &fe) || fe.Field != "client_key" {
			t.Fatalf("key %q: %v", key, err)
		}
	}
}

func TestHold_RejectsOffGridPastInactiveUnlinked(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	c1 := shiftCalendar(t, st)
	c2 := shiftCalendar(t, st)
	c3 := shiftCalendar(t, st)
	bookableProduct(t, st, 1, 30, c1.ID)
	pub := "2026-11-01T00:00:00Z"
	if err := st.PutProduct(ctx, store.CatalogProduct{ProductID: 3,
		Booking: &store.CatalogBooking{DurationMin: 30, IntervalMin: 30, Calendars: []store.CatalogBookingCalendar{
			{CalendarID: c1.ID, Active: true}, {CalendarID: c2.ID, Active: false}}},
		Variants: []store.CatalogVariant{{VariantID: 30, SKU: "S", Titles: map[string]string{"en": "S"},
			PriceMinor: 100, VATRateBP: 1800, Enabled: true, PublishedAt: &pub}}}); err != nil {
		t.Fatal(err)
	}

	cases := map[string]store.HoldInput{
		"off grid":        holdIn(0, 1, c1.ID, skopje(t, "2026-12-16", "17:10"), "off-grid-key"),
		"past":            holdIn(0, 1, c1.ID, skopje(t, "2026-11-25", "17:00"), "past-key-123"),
		"beyond window":   holdIn(0, 1, c1.ID, skopje(t, "2027-03-10", "17:00"), "beyond-key-1"),
		"closed":          holdIn(0, 1, c1.ID, skopje(t, "2026-12-17", "17:00"), "closed-key-1"),
		"unlinked":        holdIn(0, 1, c3.ID, skopje(t, "2026-12-16", "17:00"), "unlinked-key"),
		"inactive link":   holdIn(0, 3, c2.ID, skopje(t, "2026-12-16", "17:00"), "inactive-key"),
		"no such product": holdIn(0, 99, c1.ID, skopje(t, "2026-12-16", "17:00"), "missing-key1"),
	}
	for name, in := range cases {
		if _, err := st.HoldSlot(ctx, in); !errors.Is(err, store.ErrNotBookable) {
			t.Fatalf("%s: %v, want ErrNotBookable", name, err)
		}
	}

	insertAppointment(t, st, c1.ID, "2026-12-16T16:00:00Z", "2026-12-16T16:50:00Z", "pending")
	_, err := st.HoldSlot(ctx, holdIn(0, 1, c1.ID, skopje(t, "2026-12-16", "17:30"), "busy-key-123"))
	var taken *store.SlotTakenError
	if !errors.As(err, &taken) {
		t.Fatalf("busy: %v, want *SlotTakenError", err)
	}
	if carts, _ := cartCount(t, st); carts != 0 {
		t.Fatalf("refused holds left %d carts", carts)
	}
}

func TestHold_TwoSlotsSameProductAreTwoLines(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	c := shiftCalendar(t, st)
	bookableProduct(t, st, 1, 30, c.ID)
	h1, err := st.HoldSlot(ctx, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:00"), "first-slot-key"))
	if err != nil {
		t.Fatal(err)
	}
	h2, err := st.HoldSlot(ctx, holdIn(h1.CartID, 1, c.ID, skopje(t, "2026-12-16", "18:30"), "second-slot-key"))
	if err != nil {
		t.Fatal(err)
	}
	if h2.CartID != h1.CartID || h2.LineID == h1.LineID || h2.AppointmentID == h1.AppointmentID {
		t.Fatalf("h1 %+v / h2 %+v", h1, h2)
	}
	lines, _ := st.CartLines(ctx, h1.CartID, bookingClock)
	if len(lines) != 2 || lines[0].LineID != h1.LineID || lines[1].LineID != h2.LineID {
		t.Fatalf("lines = %+v", lines)
	}
}

func TestAddToCart_BookableVariantRefused(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	c := shiftCalendar(t, st)
	bookableProduct(t, st, 1, 30, c.ID)
	seedShop(t, st, nil)

	if _, _, err := st.AddToNewCart(ctx, 10, 1, bookingClock); !errors.Is(err, store.ErrBookingRequired) {
		t.Fatalf("new cart: %v", err)
	}
	if carts, _ := cartCount(t, st); carts != 0 {
		t.Fatalf("refused add left %d carts", carts)
	}
	h, err := st.HoldSlot(ctx, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:00"), "hold-then-add"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddToCart(ctx, h.CartID, 10, 1, bookingClock); !errors.Is(err, store.ErrBookingRequired) {
		t.Fatalf("add: %v", err)
	}
	// The booking line is not an ordinary line: quantity changes don't reach it.
	if err := st.SetCartQty(ctx, h.CartID, 10, 2, bookingClock); !errors.Is(err, store.ErrNotInCart) {
		t.Fatalf("set qty: %v", err)
	}
	if err := st.SetCartQty(ctx, h.CartID, 10, 0, bookingClock); err != nil {
		t.Fatal(err)
	}
	// An ordinary product still merges into one line, next to the booking.
	if err := st.AddToCart(ctx, h.CartID, 40, 1, bookingClock); err != nil {
		t.Fatal(err)
	}
	if err := st.AddToCart(ctx, h.CartID, 40, 2, bookingClock); err != nil {
		t.Fatal(err)
	}
	lines, _ := st.CartLines(ctx, h.CartID, bookingClock)
	if len(lines) != 2 || lines[0].Booking == nil || lines[1].VariantID != 40 || lines[1].Qty != 3 || lines[1].Booking != nil {
		t.Fatalf("lines = %+v", lines)
	}
}

func TestRemoveCartLine_ReleasesHold(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	c := shiftCalendar(t, st)
	bookableProduct(t, st, 1, 30, c.ID)
	start := skopje(t, "2026-12-16", "17:00")
	h, err := st.HoldSlot(ctx, holdIn(0, 1, c.ID, start, "remove-me-key"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := st.HoldSlot(ctx, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "19:00"), "another-cart"))
	if err != nil {
		t.Fatal(err)
	}
	// A line of another cart is not in this one.
	if err := st.RemoveCartLine(ctx, h.CartID, other.LineID, bookingClock); !errors.Is(err, store.ErrNotInCart) {
		t.Fatalf("foreign line: %v", err)
	}
	if err := st.RemoveCartLine(ctx, h.CartID, h.LineID, bookingClock); err != nil {
		t.Fatal(err)
	}
	if lines, _ := st.CartLines(ctx, h.CartID, bookingClock); len(lines) != 0 {
		t.Fatalf("lines = %+v", lines)
	}
	var n int
	st.DB.QueryRow(`SELECT COUNT(*) FROM appointments WHERE id = ?`, h.AppointmentID).Scan(&n)
	if n != 0 {
		t.Fatal("held appointment not deleted")
	}
	days, _ := st.Availability(ctx, dayQuery(t, 1, c.ID, "2026-12-16"))
	wantDay(t, days, "2026-12-16", "17:00", "17:30", "18:00", "18:30", "19:30")
	if err := st.RemoveCartLine(ctx, h.CartID, h.LineID, bookingClock); !errors.Is(err, store.ErrNotInCart) {
		t.Fatalf("second remove: %v", err)
	}

	// An appointment that is no longer held is never deleted with its line.
	if _, err := st.DB.Exec(`UPDATE appointments SET status = 'pending' WHERE id = ?`, other.AppointmentID); err != nil {
		t.Fatal(err)
	}
	if err := st.RemoveCartLine(ctx, other.CartID, other.LineID, bookingClock); err != nil {
		t.Fatal(err)
	}
	st.DB.QueryRow(`SELECT COUNT(*) FROM appointments WHERE id = ? AND status = 'pending'`, other.AppointmentID).Scan(&n)
	if n != 1 {
		t.Fatal("pending appointment was touched")
	}
}

// The stale-cart sweep deletes booking lines too; their held appointments
// stay and stop blocking when the hold expires.
func TestDeleteStaleCarts_WithBookingLines(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	c := shiftCalendar(t, st)
	bookableProduct(t, st, 1, 30, c.ID)
	h, err := st.HoldSlot(ctx, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:00"), "stale-cart-key"))
	if err != nil {
		t.Fatal(err)
	}
	n, err := st.DeleteStaleCarts(ctx, bookingClock.Add(store.CartMaxAge+time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("deleted %d, %v", n, err)
	}
	if carts, items := cartCount(t, st); carts != 0 || items != 0 {
		t.Fatalf("left %d carts / %d items", carts, items)
	}
	status, _, _, _, _, _, _ := appointmentRow(t, st, h.AppointmentID)
	if status != "held" {
		t.Fatalf("status = %s", status)
	}
}
