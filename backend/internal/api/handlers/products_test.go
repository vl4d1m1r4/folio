package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"

	"folio/internal/config"
	"folio/internal/db"
	"folio/internal/models"
)

func newProductsTestHandler(t *testing.T) (*ProductsHandler, *models.Repository) {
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
	return h, repo
}

func validProduct() models.Product {
	return models.Product{
		Translations: []models.ProductTranslation{{LangCode: "en", Slug: "tee", Title: "Tee"}},
		Options: []models.ProductOption{{Key: "size", Names: map[string]string{"en": "Size"},
			Values: []models.ProductOptionValue{
				{Key: "s", Labels: map[string]string{"en": "S"}},
				{Key: "m", Labels: map[string]string{"en": "M"}},
			}}},
		Variants: []models.ProductVariant{
			{SKU: "TEE-S", PriceMinor: 1000, VATRateBP: 1800, Enabled: true, ValueKeys: []string{"s"}},
			{SKU: "TEE-M", PriceMinor: 1000, VATRateBP: 1800, Enabled: true, ValueKeys: []string{"m"}},
		},
	}
}

func call(t *testing.T, fn echo.HandlerFunc, method, target string, body any, params map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, target, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(req, rec)
	var names, values []string
	for k, v := range params {
		names, values = append(names, k), append(values, v)
	}
	c.SetParamNames(names...)
	c.SetParamValues(values...)
	if err := fn(c); err != nil {
		t.Fatalf("handler error: %v", err)
	}
	return rec
}

func errMsg(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var e ErrorResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	return e.Error
}

func TestCreateProduct_Validation(t *testing.T) {
	h, _ := newProductsTestHandler(t)
	i64 := func(v int64) *int64 { return &v }
	now := time.Now().Add(-time.Hour)
	cases := []struct {
		name string
		mut  func(p *models.Product)
		want string
	}{
		{"no translation", func(p *models.Product) { p.Translations = nil }, "at least one translation is required"},
		{"no title", func(p *models.Product) { p.Translations[0].Title = "" }, `translation "en" requires slug and title`},
		{"no slug", func(p *models.Product) { p.Translations[0].Slug = "" }, `translation "en" requires slug and title`},
		{"no variant", func(p *models.Product) { p.Variants = nil; p.Options = nil }, "at least one variant is required"},
		{"empty sku", func(p *models.Product) { p.Variants[0].SKU = "" }, "every variant needs a unique SKU"},
		{"dup sku", func(p *models.Product) { p.Variants[1].SKU = "TEE-S" }, "every variant needs a unique SKU"},
		{"negative price", func(p *models.Product) { p.Variants[0].PriceMinor = -1 }, "prices cannot be negative"},
		{"negative sale", func(p *models.Product) { p.Variants[0].SalePriceMinor = i64(-1) }, "prices cannot be negative"},
		{"sale equals price", func(p *models.Product) { p.Variants[0].SalePriceMinor = i64(1000) }, "sale price must be lower than the regular price"},
		{"vat too high", func(p *models.Product) { p.Variants[0].VATRateBP = 10001 }, "invalid VAT rate"},
		{"vat negative", func(p *models.Product) { p.Variants[0].VATRateBP = -1 }, "invalid VAT rate"},
		{"missing value key", func(p *models.Product) { p.Variants[0].ValueKeys = nil }, "each variant must pick one value of every option"},
		{"unknown value key", func(p *models.Product) { p.Variants[0].ValueKeys = []string{"xl"} }, "each variant must pick one value of every option"},
		{"two keys one option", func(p *models.Product) { p.Variants[0].ValueKeys = []string{"s", "m"} }, "each variant must pick one value of every option"},
		{"duplicate value key", func(p *models.Product) { p.Options[0].Values[1].Key = "s" }, "option values must be unique"},
		{"value key reused across options", func(p *models.Product) {
			p.Options = append(p.Options, models.ProductOption{Key: "colour",
				Values: []models.ProductOptionValue{{Key: "s"}}})
		}, "option values must be unique"},
		{"option without values", func(p *models.Product) {
			p.Options = append(p.Options, models.ProductOption{Key: "colour"})
		}, "every option needs at least one value"},
		{"same combination", func(p *models.Product) { p.Variants[1].ValueKeys = []string{"s"} }, "two variants have the same options"},
		{"published, none enabled", func(p *models.Product) {
			p.PublishedAt = &now
			p.Variants[0].Enabled, p.Variants[1].Enabled = false, false
		}, "a published product needs at least one enabled variant"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := validProduct()
			tc.mut(&p)
			rec := call(t, h.CreateProduct, http.MethodPost, "/admin/products", p, nil)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
			}
			if got := errMsg(t, rec); got != tc.want {
				t.Errorf("message = %q, want %q", got, tc.want)
			}
		})
	}

	rec := call(t, h.CreateProduct, http.MethodPost, "/admin/products", validProduct(), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("valid product: status = %d, body %s", rec.Code, rec.Body.String())
	}
}

