package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"folio/internal/commerce"
	"folio/internal/models"
)

type fakeSyncer struct {
	mu       sync.Mutex
	err      error
	failN    int // when err is nil, the first failN PutCatalog calls fail
	puts     []commerce.CatalogProduct
	deletes  []int64
	catalogs []fakeCatalog
}

type fakeCatalog struct {
	currency string
	products []commerce.CatalogProduct
}

func (f *fakeSyncer) PutProduct(_ context.Context, p commerce.CatalogProduct) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.puts = append(f.puts, p)
	return f.err
}

func (f *fakeSyncer) DeleteProduct(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletes = append(f.deletes, id)
	return f.err
}

func (f *fakeSyncer) PutCatalog(_ context.Context, currency string, ps []commerce.CatalogProduct) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.catalogs = append(f.catalogs, fakeCatalog{currency, ps})
	if f.err == nil && f.failN > 0 {
		f.failN--
		return errors.New("not yet")
	}
	return f.err
}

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

func TestCreateProduct_SyncsWhenEnabled(t *testing.T) {
	h, _ := newProductsTestHandler(t)
	f := &fakeSyncer{}
	h.SetCatalogSyncer(f)
	created := createProduct(t, h, validProduct())
	if len(f.puts) != 1 {
		t.Fatalf("puts = %d", len(f.puts))
	}
	got := f.puts[0]
	if got.ProductID != created.ID || len(got.Variants) != 2 {
		t.Fatalf("payload = %+v", got)
	}
	for i, v := range got.Variants {
		if v.VariantID == 0 || v.VariantID != created.Variants[i].ID || v.SKU != created.Variants[i].SKU {
			t.Errorf("variant %d = %+v, created %+v", i, v, created.Variants[i])
		}
		if v.PublishedAt != nil {
			t.Errorf("draft variant has published_at: %+v", v)
		}
	}
	if got.Variants[1].Titles["en"] != "Tee — M" {
		t.Errorf("titles = %v", got.Variants[1].Titles)
	}

	// Delete calls DeleteProduct.
	id := strconv.FormatInt(created.ID, 10)
	rec := call(t, h.DeleteProduct, http.MethodDelete, "/admin/products/"+id, nil, map[string]string{"id": id})
	if rec.Code != http.StatusNoContent || len(f.deletes) != 1 || f.deletes[0] != created.ID {
		t.Fatalf("delete: %d %s, deletes %v", rec.Code, rec.Body.String(), f.deletes)
	}
}

