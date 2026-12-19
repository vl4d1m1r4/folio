package services

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"folio/internal/changes"
	"folio/internal/commerce"
	"folio/internal/models"
)

type fakeCatalogSyncer struct {
	mu      sync.Mutex
	err     error
	puts    []commerce.CatalogProduct
	deletes []int64
}

func (f *fakeCatalogSyncer) PutProduct(_ context.Context, p commerce.CatalogProduct) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.puts = append(f.puts, p)
	return f.err
}

func (f *fakeCatalogSyncer) DeleteProduct(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletes = append(f.deletes, id)
	return f.err
}

func (f *fakeCatalogSyncer) PutCatalog(context.Context, string, []commerce.CatalogProduct) error {
	return f.err
}

func newCatalogTestCore(t *testing.T) (*Core, *models.Repository, *fakeCatalogSyncer) {
	t.Helper()
	c, repo := newTestCore(t)
	f := &fakeCatalogSyncer{}
	c.SetCatalogSyncer(f)
	return c, repo, f
}

func catalogProduct(slug string) models.Product {
	return models.Product{
		Translations: []models.ProductTranslation{{LangCode: "en", Slug: slug, Title: "Tee"}},
		Images:       []string{"a.webp", "b.webp"},
		Options: []models.ProductOption{{Key: "size", Names: map[string]string{"en": "Size"},
			Values: []models.ProductOptionValue{
				{Key: "s", Labels: map[string]string{"en": "S"}},
				{Key: "m", Labels: map[string]string{"en": "M"}, Sort: 1},
			}}},
		Variants: []models.ProductVariant{
			{SKU: slug + "-S", PriceMinor: 1000, VATRateBP: 1800, Enabled: true, ValueKeys: []string{"s"}},
			{SKU: slug + "-M", PriceMinor: 1200, VATRateBP: 1800, Enabled: true, ValueKeys: []string{"m"}, Sort: 1},
		},
	}
}

func openSet(t *testing.T, repo *models.Repository, id string) {
	t.Helper()
	if err := repo.CreateChangeSet(context.Background(), models.ChangeSet{ID: id, Label: "l", Owner: "pat:1"}); err != nil {
		t.Fatal(err)
	}
}

func entities(t *testing.T, repo *models.Repository, setID string) []models.ChangeEntity {
	t.Helper()
	ents, err := repo.ListChangeEntities(context.Background(), setID)
	if err != nil {
		t.Fatal(err)
	}
	return ents
}

func entity(t *testing.T, ents []models.ChangeEntity, typ changes.EntityType, key string) models.ChangeEntity {
	t.Helper()
	for _, e := range ents {
		if e.Type == string(typ) && e.Key == key {
			return e
		}
	}
	t.Fatalf("no %s:%s in %+v", typ, key, ents)
	return models.ChangeEntity{}
}

