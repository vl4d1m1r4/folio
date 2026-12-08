package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"folio/internal/commerce"
	"folio/internal/models"
)

type fakeSyncer struct {
	mu       sync.Mutex
	err      error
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
	return f.err
}

func (f *fakeSyncer) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.puts) + len(f.deletes) + len(f.catalogs)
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
	got := buildCatalogProduct(p, []string{"en", "mk"}, "en")
	if got.ProductID != 12 || len(got.Variants) != 1 {
		t.Fatalf("got %+v", got)
	}
	v := got.Variants[0]
	if v.Titles["en"] != "Tee — M" || v.Titles["mk"] != "Маица — M" {
		t.Errorf("titles = %v", v.Titles)
	}
	if v.VariantID != 40 || v.SKU != "TEE-M" || v.PriceMinor != 1000 || v.SalePriceMinor == nil ||
		*v.SalePriceMinor != 900 || v.VATRateBP != 1800 || !v.Enabled || !v.Published {
		t.Errorf("variant = %+v", v)
	}

	// Title falls back to the default language; two options join with " / ".
	p.Translations = p.Translations[:1]
	p.Options = append(p.Options, models.ProductOption{Key: "colour", Values: []models.ProductOptionValue{
		{Key: "red", Labels: map[string]string{"en": "Red", "mk": "Црвена"}},
	}})
	p.Variants[0].ValueKeys = []string{"red", "s"} // stored order differs from option order
	got = buildCatalogProduct(p, []string{"en", "mk"}, "en")
	if got.Variants[0].Titles["mk"] != "Tee — С / Црвена" || got.Variants[0].Titles["en"] != "Tee — S / Red" {
		t.Errorf("titles = %v", got.Variants[0].Titles)
	}

	// Simple product: no suffix. Future or nil publish date: not published.
	future := time.Now().Add(time.Hour)
	p.Options, p.Variants[0].ValueKeys, p.PublishedAt = nil, nil, &future
	got = buildCatalogProduct(p, []string{"en"}, "en")
	if got.Variants[0].Titles["en"] != "Tee" || got.Variants[0].Published {
		t.Errorf("simple future = %+v", got.Variants[0])
	}
	p.PublishedAt = nil
	if buildCatalogProduct(p, []string{"en"}, "en").Variants[0].Published {
		t.Error("draft is published")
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
		if v.Published {
			t.Errorf("draft variant published: %+v", v)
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
	want := `{"error":"Saved, but the shop could not be updated: commerce service unreachable. Run Resync catalog in Shop settings."}` + "\n"
	if rec.Body.String() != want {
		t.Errorf("body = %s", rec.Body.String())
	}
	saved, err := repo.GetProductByID(context.Background(), created.ID)
	if err != nil || saved.Variants[0].PriceMinor != 1500 {
		t.Fatalf("saved = %+v, err %v", saved, err)
	}

	// Create and delete report the same way.
	other := validProduct()
	other.Translations[0].Slug = "hoodie"
	other.Variants[0].SKU, other.Variants[1].SKU = "H-S", "H-M"
	rec = call(t, h.CreateProduct, http.MethodPost, "/admin/products", other, nil)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	id := strconv.FormatInt(created.ID, 10)
	rec = call(t, h.DeleteProduct, http.MethodDelete, "/admin/products/"+id, nil, map[string]string{"id": id})
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if p, _ := repo.GetProductByID(context.Background(), created.ID); p != nil {
		t.Fatal("product not deleted")
	}
}

func TestProducts_NoSyncWhenDisabled(t *testing.T) {
	h, _ := newProductsTestHandler(t)
	f := &fakeSyncer{}
	// No SetCatalogSyncer: commerce is off.
	created := createProduct(t, h, validProduct())
	created.Translations[0].Title = "Tee 2"
	if rec := putProduct(t, h, created); rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
	}
	id := strconv.FormatInt(created.ID, 10)
	if rec := call(t, h.DeleteProduct, http.MethodDelete, "/admin/products/"+id, nil, map[string]string{"id": id}); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
	if f.calls() != 0 {
		t.Fatal("unexpected syncer calls")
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
	if !byID[a.ID].Variants[0].Published || byID[b.ID].Variants[0].Published || len(byID[b.ID].Variants) != 2 {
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

func TestResync_PagesThroughAllProducts(t *testing.T) {
	h, _ := newProductsTestHandler(t)
	for i := range resyncPageSize + 3 {
		p := validProduct()
		p.Translations[0].Slug = "p" + strconv.Itoa(i)
		p.Variants[0].SKU, p.Variants[1].SKU = "S"+strconv.Itoa(i), "M"+strconv.Itoa(i)
		createProduct(t, h, p)
	}
	f := &fakeSyncer{}
	h.SetCatalogSyncer(f)
	n, err := h.resyncCatalog(context.Background())
	if err != nil || n != resyncPageSize+3 || len(f.catalogs[0].products) != n {
		t.Fatalf("n = %d, err %v", n, err)
	}
}

func TestSettingsShopSave_RunsHook(t *testing.T) {
	sh, _ := newSettingsTestHandler(t)
	var calls int
	var hookErr error
	sh.SetAfterShopSave(func(context.Context) error { calls++; return hookErr })

	rec := call(t, sh.PutSettings, http.MethodPut, "/admin/settings", map[string]any{"site": map[string]any{"name": "x"}}, nil)
	if rec.Code != http.StatusOK || calls != 0 {
		t.Fatalf("non-shop save: %d calls %d", rec.Code, calls)
	}
	shop := map[string]any{"shop": map[string]any{"catalog_enabled": true, "currency": "EUR", "default_vat_rate_bp": 1800}}
	rec = call(t, sh.PutSettings, http.MethodPut, "/admin/settings", shop, nil)
	if rec.Code != http.StatusOK || calls != 1 {
		t.Fatalf("shop save: %d calls %d", rec.Code, calls)
	}
	hookErr = errors.New("down")
	rec = call(t, sh.PutSettings, http.MethodPut, "/admin/settings", shop, nil)
	if rec.Code != http.StatusBadGateway ||
		errMsg(t, rec) != "Saved, but the shop could not be updated: down. Run Resync catalog in Shop settings." {
		t.Fatalf("shop save failure: %d %s", rec.Code, rec.Body.String())
	}
}