func TestCreateProduct_PublishedNeedsEnabledVariant(t *testing.T) {
	h, _ := newProductsTestHandler(t)
	now := time.Now().Add(-time.Hour)
	p := models.Product{
		PublishedAt:  &now,
		Translations: []models.ProductTranslation{{LangCode: "en", Slug: "mug", Title: "Mug"}},
		Variants:     []models.ProductVariant{{SKU: "MUG", PriceMinor: 500, Enabled: false}},
	}
	rec := call(t, h.CreateProduct, http.MethodPost, "/admin/products", p, nil)
	if rec.Code != http.StatusUnprocessableEntity || errMsg(t, rec) != "a published product needs at least one enabled variant" {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
	p.PublishedAt = nil
	rec = call(t, h.CreateProduct, http.MethodPost, "/admin/products", p, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("draft: status = %d, body %s", rec.Code, rec.Body.String())
	}
}

func createProduct(t *testing.T, h *ProductsHandler, p models.Product) models.Product {
	t.Helper()
	rec := call(t, h.CreateProduct, http.MethodPost, "/admin/products", p, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: status = %d, body %s", rec.Code, rec.Body.String())
	}
	var out models.Product
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func putProduct(t *testing.T, h *ProductsHandler, p models.Product) *httptest.ResponseRecorder {
	t.Helper()
	return call(t, h.UpdateProduct, http.MethodPut, "/admin/products/"+strconv.FormatInt(p.ID, 10), p,
		map[string]string{"id": strconv.FormatInt(p.ID, 10)})
}

func TestUpdateProduct_UnknownValueKey(t *testing.T) {
	h, _ := newProductsTestHandler(t)
	created := createProduct(t, h, validProduct())

	created.Options[0].Values = created.Options[0].Values[:1] // drop "m"; a variant still uses it
	rec := putProduct(t, h, created)
	if rec.Code != http.StatusUnprocessableEntity || errMsg(t, rec) != "each variant must pick one value of every option" {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
}

func TestUpdateProduct_Conflicts(t *testing.T) {
	h, _ := newProductsTestHandler(t)
	a := createProduct(t, h, validProduct())

	other := validProduct()
	other.Translations[0].Slug = "hoodie"
	other.Variants[0].SKU, other.Variants[1].SKU = "HOOD-S", "HOOD-M"
	b := createProduct(t, h, other)

	// Stale updated_at.
	stale := a
	stale.UpdatedAt = a.UpdatedAt.Add(-time.Hour)
	rec := putProduct(t, h, stale)
	if rec.Code != http.StatusConflict || errMsg(t, rec) != staleWriteMessage {
		t.Fatalf("stale: got %d %s", rec.Code, rec.Body.String())
	}

	// SKU used by another product.
	sku := b
	sku.Variants[0].SKU = "TEE-S"
	rec = putProduct(t, h, sku)
	if rec.Code != http.StatusConflict || errMsg(t, rec) != "SKU already used by another product" {
		t.Fatalf("sku: got %d %s", rec.Code, rec.Body.String())
	}

	// Slug used by another product in the same language.
	slug := b
	slug.Variants[0].SKU = "HOOD-S"
	slug.Translations[0].Slug = "tee"
	rec = putProduct(t, h, slug)
	if rec.Code != http.StatusConflict || errMsg(t, rec) != `slug "tee" already used in language "en"` {
		t.Fatalf("slug: got %d %s", rec.Code, rec.Body.String())
	}

	// A fresh stamp still updates.
	ok := a
	ok.Translations[0].Title = "Tee v2"
	if rec = putProduct(t, h, ok); rec.Code != http.StatusOK {
		t.Fatalf("update: got %d %s", rec.Code, rec.Body.String())
	}
}

func TestPublicProducts_CatalogOff(t *testing.T) {
	h, repo := newProductsTestHandler(t)
	now := time.Now().Add(-time.Hour)
	p := validProduct()
	p.PublishedAt = &now
	createProduct(t, h, p)

	type listResp struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	list := func() listResp {
		rec := call(t, h.PublicListProducts, http.MethodGet, "/products?lang=en", nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
		}
		var out listResp
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	get := func() int {
		return call(t, h.PublicGetProduct, http.MethodGet, "/products/tee?lang=en", nil, map[string]string{"slug": "tee"}).Code
	}
	shop := func() map[string]any {
		rec := call(t, h.GetShopConfig, http.MethodGet, "/config/shop", nil, nil)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}

	if l := list(); l.Total != 0 || len(l.Items) != 0 {
		t.Errorf("catalog off: list = %+v", l)
	}
	if code := get(); code != http.StatusNotFound {
		t.Errorf("catalog off: get = %d, want 404", code)
	}
	if s := shop(); s["catalog"] != false || s["commerce"] != false || s["currency"] != "MKD" {
		t.Errorf("catalog off: shop = %v", s)
	}

	if err := repo.SetSetting(context.Background(), "shop", `{"catalog_enabled":true}`); err != nil {
		t.Fatal(err)
	}
	if l := list(); l.Total != 1 || len(l.Items) != 1 {
		t.Errorf("catalog on: list = %+v", l)
	}
	if code := get(); code != http.StatusOK {
		t.Errorf("catalog on: get = %d, want 200", code)
	}
	if s := shop(); s["catalog"] != true || s["currency"] != "MKD" || s["default_vat_rate_bp"] != float64(1800) {
		t.Errorf("catalog on: shop = %v", s)
	}
}

func TestGetShopConfig_InvalidStoredCurrencyFallsBack(t *testing.T) {
	h, repo := newProductsTestHandler(t)
	for stored, want := range map[string]string{"MK": "MKD", "eur": "MKD", "": "MKD", "EUR": "EUR"} {
		if err := repo.SetSetting(context.Background(), "shop",
			`{"catalog_enabled":true,"currency":"`+stored+`","default_vat_rate_bp":1800}`); err != nil {
			t.Fatal(err)
		}
		rec := call(t, h.GetShopConfig, http.MethodGet, "/config/shop", nil, nil)
		var out struct {
			Currency string `json:"currency"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if out.Currency != want {
			t.Errorf("stored %q: currency = %q, want %q", stored, out.Currency, want)
		}
	}
}

func TestGetProductCardConfig(t *testing.T) {
	h, repo := newProductsTestHandler(t)
	rec := call(t, h.GetProductCardConfig, http.MethodGet, "/config/product-card?lang=mk", nil, nil)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("unset: %d %q, want 200 []", rec.Code, rec.Body.String())
	}
	card := `[{"id":"c","type":"product-card","config":{"pad":1},"translations":{"mk":{"pad":2}},
		"children":[{"id":"t","type":"product-title","config":{"tag":"h3"},"translations":{"mk":{"tag":"h4"}}}]}]`
	if err := repo.SetSetting(context.Background(), "product_card", card); err != nil {
		t.Fatal(err)
	}
	rec = call(t, h.GetProductCardConfig, http.MethodGet, "/config/product-card?lang=mk", nil, nil)
	var out []struct {
		Config       map[string]any  `json:"config"`
		Translations json.RawMessage `json:"translations"`
		Children     []struct {
			Config map[string]any `json:"config"`
		} `json:"children"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Config["pad"] != float64(2) || out[0].Translations != nil ||
		out[0].Children[0].Config["tag"] != "h4" {
		t.Errorf("mk card = %s", rec.Body.String())
	}
}