// undo restores every entity of the set, then runs the afterRestore hooks.
func undo(t *testing.T, c *Core, repo *models.Repository, setID string) {
	t.Helper()
	ctx := context.Background()
	ents := entities(t, repo, setID)
	err := repo.InTx(ctx, func(tx *models.Repository) error {
		for _, e := range ents {
			if _, err := c.entities[changes.EntityType(e.Type)].restore(ctx, tx, e.Key, e.Before, e.BeforeExists); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	for _, e := range ents {
		if k := c.entities[changes.EntityType(e.Type)]; k.afterRestore != nil {
			if err := k.afterRestore(ctx, e.Key); err != nil {
				t.Fatalf("afterRestore %s:%s: %v", e.Type, e.Key, err)
			}
		}
	}
	// Every entity is back to its before state.
	for _, e := range ents {
		state, exists, err := c.entities[changes.EntityType(e.Type)].state(ctx, repo, e.Key)
		if err != nil {
			t.Fatal(err)
		}
		if exists != e.BeforeExists || (exists && string(state) != string(e.Before)) {
			t.Fatalf("%s:%s after undo = %s (exists %v), want %s (exists %v)", e.Type, e.Key, state, exists, e.Before, e.BeforeExists)
		}
	}
}

// checkAfterHashes fails when an entity's current state differs from the
// set's after-hash: an undo would then report a conflict.
func checkAfterHashes(t *testing.T, c *Core, repo *models.Repository, setID string) {
	t.Helper()
	ctx := context.Background()
	for _, e := range entities(t, repo, setID) {
		state, exists, err := c.entities[changes.EntityType(e.Type)].state(ctx, repo, e.Key)
		if err != nil {
			t.Fatal(err)
		}
		if got := changes.Hash(state, exists); got != e.AfterHash {
			t.Fatalf("%s:%s hash %s, after-hash %s", e.Type, e.Key, got, e.AfterHash)
		}
	}
}

func TestProductRestoreKeepsVariantIDs(t *testing.T) {
	c, repo, f := newCatalogTestCore(t)
	ctx := context.Background()
	created, _, err := c.CreateProduct(adminCtx(), catalogProduct("tee"))
	if err != nil {
		t.Fatal(err)
	}
	ids := []int64{created.Variants[0].ID, created.Variants[1].ID}

	openSet(t, repo, "cs_p")
	next := cloneProduct(t, created)
	next.Variants = next.Variants[:1]
	next.Options[0].Values = next.Options[0].Values[:1]
	next.Variants[0].SKU = "tee-M" // the removed variant's SKU moves over
	next.Variants[0].PriceMinor = 900
	next.Images = []string{"c.webp"}
	next.Translations = append(next.Translations, models.ProductTranslation{LangCode: "mk", Slug: "maica", Title: "Маица"})
	updated, _, err := c.UpdateProduct(agentCtx("cs_p"), next, knownAtProduct(created))
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Variants) != 1 {
		t.Fatalf("variants after update: %+v", updated.Variants)
	}
	checkAfterHashes(t, c, repo, "cs_p")

	f.puts = nil
	undo(t, c, repo, "cs_p")
	got, _ := repo.GetProductByID(ctx, created.ID)
	if got == nil || len(got.Variants) != 2 || got.Variants[0].ID != ids[0] || got.Variants[1].ID != ids[1] {
		t.Fatalf("restored variants: %+v, want ids %v", got, ids)
	}
	if got.Variants[0].SKU != "tee-S" || got.Variants[1].SKU != "tee-M" || got.Variants[0].PriceMinor != 1000 {
		t.Fatalf("restored variants: %+v", got.Variants)
	}
	if !reflect.DeepEqual(got.Options, created.Options) || !reflect.DeepEqual(got.Translations, created.Translations) ||
		!reflect.DeepEqual(got.Images, created.Images) || !got.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("restored = %+v, want %+v", got, created)
	}
	// The undo pushed the restored product to commerce.
	if len(f.puts) != 1 || f.puts[0].ProductID != created.ID || len(f.puts[0].Variants) != 2 {
		t.Fatalf("puts after undo: %+v", f.puts)
	}
}

// cloneProduct deep-copies p, so editing the copy leaves p as stored.
func cloneProduct(t *testing.T, p *models.Product) models.Product {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var out models.Product
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func knownAtProduct(p *models.Product) string { return p.UpdatedAt.UTC().Format("2006-01-02 15:04:05") }

func TestProductRestoreAbsentDeletes(t *testing.T) {
	c, repo, f := newCatalogTestCore(t)
	ctx := context.Background()
	openSet(t, repo, "cs_c")
	created, _, err := c.CreateProduct(agentCtx("cs_c"), catalogProduct("tee"))
	if err != nil {
		t.Fatal(err)
	}
	e := entity(t, entities(t, repo, "cs_c"), changes.Product, strconv.FormatInt(created.ID, 10))
	if e.BeforeExists {
		t.Fatalf("created product has a before: %+v", e)
	}
	undo(t, c, repo, "cs_c")
	if p, _ := repo.GetProductByID(ctx, created.ID); p != nil {
		t.Fatal("product still exists")
	}
	if len(f.deletes) != 1 || f.deletes[0] != created.ID {
		t.Fatalf("deletes = %v", f.deletes)
	}
}

func TestProductRestoreDeletedProduct(t *testing.T) {
	c, repo, _ := newCatalogTestCore(t)
	ctx := context.Background()
	cat, _, err := c.CreateCategory(adminCtx(), category("shirts"))
	if err != nil {
		t.Fatal(err)
	}
	p := catalogProduct("tee")
	p.CategoryIDs = []int64{cat.ID}
	p.Booking = nil
	created, _, err := c.CreateProduct(adminCtx(), p)
	if err != nil {
		t.Fatal(err)
	}
	openSet(t, repo, "cs_d")
	if _, err := c.DeleteProduct(agentCtx("cs_d"), created.ID); err != nil {
		t.Fatal(err)
	}
	// The category lost its link, so it is tracked too.
	ents := entities(t, repo, "cs_d")
	entity(t, ents, changes.Category, strconv.FormatInt(cat.ID, 10))
	checkAfterHashes(t, c, repo, "cs_d")
	undo(t, c, repo, "cs_d")
	got, _ := repo.GetProductByID(ctx, created.ID)
	if got == nil || !slices.Equal(got.CategoryIDs, []int64{cat.ID}) || got.Variants[0].ID != created.Variants[0].ID {
		t.Fatalf("restored = %+v", got)
	}
}

func TestProductRestoreBooking(t *testing.T) {
	c, repo, _ := newCatalogTestCore(t)
	ctx := context.Background()
	p := models.Product{
		Translations: []models.ProductTranslation{{LangCode: "en", Slug: "session", Title: "Session"}},
		Variants:     []models.ProductVariant{{SKU: "S30", PriceMinor: 120000, VATRateBP: 1800, Enabled: true}},
		Booking: &models.ProductBooking{DurationMin: 30, IntervalMin: 30,
			Calendars: []models.ProductCalendar{{CalendarID: 2, FeeMinor: 100}}},
	}
	created, _, err := c.CreateProduct(adminCtx(), p)
	if err != nil {
		t.Fatal(err)
	}
	openSet(t, repo, "cs_b")
	next := *created
	next.Booking = nil
	if _, _, err := c.UpdateProduct(agentCtx("cs_b"), next, knownAtProduct(created)); err != nil {
		t.Fatal(err)
	}
	undo(t, c, repo, "cs_b")
	got, _ := repo.GetProductByID(ctx, created.ID)
	if !reflect.DeepEqual(got.Booking, created.Booking) {
		t.Fatalf("booking = %+v, want %+v", got.Booking, created.Booking)
	}
}

func TestAgentProductSyncWarning(t *testing.T) {
	c, repo, f := newCatalogTestCore(t)
	f.err = errors.New("commerce down")
	openSet(t, repo, "cs_w")
	p, res, err := c.CreateProduct(agentCtx("cs_w"), catalogProduct("tee"))
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if p == nil || p.ID == 0 || len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "commerce down") {
		t.Fatalf("product %+v, warnings %v", p, res.Warnings)
	}

	// An admin save gets a SyncError carrying the stored product.
	q, _, err := c.CreateProduct(adminCtx(), catalogProduct("hoodie"))
	var se *SyncError
	if !errors.As(err, &se) || se.Product == nil || se.Product.ID == 0 || q == nil ||
		!strings.HasPrefix(SyncFailedMessage(se.Err), "Saved, but the shop could not be updated: commerce down") {
		t.Fatalf("admin: err %v, product %+v", err, q)
	}

	// A delete warns with the delete message.
	res, err = c.DeleteProduct(agentCtx("cs_w"), p.ID)
	if err != nil || len(res.Warnings) != 1 || !strings.HasPrefix(res.Warnings[0], "Deleted, but the shop could not be updated: commerce down") {
		t.Fatalf("delete: %v, %v", err, res.Warnings)
	}
}

func TestProductWritesKeepRESTRules(t *testing.T) {
	c, _, _ := newCatalogTestCore(t)
	ctx := adminCtx()
	created, _, err := c.CreateProduct(ctx, catalogProduct("tee"))
	if err != nil {
		t.Fatal(err)
	}
	dup := catalogProduct("tee")
	dup.Variants[0].SKU, dup.Variants[1].SKU = "x1", "x2"
	_, _, err = c.CreateProduct(ctx, dup)
	if se := wantStatus(t, err, 409); se.Message != `slug "tee" already used in language "en"` {
		t.Fatalf("slug: %q", se.Message)
	}
	sku := catalogProduct("other")
	sku.Variants[0].SKU = "tee-S"
	_, _, err = c.CreateProduct(ctx, sku)
	if se := wantStatus(t, err, 409); se.Message != "SKU already used by another product" {
		t.Fatalf("sku: %q", se.Message)
	}
	bad := catalogProduct("bad")
	bad.Variants = nil
	_, _, err = c.CreateProduct(ctx, bad)
	if se := wantStatus(t, err, 422); se.Message != "at least one variant is required" {
		t.Fatalf("invalid: %q", se.Message)
	}
	_, _, err = c.UpdateProduct(ctx, *created, "2000-01-01 00:00:00")
	if se := wantStatus(t, err, 409); se.Message != StaleWriteMessage {
		t.Fatalf("stale: %q", se.Message)
	}
	missing := *created
	missing.ID = 9999
	_, _, err = c.UpdateProduct(ctx, missing, knownAtProduct(created))
	wantStatus(t, err, 404)
	_, err = c.DeleteProduct(ctx, 9999)
	wantStatus(t, err, 404)
	_, err = c.GetProduct(ctx, 9999)
	wantStatus(t, err, 404)
}

// ── Categories ───────────────────────────────────────────────────────────────

func category(slug string) models.ProductCategory {
	return models.ProductCategory{Translations: []models.ProductCategoryTranslation{{LangCode: "en", Slug: slug, Name: slug}}}
}

func TestReorderTracksEveryCategory(t *testing.T) {
	c, repo, _ := newCatalogTestCore(t)
	var ids []int64
	for _, s := range []string{"a", "b", "c"} {
		cat, _, err := c.CreateCategory(adminCtx(), category(s))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, cat.ID)
	}
	openSet(t, repo, "cs_r")
	if _, err := c.ReorderCategories(agentCtx("cs_r"), []int64{ids[2], ids[0], ids[1]}); err != nil {
		t.Fatal(err)
	}
	ents := entities(t, repo, "cs_r")
	if len(ents) != 3 {
		t.Fatalf("entities = %+v", ents)
	}
	checkAfterHashes(t, c, repo, "cs_r")
	undo(t, c, repo, "cs_r")
	cats, _ := c.ListCategories(context.Background())
	if len(cats) != 3 || cats[0].ID != ids[0] || cats[2].ID != ids[2] {
		t.Fatalf("order after undo: %+v", cats)
	}

	_, err := c.ReorderCategories(agentCtx("cs_r"), ids[:2])
	if se := wantStatus(t, err, 409); se.Message != "the categories changed meanwhile; reload and try again" {
		t.Fatalf("stale reorder: %q", se.Message)
	}
}

