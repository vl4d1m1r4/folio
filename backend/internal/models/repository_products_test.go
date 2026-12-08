package models_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"folio/internal/models"
)

func ptr[T any](v T) *T { return &v }

func sampleProduct(slugEN, slugMK string, skuS, skuM string) models.Product {
	return models.Product{
		Translations: []models.ProductTranslation{
			{LangCode: "en", Slug: slugEN, Title: "Tee", Excerpt: "e", Description: "d", MetaTitle: "mt", MetaDescription: "md"},
			{LangCode: "mk", Slug: slugMK, Title: "Маица"},
		},
		Images: []string{"a.webp", "b.webp"},
		Options: []models.ProductOption{{
			Key: "size", Sort: 0, Names: map[string]string{"en": "Size"},
			Values: []models.ProductOptionValue{
				{Key: "s", Sort: 0, Labels: map[string]string{"en": "S"}},
				{Key: "m", Sort: 1, Labels: map[string]string{"en": "M"}},
			},
		}},
		Variants: []models.ProductVariant{
			{SKU: skuS, PriceMinor: 120000, VATRateBP: 1800, Enabled: true, Sort: 0, ValueKeys: []string{"s"}},
			{SKU: skuM, PriceMinor: 130000, SalePriceMinor: ptr(int64(110000)), VATRateBP: 1800, Enabled: true, Sort: 1, ValueKeys: []string{"m"}},
		},
	}
}

func TestProduct_CreateGetRoundTrip(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	in := sampleProduct("tee", "maica", "TS-S", "TS-M")
	id, err := repo.CreateProduct(ctx, in)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := repo.GetProductByID(ctx, id)
	if err != nil || got == nil {
		t.Fatalf("get: %v %v", got, err)
	}
	if !reflect.DeepEqual(got.Translations, in.Translations) {
		t.Errorf("translations = %+v", got.Translations)
	}
	if !reflect.DeepEqual(got.Images, []string{"a.webp", "b.webp"}) {
		t.Errorf("images = %v", got.Images)
	}
	if len(got.Options) != 1 || got.Options[0].Key != "size" || got.Options[0].Names["en"] != "Size" {
		t.Fatalf("options = %+v", got.Options)
	}
	vals := got.Options[0].Values
	if len(vals) != 2 || vals[0].Key != "s" || vals[1].Key != "m" || vals[1].Labels["en"] != "M" {
		t.Errorf("values = %+v", vals)
	}
	if len(got.Variants) != 2 {
		t.Fatalf("variants = %+v", got.Variants)
	}
	s, m := got.Variants[0], got.Variants[1]
	if s.ID == 0 || m.ID == 0 || s.SKU != "TS-S" || m.SKU != "TS-M" {
		t.Errorf("variants = %+v", got.Variants)
	}
	if s.SalePriceMinor != nil {
		t.Errorf("TS-S sale = %v, want nil", *s.SalePriceMinor)
	}
	if m.SalePriceMinor == nil || *m.SalePriceMinor != 110000 {
		t.Errorf("TS-M sale = %v", m.SalePriceMinor)
	}
	if !reflect.DeepEqual(s.ValueKeys, []string{"s"}) || !reflect.DeepEqual(m.ValueKeys, []string{"m"}) {
		t.Errorf("value keys = %v %v", s.ValueKeys, m.ValueKeys)
	}
	if got.CategoryIDs == nil {
		t.Error("CategoryIDs nil")
	}
	if ghost, err := repo.GetProductByID(ctx, 9999); ghost != nil || err != nil {
		t.Errorf("absent = %v %v", ghost, err)
	}
	items, total, err := repo.ListAllProducts(ctx, 10, 0)
	if err != nil || total != 1 || len(items) != 1 {
		t.Errorf("list = %d %d %v", len(items), total, err)
	}
}