func TestUpdateProduct_SyncFailureIs502(t *testing.T) {
	h, repo := newProductsTestHandler(t)
	f := &fakeSyncer{}
	h.SetCatalogSyncer(f)
	created := createProduct(t, h, validProduct())

	f.err = errors.New("commerce service unreachable")
	created.Variants[0].PriceMinor = 1500
	rec := putProduct(t, h, created)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Error   string          `json:"error"`
		Product *models.Product `json:"product"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error != "Saved, but the shop could not be updated: commerce service unreachable. Run Resync catalog in Shop settings." {
		t.Errorf("error = %q", body.Error)
	}
	saved, err := repo.GetProductByID(context.Background(), created.ID)
	if err != nil || saved.Variants[0].PriceMinor != 1500 {
		t.Fatalf("saved = %+v, err %v", saved, err)
	}
	if body.Product == nil || body.Product.ID != created.ID || body.Product.Variants[0].PriceMinor != 1500 ||
		!body.Product.UpdatedAt.Equal(saved.UpdatedAt) {
		t.Fatalf("product in 502 = %+v, stored updated_at %v", body.Product, saved.UpdatedAt)
	}
	// The returned stamp is fresh: saving again with it is not a 409.
	f.err = nil
	next := *body.Product
	next.Variants[0].PriceMinor = 1600
	if rec := putProduct(t, h, next); rec.Code != http.StatusOK {
		t.Fatalf("resave with returned stamp: %d %s", rec.Code, rec.Body.String())
	}
	f.err = errors.New("commerce service unreachable")

	// Create and delete report the same way.
	other := validProduct()
	other.Translations[0].Slug = "hoodie"
	other.Variants[0].SKU, other.Variants[1].SKU = "H-S", "H-M"
	rec = call(t, h.CreateProduct, http.MethodPost, "/admin/products", other, nil)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	body.Product = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Product == nil || body.Product.ID == 0 || body.Product.Translations[0].Slug != "hoodie" ||
		!strings.HasPrefix(body.Error, "Saved, but the shop could not be updated: ") {
		t.Fatalf("create 502 body = %s", rec.Body.String())
	}
	if p, _ := repo.GetProductByID(context.Background(), body.Product.ID); p == nil {
		t.Fatal("created product not stored")
	}
	id := strconv.FormatInt(created.ID, 10)
	rec = call(t, h.DeleteProduct, http.MethodDelete, "/admin/products/"+id, nil, map[string]string{"id": id})
	if rec.Code != http.StatusBadGateway ||
		errMsg(t, rec) != "Deleted, but the shop could not be updated: commerce service unreachable. Run Resync catalog in Shop settings." {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if p, _ := repo.GetProductByID(context.Background(), created.ID); p != nil {
		t.Fatal("product not deleted")
	}
}

func TestProducts_NoSyncWhenDisabled(t *testing.T) {
	h, _ := newProductsTestHandler(t)
	// No SetCatalogSyncer: commerce is off. Use a published product so every
	// save also rebuilds, proving the handlers ran to the end.
	rebuilds := 0
	h.rebuild = func() <-chan error {
		rebuilds++
		ch := make(chan error, 1)
		ch <- nil
		return ch
	}
	past := time.Now().Add(-time.Hour)
	p := validProduct()
	p.PublishedAt = &past
	created := createProduct(t, h, p)
	created.Translations[0].Title = "Tee 2"
	if rec := putProduct(t, h, created); rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
	}
	id := strconv.FormatInt(created.ID, 10)
	if rec := call(t, h.DeleteProduct, http.MethodDelete, "/admin/products/"+id, nil, map[string]string{"id": id}); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if rebuilds != 3 {
		t.Fatalf("rebuilds = %d, want 3", rebuilds)
	}
	if h.syncer != nil {
		t.Fatal("syncer set")
	}
	if rec := call(t, h.ResyncCatalog, http.MethodPost, "/admin/shop-resync", nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("resync with commerce off: %d %s", rec.Code, rec.Body.String())
	}
}

func TestResync_ReplacesCatalog(t *testing.T) {
	h, repo := newProductsTestHandler(t)
	ctx := context.Background()
	past := time.Now().Add(-time.Hour)
	pub := validProduct()
	pub.PublishedAt = &past
	a := createProduct(t, h, pub)
	draft := validProduct()
	draft.Translations[0].Slug = "hoodie"
	draft.Variants[0].SKU, draft.Variants[1].SKU = "H-S", "H-M"
	b := createProduct(t, h, draft)
	if err := repo.SetSetting(ctx, "shop", `{"catalog_enabled":true,"currency":"EUR","default_vat_rate_bp":1800}`); err != nil {
		t.Fatal(err)
	}

	f := &fakeSyncer{}
	h.SetCatalogSyncer(f)
	rec := call(t, h.ResyncCatalog, http.MethodPost, "/admin/shop-resync", nil, nil)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"products":2}`+"\n" {
		t.Fatalf("resync: %d %s", rec.Code, rec.Body.String())
	}
	if len(f.catalogs) != 1 || f.catalogs[0].currency != "EUR" || len(f.catalogs[0].products) != 2 {
		t.Fatalf("catalogs = %+v", f.catalogs)
	}
	byID := map[int64]commerce.CatalogProduct{}
	for _, p := range f.catalogs[0].products {
		byID[p.ProductID] = p
	}
	if byID[a.ID].Variants[0].PublishedAt == nil || byID[b.ID].Variants[0].PublishedAt != nil || len(byID[b.ID].Variants) != 2 {
		t.Fatalf("products = %+v", f.catalogs[0].products)
	}

	f.err = errors.New("down")
	rec = call(t, h.ResyncCatalog, http.MethodPost, "/admin/shop-resync", nil, nil)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("failure: %d %s", rec.Code, rec.Body.String())
	}
	var e map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	if e["error"] != "The shop could not be updated: down" {
		t.Errorf("error = %q", e["error"])
	}
}