func TestCategoryRestoreRelinksProducts(t *testing.T) {
	c, repo, _ := newCatalogTestCore(t)
	ctx := context.Background()
	cat, _, err := c.CreateCategory(adminCtx(), category("shirts"))
	if err != nil {
		t.Fatal(err)
	}
	p := catalogProduct("tee")
	p.CategoryIDs = []int64{cat.ID}
	prod, _, err := c.CreateProduct(adminCtx(), p)
	if err != nil {
		t.Fatal(err)
	}
	openSet(t, repo, "cs_cat")
	if _, err := c.DeleteCategory(agentCtx("cs_cat"), cat.ID); err != nil {
		t.Fatal(err)
	}
	ents := entities(t, repo, "cs_cat")
	if len(ents) != 2 {
		t.Fatalf("entities = %+v", ents)
	}
	checkAfterHashes(t, c, repo, "cs_cat")
	undo(t, c, repo, "cs_cat")
	got, _ := repo.GetProductByID(ctx, prod.ID)
	if !slices.Equal(got.CategoryIDs, []int64{cat.ID}) {
		t.Fatalf("links = %v", got.CategoryIDs)
	}
}

// A category created in a set and then given a product stays consistent with
// its after-hash, so the set can still be undone.
func TestProductLinkTracksCategory(t *testing.T) {
	c, repo, _ := newCatalogTestCore(t)
	ctx := context.Background()
	prod, _, err := c.CreateProduct(adminCtx(), catalogProduct("tee"))
	if err != nil {
		t.Fatal(err)
	}
	openSet(t, repo, "cs_l")
	cat, _, err := c.CreateCategory(agentCtx("cs_l"), category("shirts"))
	if err != nil {
		t.Fatal(err)
	}
	next := *prod
	next.CategoryIDs = []int64{cat.ID}
	if _, _, err := c.UpdateProduct(agentCtx("cs_l"), next, knownAtProduct(prod)); err != nil {
		t.Fatal(err)
	}
	checkAfterHashes(t, c, repo, "cs_l")
	undo(t, c, repo, "cs_l")
	if cats, _ := c.ListCategories(ctx); len(cats) != 0 {
		t.Fatalf("categories after undo: %+v", cats)
	}
}