func TestUpdateProduct_KeepsVariantIDs(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	id, err := repo.CreateProduct(ctx, sampleProduct("tee", "maica", "TS-S", "TS-M"))
	if err != nil {
		t.Fatal(err)
	}
	cur, _ := repo.GetProductByID(ctx, id)
	sID := cur.Variants[0].ID

	next := *cur
	next.Variants = []models.ProductVariant{
		{ID: sID, SKU: "TS-S", PriceMinor: 125000, VATRateBP: 1800, Enabled: true, ValueKeys: []string{"s"}},
		{SKU: "TS-L", PriceMinor: 140000, VATRateBP: 1800, Enabled: true, Sort: 1, ValueKeys: []string{"m"}},
	}
	if err := repo.UpdateProduct(ctx, next, cur.UpdatedAt.Format("2006-01-02 15:04:05")); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, _ := repo.GetProductByID(ctx, id)
	if len(got.Variants) != 2 {
		t.Fatalf("variants = %+v", got.Variants)
	}
	bySKU := map[string]models.ProductVariant{}
	for _, v := range got.Variants {
		bySKU[v.SKU] = v
	}
	if bySKU["TS-S"].ID != sID || bySKU["TS-S"].PriceMinor != 125000 {
		t.Errorf("TS-S = %+v", bySKU["TS-S"])
	}
	if l, ok := bySKU["TS-L"]; !ok || l.ID == 0 || l.ID == sID {
		t.Errorf("TS-L = %+v", l)
	}
	if _, ok := bySKU["TS-M"]; ok {
		t.Error("TS-M should be gone")
	}
}

func TestUpdateProduct_StaleWrite(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	id, err := repo.CreateProduct(ctx, sampleProduct("tee", "maica", "TS-S", "TS-M"))
	if err != nil {
		t.Fatal(err)
	}
	cur, _ := repo.GetProductByID(ctx, id)
	err = repo.UpdateProduct(ctx, *cur, "2000-01-01 00:00:00")
	if !errors.Is(err, models.ErrStaleWrite) {
		t.Fatalf("want ErrStaleWrite, got %v", err)
	}
}

func TestProduct_DuplicateSKU(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	if _, err := repo.CreateProduct(ctx, sampleProduct("tee", "maica", "TS-S", "TS-M")); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateProduct(ctx, sampleProduct("tee2", "maica2", "TS-S", "X-M")); !errors.Is(err, models.ErrDuplicateSKU) {
		t.Fatalf("create: want ErrDuplicateSKU, got %v", err)
	}

	id2, err := repo.CreateProduct(ctx, sampleProduct("hat", "kapa", "H-S", "H-M"))
	if err != nil {
		t.Fatal(err)
	}
	cur, _ := repo.GetProductByID(ctx, id2)
	next := *cur
	next.IsFeatured = true
	next.Variants = append([]models.ProductVariant(nil), cur.Variants...)
	next.Variants[0].SKU = "TS-S"
	err = repo.UpdateProduct(ctx, next, cur.UpdatedAt.Format("2006-01-02 15:04:05"))
	if !errors.Is(err, models.ErrDuplicateSKU) {
		t.Fatalf("update: want ErrDuplicateSKU, got %v", err)
	}
	after, _ := repo.GetProductByID(ctx, id2)
	if after.IsFeatured || after.Variants[0].SKU != "H-S" {
		t.Errorf("update not rolled back: %+v", after)
	}
}

func TestProductSlugConflictExists(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	id, err := repo.CreateProduct(ctx, sampleProduct("tee", "maica", "TS-S", "TS-M"))
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := repo.ProductSlugConflictExists(ctx, "tee", "en", id+1); !ok {
		t.Error("want conflict for another product")
	}
	if ok, _ := repo.ProductSlugConflictExists(ctx, "tee", "en", id); ok {
		t.Error("want no conflict excluding own id")
	}
	if ok, _ := repo.ProductSlugConflictExists(ctx, "tee", "mk", id+1); ok {
		t.Error("want no conflict in other lang")
	}
}
