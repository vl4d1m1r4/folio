package store_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"folio-commerce/internal/db"
	"folio-commerce/internal/store"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return store.New(d)
}

func strp(s string) *string { return &s }

func TestSellable_FuturePublishedAt(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	// Stored with an offset; normalized to UTC.
	err := st.PutProduct(ctx, store.CatalogProduct{ProductID: 1, Variants: []store.CatalogVariant{
		{VariantID: 10, SKU: "A", Enabled: true, PublishedAt: strp("2027-03-01T10:00:00+01:00")},
		{VariantID: 11, SKU: "B", Enabled: true},
		{VariantID: 12, SKU: "C", Enabled: false, PublishedAt: strp("2020-01-01T00:00:00Z")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	v, err := st.CatalogVariantByID(ctx, 10)
	if err != nil || v.PublishedAt == nil || *v.PublishedAt != "2027-03-01T09:00:00Z" {
		t.Fatalf("v = %+v, err %v", v, err)
	}
	before := time.Date(2027, 3, 1, 8, 59, 59, 0, time.UTC)
	after := time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC)
	if store.Sellable(*v, before) {
		t.Error("sellable before its publish time")
	}
	if !store.Sellable(*v, after) {
		t.Error("not sellable once its publish time has passed")
	}

	draft, _ := st.CatalogVariantByID(ctx, 11)
	if draft.PublishedAt != nil || store.Sellable(*draft, after) {
		t.Errorf("draft = %+v", draft)
	}
	disabled, _ := st.CatalogVariantByID(ctx, 12)
	if store.Sellable(*disabled, after) {
		t.Error("disabled variant is sellable")
	}
	if _, err := st.CatalogVariantByID(ctx, 99); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown: err = %v", err)
	}
}
