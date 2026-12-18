package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"testing"

	"folio/internal/config"
	"folio/internal/db"
	"folio/internal/models"
)

func staffBody(calendarID int64, active bool) models.Staff {
	return models.Staff{CalendarID: calendarID, Active: active, Image: "a.webp",
		Translations: []models.StaffTranslation{{LangCode: "en", Name: "Ana", Description: "Therapist"}}}
}

func TestCreateStaff_Validation(t *testing.T) {
	h, _ := newProductsTestHandler(t)

	bad := staffBody(0, true)
	if rec := call(t, h.CreateStaff, http.MethodPost, "/admin/staff", bad, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("calendar 0: code %d", rec.Code)
	}
	bad.CalendarID = -3
	if rec := call(t, h.CreateStaff, http.MethodPost, "/admin/staff", bad, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("calendar -3: code %d", rec.Code)
	}
	noName := staffBody(1, true)
	noName.Translations = []models.StaffTranslation{{LangCode: "mk", Name: "Ана"}, {LangCode: "en", Name: "  "}}
	if rec := call(t, h.CreateStaff, http.MethodPost, "/admin/staff", noName, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("no default-language name: code %d", rec.Code)
	}

	rec := call(t, h.CreateStaff, http.MethodPost, "/admin/staff", staffBody(1, true), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("valid: code %d %s", rec.Code, rec.Body)
	}
	var got models.Staff
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.ID == 0 || got.CalendarID != 1 {
		t.Fatalf("created = %+v (%v)", got, err)
	}
	if rec := call(t, h.CreateStaff, http.MethodPost, "/admin/staff", staffBody(1, true), nil); rec.Code != http.StatusConflict {
		t.Errorf("duplicate calendar: code %d", rec.Code)
	}
}

// newStaffTestHandler is newProductsTestHandler plus the raw DB, for writing
// product_calendars rows directly.
func newStaffTestHandler(t *testing.T) (*ProductsHandler, *models.Repository, *sql.DB) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	repo := models.NewRepository(database)
	h := NewProductsHandler(repo, &config.Config{})
	h.rebuild = func() <-chan error {
		ch := make(chan error, 1)
		ch <- nil
		return ch
	}
	return h, repo, database
}