func TestResync_AllProducts(t *testing.T) {
	h, _ := newProductsTestHandler(t)
	const n = 103 // more than one admin list page
	for i := range n {
		p := validProduct()
		p.Translations[0].Slug = "p" + strconv.Itoa(i)
		p.Variants[0].SKU, p.Variants[1].SKU = "S"+strconv.Itoa(i), "M"+strconv.Itoa(i)
		createProduct(t, h, p)
	}
	f := &fakeSyncer{}
	h.SetCatalogSyncer(f)
	got, err := h.resyncCatalog(context.Background())
	if err != nil || got != n || len(f.catalogs[0].products) != n {
		t.Fatalf("n = %d, err %v", got, err)
	}
}

func TestResyncWithRetry(t *testing.T) {
	h, _ := newProductsTestHandler(t)
	f := &fakeSyncer{failN: 2}
	h.SetCatalogSyncer(f)
	if err := h.resyncWithRetry(context.Background(), 5*time.Millisecond, time.Second); err != nil {
		t.Fatalf("fails twice then succeeds: err = %v", err)
	}
	if len(f.catalogs) != 3 {
		t.Fatalf("attempts = %d, want 3", len(f.catalogs))
	}

	f = &fakeSyncer{err: errors.New("down")}
	h.SetCatalogSyncer(f)
	start := time.Now()
	if err := h.resyncWithRetry(context.Background(), 10*time.Millisecond, 50*time.Millisecond); err == nil {
		t.Fatal("always failing: no error")
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("took %v, want about 50ms", d)
	}
	if n := len(f.catalogs); n < 2 || n > 6 {
		t.Fatalf("attempts = %d", n)
	}
}

func TestSettingsSave_ResyncsOnlyOnCatalogChange(t *testing.T) {
	sh, repo := newSettingsTestHandler(t)
	ctx := context.Background()
	var calls int
	var hookErr error
	sh.SetAfterShopSave(func(context.Context) error { calls++; return hookErr })
	put := func(body map[string]any) map[string]string {
		t.Helper()
		rec := call(t, sh.PutSettings, http.MethodPut, "/admin/settings", body, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
		}
		var out map[string]string
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	shop := func(cur string, catalog bool) map[string]any {
		return map[string]any{"catalog_enabled": catalog, "currency": cur, "default_vat_rate_bp": 1800}
	}
	langs := []map[string]any{{"code": "en", "label": "English", "dir": "ltr", "default": true}}

	// First save stores currency and languages: a change.
	put(map[string]any{"shop": shop("MKD", false), "languages": langs})
	if calls != 1 {
		t.Fatalf("initial save: calls = %d", calls)
	}
	// The admin always sends shop; unchanged currency and languages → no resync,
	// even when other shop fields or other keys change.
	put(map[string]any{"shop": shop("MKD", true), "languages": langs, "site": map[string]any{"name": "x"}})
	put(map[string]any{"site": map[string]any{"name": "y"}})
	if calls != 1 {
		t.Fatalf("unchanged: calls = %d", calls)
	}
	// Currency change → resync.
	if out := put(map[string]any{"shop": shop("EUR", true)}); calls != 2 || out["commerce_warning"] != "" {
		t.Fatalf("currency change: calls = %d, out %v", calls, out)
	}
	// Languages change → resync.
	langs = append(langs, map[string]any{"code": "mk", "label": "Македонски", "dir": "ltr"})
	put(map[string]any{"shop": shop("EUR", true), "languages": langs})
	if calls != 3 {
		t.Fatalf("languages change: calls = %d", calls)
	}
	// Resync failure → 200 with a warning, values stored.
	hookErr = errors.New("down")
	out := put(map[string]any{"shop": shop("USD", true)})
	if calls != 4 || out["message"] != "settings saved" ||
		out["commerce_warning"] != "Saved, but the shop could not be updated: down. Run Resync catalog in Shop settings." {
		t.Fatalf("failure: calls = %d, out %v", calls, out)
	}
	if raw, _ := repo.GetSetting(ctx, "shop"); !strings.Contains(raw, `"USD"`) {
		t.Fatalf("stored shop = %s", raw)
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
