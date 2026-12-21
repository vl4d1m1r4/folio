package services

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"folio/internal/commerce/commercetest"
	"folio/internal/models"
)

// An owner edit made between two agent writes to the same entity of an open
// set must make the undo refuse: the set's before is the first-touch
// snapshot, so restoring it would silently drop the owner's work even though
// the agent's second write kept it.
func TestUndoRefusesOwnerEditBetweenAgentWrites(t *testing.T) {
	c, repo := newTestCore(t)
	p := adminPage(t, c, "about")
	actx := agentSet(t, repo, "cs_x")
	retitlePage(t, c, actx, p.ID, "Agent1")

	cur, err := c.GetPage(context.Background(), p.ID)
	if err != nil {
		t.Fatal(err)
	}
	cur.Translations[0].Body = "OWNER WORK"
	if _, _, err := c.UpdatePage(adminCtx(), *cur, knownAt(cur)); err != nil {
		t.Fatal(err)
	}
	retitlePage(t, c, actx, p.ID, "Agent2")

	_, err = c.Undo(undoAgent("pat:1"), "cs_x")
	ce := wantConflict(t, err, pageRef(p.ID))
	if !strings.Contains(strings.Join(ce.Reasons, ";"), "outside this change set") {
		t.Fatalf("reasons = %v", ce.Reasons)
	}
	got, err := repo.GetPageByID(context.Background(), p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Translations[0].Body != "OWNER WORK" || got.Translations[0].Title != "Agent2" {
		t.Fatalf("page changed by a refused undo: %+v", got.Translations[0])
	}
}

// Writing an entity twice with nothing in between stays undoable.
func TestUndoRepeatedAgentWritesStillUndoable(t *testing.T) {
	c, repo := newTestCore(t)
	p := adminPage(t, c, "about")
	actx := agentSet(t, repo, "cs_x")
	retitlePage(t, c, actx, p.ID, "Agent1")
	retitlePage(t, c, actx, p.ID, "Agent2")
	if _, err := c.Undo(undoAgent("pat:1"), "cs_x"); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if got := pageTitle(t, repo, p.ID); got != "Page" {
		t.Fatalf("title = %q", got)
	}
}

// The same holds for a commerce entity changed outside the set in between.
func TestUndoRefusesRemoteEditBetweenAgentWrites(t *testing.T) {
	c, repo, f := newBookingCore(t)
	cal, err := f.Client().CreateCalendar(context.Background(), "Ana", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	ctx := agentSet(t, repo, "cs_1")
	if _, _, _, err := c.UpdateCalendar(ctx, cal.ID, "Agent1", "UTC"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := c.UpdateCalendar(adminCtx(), cal.ID, "Agent1", "Europe/Skopje"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := c.UpdateCalendar(ctx, cal.ID, "Agent2", "Europe/Skopje"); err != nil {
		t.Fatal(err)
	}
	_, err = c.Undo(undoAgent("pat:1"), "cs_1")
	wantConflict(t, err, calendarRef(cal.ID))
	if got := f.Calendar(cal.ID); got.Name != "Agent2" || got.TimeZone != "Europe/Skopje" {
		t.Fatalf("calendar changed by a refused undo: %+v", got)
	}
}

// Undoing a staff create must not delete a profile a person-step product
// now needs (the check DeleteStaff makes).
func TestUndoStaffCreateRefusedWhenPersonStepUsesIt(t *testing.T) {
	c, repo, _ := newCatalogTestCore(t)
	openSet(t, repo, "cs_st")
	s, _, err := c.CreateStaff(agentCtx("cs_st"), staffWith(1))
	if err != nil {
		t.Fatal(err)
	}
	p := models.Product{
		Translations: []models.ProductTranslation{{LangCode: "en", Slug: "session", Title: "Session"}},
		Variants:     []models.ProductVariant{{SKU: "S30", PriceMinor: 1, VATRateBP: 1800, Enabled: true}},
		Booking: &models.ProductBooking{DurationMin: 30, IntervalMin: 30, ChoosePerson: true,
			Calendars: []models.ProductCalendar{{CalendarID: 1}}},
	}
	if _, _, err := c.CreateProduct(adminCtx(), p); err != nil {
		t.Fatal(err)
	}
	_, err = c.Undo(undoAgent("pat:1"), "cs_st")
	wantConflict(t, err, staffRef(s.ID))
	if _, err := repo.GetStaff(context.Background(), s.ID); err != nil {
		t.Fatalf("staff deleted by a refused undo: %v", err)
	}
}

// Undoing a staff update must not move the profile off a calendar a
// person-step product now offers (the check UpdateStaff makes).
func TestUndoStaffMoveRefusedWhenPersonStepUsesIt(t *testing.T) {
	c, repo, _ := newCatalogTestCore(t)
	s, _, err := c.CreateStaff(adminCtx(), staffWith(1))
	if err != nil {
		t.Fatal(err)
	}
	openSet(t, repo, "cs_st")
	moved := *s
	moved.CalendarID = 2
	if _, _, err := c.UpdateStaff(agentCtx("cs_st"), moved); err != nil {
		t.Fatal(err)
	}
	p := models.Product{
		Translations: []models.ProductTranslation{{LangCode: "en", Slug: "session", Title: "Session"}},
		Variants:     []models.ProductVariant{{SKU: "S30", PriceMinor: 1, VATRateBP: 1800, Enabled: true}},
		Booking: &models.ProductBooking{DurationMin: 30, IntervalMin: 30, ChoosePerson: true,
			Calendars: []models.ProductCalendar{{CalendarID: 2}}},
	}
	if _, _, err := c.CreateProduct(adminCtx(), p); err != nil {
		t.Fatal(err)
	}
	_, err = c.Undo(undoAgent("pat:1"), "cs_st")
	wantConflict(t, err, staffRef(s.ID))
	got, err := repo.GetStaff(context.Background(), s.ID)
	if err != nil || got.CalendarID != 2 {
		t.Fatalf("staff = %+v, %v; want it left on calendar 2", got, err)
	}
}

// Undoing a product update must not bring back a person step whose
// calendar has no staff profile any more (the check product writes make).
func TestUndoProductRestoreRefusedWithoutStaff(t *testing.T) {
	c, repo, _ := newCatalogTestCore(t)
	s, _, err := c.CreateStaff(adminCtx(), staffWith(1))
	if err != nil {
		t.Fatal(err)
	}
	created, _, err := c.CreateProduct(adminCtx(), models.Product{
		Translations: []models.ProductTranslation{{LangCode: "en", Slug: "session", Title: "Session"}},
		Variants:     []models.ProductVariant{{SKU: "S30", PriceMinor: 1, VATRateBP: 1800, Enabled: true}},
		Booking: &models.ProductBooking{DurationMin: 30, IntervalMin: 30, ChoosePerson: true,
			Calendars: []models.ProductCalendar{{CalendarID: 1}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	openSet(t, repo, "cs_p")
	upd := cloneProduct(t, created)
	upd.Booking.ChoosePerson = false
	if _, _, err := c.UpdateProduct(agentCtx("cs_p"), upd, knownAtProduct(created)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.DeleteStaff(adminCtx(), s.ID); err != nil {
		t.Fatal(err)
	}
	_, err = c.Undo(undoAgent("pat:1"), "cs_p")
	ce := wantConflict(t, err, productRef(created.ID))
	if !strings.Contains(strings.Join(ce.Reasons, ";"), "staff") {
		t.Fatalf("reasons = %v", ce.Reasons)
	}
	got, err := repo.GetProductByID(context.Background(), created.ID)
	if err != nil || got.Booking == nil || got.Booking.ChoosePerson {
		t.Fatalf("product changed by a refused undo: %+v, %v", got, err)
	}
}

func newBookingCatalogCore(t *testing.T) (*Core, *models.Repository, *commercetest.Fake, *fakeCatalogSyncer) {
	t.Helper()
	c, repo, f := newBookingCore(t)
	s := &fakeCatalogSyncer{}
	c.SetCatalogSyncer(s)
	return c, repo, f, s
}

func bookableOn(calID int64) models.Product {
	return models.Product{
		Translations: []models.ProductTranslation{{LangCode: "en", Slug: "session", Title: "Session"}},
		Variants:     []models.ProductVariant{{SKU: "S30", PriceMinor: 1, VATRateBP: 1800, Enabled: true}},
		Booking: &models.ProductBooking{DurationMin: 30, IntervalMin: 30,
			Calendars: []models.ProductCalendar{{CalendarID: calID}}},
	}
}

// Undoing the creation of a bookable product is refused while a calendar it
// is booked on has upcoming appointments: customers may have booked it.
func TestUndoBookableProductCreateRefusedWithAppointments(t *testing.T) {
	c, repo, f, syncer := newBookingCatalogCore(t)
	cal, err := f.Client().CreateCalendar(context.Background(), "Ana", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	ctx := agentSet(t, repo, "cs_1")
	p, _, err := c.CreateProduct(ctx, bookableOn(cal.ID))
	if err != nil {
		t.Fatal(err)
	}
	f.SetLiveAppointments(cal.ID, 3)

	_, err = c.Undo(undoAgent("pat:1"), "cs_1")
	ce := wantConflict(t, err, productRef(p.ID))
	if !strings.Contains(strings.Join(ce.Reasons, ";"), "appointment") {
		t.Fatalf("reasons = %v", ce.Reasons)
	}
	if got, _ := repo.GetProductByID(context.Background(), p.ID); got == nil {
		t.Fatal("product deleted by a refused undo")
	}
	if len(syncer.deletes) != 0 {
		t.Fatalf("commerce deletes = %v", syncer.deletes)
	}

	// With no appointments the undo goes through.
	f.SetLiveAppointments(cal.ID, 0)
	if _, err := c.Undo(undoAgent("pat:1"), "cs_1"); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if got, _ := repo.GetProductByID(context.Background(), p.ID); got != nil {
		t.Fatal("product not deleted")
	}
}

// The same applies to an undo that takes a calendar off an existing product.
func TestUndoProductCalendarAddRefusedWithAppointments(t *testing.T) {
	c, repo, f, _ := newBookingCatalogCore(t)
	cal1, _ := f.Client().CreateCalendar(context.Background(), "Ana", "UTC")
	cal2, _ := f.Client().CreateCalendar(context.Background(), "Bo", "UTC")
	p, _, err := c.CreateProduct(adminCtx(), bookableOn(cal1.ID))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.CreateStaff(adminCtx(), staffWith(cal1.ID)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.CreateStaff(adminCtx(), staffWith(cal2.ID)); err != nil {
		t.Fatal(err)
	}
	f.SetLiveAppointments(cal1.ID, 5) // the product's existing bookings
	ctx := agentSet(t, repo, "cs_1")
	upd := cloneProduct(t, p)
	upd.Booking.Calendars = append(upd.Booking.Calendars, models.ProductCalendar{CalendarID: cal2.ID})
	if _, _, err := c.UpdateProduct(ctx, upd, knownAtProduct(p)); err != nil {
		t.Fatal(err)
	}
	f.SetLiveAppointments(cal2.ID, 1)

	_, err = c.Undo(undoAgent("pat:1"), "cs_1")
	ce := wantConflict(t, err, productRef(p.ID))
	if r := strings.Join(ce.Reasons, ";"); !strings.Contains(r, "calendar "+strconv.FormatInt(cal2.ID, 10)) ||
		strings.Contains(r, "calendar "+strconv.FormatInt(cal1.ID, 10)) {
		t.Fatalf("reasons = %v; want only calendar %d", ce.Reasons, cal2.ID)
	}
}

// The appointments a booking restore leaves outside open time are reported
// in the undo's notes, as the normal write reports them.
func TestUndoReportsFlaggedAppointments(t *testing.T) {
	c, repo, f := newBookingCore(t)
	cal, err := f.Client().CreateCalendar(context.Background(), "Ana", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	ctx := agentSet(t, repo, "cs_1")
	if _, _, _, err := c.UpdateCalendar(ctx, cal.ID, "Ana", "Europe/Skopje"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := c.SetRules(ctx, cal.ID, json.RawMessage(`[{"kind":"weekly","weekday":1,"from_time":"09:00","to_time":"17:00"}]`)); err != nil {
		t.Fatal(err)
	}
	f.SetFlagged(41, 42)

	res, err := c.Undo(undoAgent("pat:1"), "cs_1")
	if err != nil {
		t.Fatalf("undo: %v", err)
	}
	notes := strings.Join(res.Notes, "\n")
	for _, want := range []string{"calendar " + strconv.FormatInt(cal.ID, 10), "41, 42"} {
		if !strings.Contains(notes, want) {
			t.Fatalf("notes %q lack %q", notes, want)
		}
	}
	if strings.Count(notes, "41, 42") != 2 {
		t.Fatalf("want a note for the calendar and one for its rules: %q", notes)
	}
}

// A write into a set that was closed or undone after the tool checked it
// fails inside the write, and records nothing.
func TestWriteIntoClosedOrUndoneSetFails(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(t *testing.T, repo *models.Repository)
	}{
		{"closed", func(t *testing.T, repo *models.Repository) {
			if err := repo.CloseChangeSet(context.Background(), "cs_1"); err != nil {
				t.Fatal(err)
			}
		}},
		{"undone", func(t *testing.T, repo *models.Repository) {
			if err := repo.MarkChangeSetUndone(context.Background(), "cs_1", "cs_u"); err != nil {
				t.Fatal(err)
			}
		}},
		{"deleted", func(t *testing.T, repo *models.Repository) {
			if _, err := repo.PurgeChangeSets(context.Background(), time.Now().Add(24*time.Hour)); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, repo := newTestCore(t)
			p := adminPage(t, c, "about")
			ctx := agentSet(t, repo, "cs_1")
			tc.end(t, repo)
			cur, err := c.GetPage(context.Background(), p.ID)
			if err != nil {
				t.Fatal(err)
			}
			cur.Translations[0].Title = "Agent"
			_, _, err = c.UpdatePage(ctx, *cur, knownAt(cur))
			wantServiceError(t, err, http.StatusConflict, ChangeSetUnavailableCode)
			if got := pageTitle(t, repo, p.ID); got != "Page" {
				t.Fatalf("title = %q; the write went through", got)
			}
		})
	}
}

// A commerce write into a closed set is refused before commerce is called.
func TestRemoteWriteIntoClosedSetFailsBeforeCall(t *testing.T) {
	c, repo, f := newBookingCore(t)
	cal, err := f.Client().CreateCalendar(context.Background(), "Ana", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	ctx := agentSet(t, repo, "cs_1")
	if err := repo.CloseChangeSet(context.Background(), "cs_1"); err != nil {
		t.Fatal(err)
	}
	skip := len(f.Calls())
	_, _, _, err = c.UpdateCalendar(ctx, cal.ID, "Agent", "UTC")
	wantServiceError(t, err, http.StatusConflict, ChangeSetUnavailableCode)
	_, _, err = c.CreateCalendar(ctx, "New", "UTC")
	wantServiceError(t, err, http.StatusConflict, ChangeSetUnavailableCode)
	for _, call := range callsSince(f, skip) {
		if call.Method != http.MethodGet {
			t.Errorf("unexpected write %s %s", call.Method, call.Path)
		}
	}
	if f.Calendar(cal.ID).Name != "Ana" {
		t.Fatal("calendar changed")
	}
}