func linkCalendar(t *testing.T, repo *models.Repository, database *sql.DB, calendarID int64, slug string) int64 {
	t.Helper()
	p := validProduct()
	p.Translations[0].Slug = slug
	for i := range p.Variants {
		p.Variants[i].SKU = slug + "-" + strconv.Itoa(i)
	}
	id, err := repo.CreateProduct(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO product_calendars (product_id, calendar_id) VALUES (?, ?)`, id, calendarID); err != nil {
		t.Fatal(err)
	}
	return id
}

func putIDs(f *fakeSyncer) []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	var ids []int64
	for _, p := range f.puts {
		ids = append(ids, p.ProductID)
	}
	slices.Sort(ids)
	return ids
}

func TestUpdateStaff_DeactivateResyncsProducts(t *testing.T) {
	h, repo, database := newStaffTestHandler(t)
	f := &fakeSyncer{}
	h.SetCatalogSyncer(f)
	pa := linkCalendar(t, repo, database, 5, "a")
	pb := linkCalendar(t, repo, database, 6, "b")
	_ = linkCalendar(t, repo, database, 7, "c")

	id, err := repo.CreateStaff(context.Background(), staffBody(5, true))
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]string{"id": strconv.FormatInt(id, 10)}

	// A text-only change pushes nothing.
	same := staffBody(5, true)
	same.Translations[0].Description = "Senior therapist"
	if rec := call(t, h.UpdateStaff, http.MethodPut, "/", same, params); rec.Code != http.StatusOK {
		t.Fatalf("text edit: %d %s", rec.Code, rec.Body)
	}
	if ids := putIDs(f); len(ids) != 0 {
		t.Fatalf("text edit pushed %v", ids)
	}

	// Deactivating pushes the products on calendar 5.
	if rec := call(t, h.UpdateStaff, http.MethodPut, "/", staffBody(5, false), params); rec.Code != http.StatusOK {
		t.Fatalf("deactivate: %d %s", rec.Code, rec.Body)
	}
	if ids := putIDs(f); !slices.Equal(ids, []int64{pa}) {
		t.Fatalf("deactivate pushed %v, want [%d]", ids, pa)
	}

	// Moving to calendar 6 pushes the old and new calendar's products.
	f.puts = nil
	if rec := call(t, h.UpdateStaff, http.MethodPut, "/", staffBody(6, false), params); rec.Code != http.StatusOK {
		t.Fatalf("move: %d %s", rec.Code, rec.Body)
	}
	if ids := putIDs(f); !slices.Equal(ids, []int64{pa, pb}) {
		t.Fatalf("move pushed %v, want [%d %d]", ids, pa, pb)
	}

	// A sync failure still saves and answers 502.
	f.puts = nil
	f.err = errors.New("down")
	rec := call(t, h.UpdateStaff, http.MethodPut, "/", staffBody(6, true), params)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("sync failure: code %d", rec.Code)
	}
	if got, _ := repo.GetStaff(context.Background(), id); got == nil || !got.Active {
		t.Errorf("failed sync must still save: %+v", got)
	}

	// Deleting pushes the calendar's products.
	f.err = nil
	f.puts = nil
	if rec := call(t, h.DeleteStaff, http.MethodDelete, "/", nil, params); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if ids := putIDs(f); !slices.Equal(ids, []int64{pb}) {
		t.Fatalf("delete pushed %v, want [%d]", ids, pb)
	}
	if rec := call(t, h.DeleteStaff, http.MethodDelete, "/", nil, params); rec.Code != http.StatusNotFound {
		t.Errorf("delete missing: %d", rec.Code)
	}
}

func TestPublicStaff_CatalogOff(t *testing.T) {
	h, repo := newProductsTestHandler(t)
	if _, err := repo.CreateStaff(context.Background(), staffBody(1, true)); err != nil {
		t.Fatal(err)
	}
	rec := call(t, h.PublicListStaff, http.MethodGet, "/staff?lang=en", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d", rec.Code)
	}
	if body := rec.Body.String(); body != "[]\n" {
		t.Errorf("body = %q, want []", body)
	}
}

func TestPublicStaff_NoPrivateFields(t *testing.T) {
	h, repo := newProductsTestHandler(t)
	ctx := context.Background()
	if err := repo.SetSetting(ctx, "shop", `{"catalog_enabled":true}`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateStaff(ctx, staffBody(1, true)); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateStaff(ctx, staffBody(2, false)); err != nil {
		t.Fatal(err)
	}
	rec := call(t, h.PublicListStaff, http.MethodGet, "/staff?lang=en", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d", rec.Code)
	}
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("want 1 active staff, got %s", rec.Body)
	}
	var keys []string
	for k := range items[0] {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if want := []string{"calendar_id", "description", "id", "image", "name"}; !slices.Equal(keys, want) {
		t.Errorf("keys = %v, want %v", keys, want)
	}
}

func TestDeleteStaff_InUseByPersonStepProduct(t *testing.T) {
	h, repo, database := newStaffTestHandler(t)
	ctx := context.Background()
	idStaff := func(cal int64) map[string]string {
		id, err := repo.CreateStaff(ctx, staffBody(cal, true))
		if err != nil {
			t.Fatal(err)
		}
		return map[string]string{"id": strconv.FormatInt(id, 10)}
	}

	// Two linked calendars: the person step is on, so both profiles are held.
	p := linkCalendar(t, repo, database, 1, "two")
	if _, err := database.Exec(`INSERT INTO product_calendars (product_id, calendar_id) VALUES (?, 2)`, p); err != nil {
		t.Fatal(err)
	}
	params := idStaff(1)
	rec := call(t, h.DeleteStaff, http.MethodDelete, "/", nil, params)
	if rec.Code != http.StatusConflict {
		t.Fatalf("two calendars: %d %s", rec.Code, rec.Body)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["code"] != "staff_in_use" || body["error"] == "" {
		t.Fatalf("body = %s", rec.Body)
	}
	if _, err := repo.GetStaff(ctx, mustID(t, params)); err != nil {
		t.Fatalf("staff must survive: %v", err)
	}

	// choose_person on a single calendar holds it too.
	q := linkCalendar(t, repo, database, 3, "choose")
	if _, err := database.Exec(`INSERT INTO product_booking (product_id, duration_min, interval_min, buffer_after_min, choose_person) VALUES (?, 30, 30, 0, 1)`, q); err != nil {
		t.Fatal(err)
	}
	if rec := call(t, h.DeleteStaff, http.MethodDelete, "/", nil, idStaff(3)); rec.Code != http.StatusConflict {
		t.Fatalf("choose_person: %d", rec.Code)
	}

	// A single-calendar product without choose_person does not hold it.
	_ = linkCalendar(t, repo, database, 4, "single")
	if rec := call(t, h.DeleteStaff, http.MethodDelete, "/", nil, idStaff(4)); rec.Code != http.StatusNoContent {
		t.Fatalf("single: %d %s", rec.Code, rec.Body)
	}
}

func mustID(t *testing.T, params map[string]string) int64 {
	t.Helper()
	id, err := strconv.ParseInt(params["id"], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// Moving a profile off a calendar a person-step product offers is refused
// like a delete (the calendar would be pushed without its public face).
func TestUpdateStaff_CalendarChangeInUse(t *testing.T) {
	h, repo, database := newStaffTestHandler(t)
	ctx := context.Background()
	p := linkCalendar(t, repo, database, 1, "two")
	if _, err := database.Exec(`INSERT INTO product_calendars (product_id, calendar_id) VALUES (?, 2)`, p); err != nil {
		t.Fatal(err)
	}
	id, err := repo.CreateStaff(ctx, staffBody(1, true))
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]string{"id": strconv.FormatInt(id, 10)}

	rec := call(t, h.UpdateStaff, http.MethodPut, "/", staffBody(9, true), params)
	if rec.Code != http.StatusConflict {
		t.Fatalf("move: %d %s", rec.Code, rec.Body)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["code"] != "staff_in_use" {
		t.Fatalf("body = %s", rec.Body)
	}
	if got, _ := repo.GetStaff(ctx, id); got == nil || got.CalendarID != 1 {
		t.Fatalf("staff changed: %+v", got)
	}

	// Other edits on the same calendar still save.
	if rec := call(t, h.UpdateStaff, http.MethodPut, "/", staffBody(1, false), params); rec.Code != http.StatusOK {
		t.Fatalf("deactivate: %d %s", rec.Code, rec.Body)
	}
}