func TestCategoryWritesKeepRESTRules(t *testing.T) {
	c, _, _ := newCatalogTestCore(t)
	if _, _, err := c.CreateCategory(adminCtx(), category("a")); err != nil {
		t.Fatal(err)
	}
	_, _, err := c.CreateCategory(adminCtx(), category("a"))
	if se := wantStatus(t, err, 409); se.Message != `slug "a" already used in language "en"` {
		t.Fatalf("slug: %q", se.Message)
	}
	_, _, err = c.CreateCategory(adminCtx(), models.ProductCategory{})
	if se := wantStatus(t, err, 422); se.Message != "at least one translation is required" {
		t.Fatalf("invalid: %q", se.Message)
	}
}

// ── Staff ────────────────────────────────────────────────────────────────────

func staffWith(calendarID int64) models.Staff {
	return models.Staff{CalendarID: calendarID, Active: true, Image: "s.webp", Translations: []models.StaffTranslation{
		{LangCode: "en", Name: "Ana", Description: "About"}, {LangCode: "mk", Name: "Ана"}}}
}

func TestStaffRestoreDeleted(t *testing.T) {
	c, repo, f := newCatalogTestCore(t)
	ctx := context.Background()
	s, _, err := c.CreateStaff(adminCtx(), staffWith(4))
	if err != nil {
		t.Fatal(err)
	}
	p := models.Product{
		Translations: []models.ProductTranslation{{LangCode: "en", Slug: "session", Title: "Session"}},
		Variants:     []models.ProductVariant{{SKU: "S30", PriceMinor: 1, VATRateBP: 1800, Enabled: true}},
		Booking:      &models.ProductBooking{DurationMin: 30, IntervalMin: 30, Calendars: []models.ProductCalendar{{CalendarID: 4}}},
	}
	prod, _, err := c.CreateProduct(adminCtx(), p)
	if err != nil {
		t.Fatal(err)
	}
	openSet(t, repo, "cs_s")
	if _, err := c.DeleteStaff(agentCtx("cs_s"), s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetStaff(ctx, s.ID); !errors.Is(err, models.ErrNotFound) {
		t.Fatalf("staff not deleted: %v", err)
	}
	f.puts = nil
	undo(t, c, repo, "cs_s")
	got, err := repo.GetStaff(ctx, s.ID)
	if err != nil || got.CalendarID != 4 || got.Image != "s.webp" || !reflect.DeepEqual(got.Translations, s.Translations) {
		t.Fatalf("restored = %+v, %v", got, err)
	}
	// The calendar's products were pushed again.
	if len(f.puts) != 1 || f.puts[0].ProductID != prod.ID {
		t.Fatalf("puts = %+v", f.puts)
	}
}

func TestStaffRestoreMovedCalendarResyncsBoth(t *testing.T) {
	c, repo, f := newCatalogTestCore(t)
	s, _, err := c.CreateStaff(adminCtx(), staffWith(4))
	if err != nil {
		t.Fatal(err)
	}
	mk := func(slug string, cal int64) int64 {
		p := models.Product{
			Translations: []models.ProductTranslation{{LangCode: "en", Slug: slug, Title: slug}},
			Variants:     []models.ProductVariant{{SKU: slug, PriceMinor: 1, VATRateBP: 1800, Enabled: true}},
			Booking:      &models.ProductBooking{DurationMin: 30, IntervalMin: 30, Calendars: []models.ProductCalendar{{CalendarID: cal}}},
		}
		created, _, err := c.CreateProduct(adminCtx(), p)
		if err != nil {
			t.Fatal(err)
		}
		return created.ID
	}
	a, b := mk("a", 4), mk("b", 5)
	openSet(t, repo, "cs_m")
	next := *s
	next.CalendarID = 5
	if _, _, err := c.UpdateStaff(agentCtx("cs_m"), next); err != nil {
		t.Fatal(err)
	}
	f.puts = nil
	undo(t, c, repo, "cs_m")
	var got []int64
	for _, p := range f.puts {
		got = append(got, p.ProductID)
	}
	slices.Sort(got)
	if !slices.Equal(got, []int64{a, b}) {
		t.Fatalf("puts = %v, want %v", got, []int64{a, b})
	}
}

func TestStaffWritesKeepRESTRules(t *testing.T) {
	c, _, _ := newCatalogTestCore(t)
	ctx := adminCtx()
	s, _, err := c.CreateStaff(ctx, staffWith(1))
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = c.CreateStaff(ctx, staffWith(1))
	if se := wantStatus(t, err, 409); se.Message != "this calendar already has a staff profile" {
		t.Fatalf("duplicate: %q", se.Message)
	}
	_, _, err = c.CreateStaff(ctx, models.Staff{CalendarID: 2})
	if se := wantStatus(t, err, 422); se.Message != "a name in the default language (en) is required" {
		t.Fatalf("invalid: %q", se.Message)
	}
	// A person-step product offers calendar 1: the profile can't leave it.
	p := models.Product{
		Translations: []models.ProductTranslation{{LangCode: "en", Slug: "session", Title: "Session"}},
		Variants:     []models.ProductVariant{{SKU: "S30", PriceMinor: 1, VATRateBP: 1800, Enabled: true}},
		Booking: &models.ProductBooking{DurationMin: 30, IntervalMin: 30, ChoosePerson: true,
			Calendars: []models.ProductCalendar{{CalendarID: 1}}},
	}
	if _, _, err := c.CreateProduct(ctx, p); err != nil {
		t.Fatal(err)
	}
	_, err = c.DeleteStaff(ctx, s.ID)
	if se := wantStatus(t, err, 409); se.Code != "staff_in_use" {
		t.Fatalf("delete in use: %+v", se)
	}
	next := *s
	next.CalendarID = 3
	_, _, err = c.UpdateStaff(ctx, next)
	if se := wantStatus(t, err, 409); se.Code != "staff_in_use" {
		t.Fatalf("move in use: %+v", se)
	}
	_, err = c.DeleteStaff(ctx, 9999)
	if se := wantStatus(t, err, 404); se.Message != "staff not found" {
		t.Fatalf("missing: %q", se.Message)
	}
}
