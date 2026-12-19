package models_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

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
	items, total, err := repo.ListAllProducts(ctx, 10, 0, 0)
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

func TestUpdateProduct_StaleWriteLeavesDataUnchanged(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	id, err := repo.CreateProduct(ctx, sampleProduct("tee", "maica", "TS-S", "TS-M"))
	if err != nil {
		t.Fatal(err)
	}
	orig, _ := repo.GetProductByID(ctx, id)

	next := *orig
	next.IsFeatured = true
	next.Translations = []models.ProductTranslation{{LangCode: "en", Slug: "tee2", Title: "Changed"}}
	next.Images = []string{"z.webp"}
	next.Variants = []models.ProductVariant{
		{ID: orig.Variants[0].ID, SKU: "NEW-S", PriceMinor: 1, VATRateBP: 0, Enabled: false, ValueKeys: []string{"s"}},
	}
	if err := repo.UpdateProduct(ctx, next, "2000-01-01 00:00:00"); !errors.Is(err, models.ErrStaleWrite) {
		t.Fatalf("want ErrStaleWrite, got %v", err)
	}
	got, err := repo.GetProductByID(ctx, id)
	if err != nil || got == nil {
		t.Fatalf("get: %v %v", got, err)
	}
	if !reflect.DeepEqual(got, orig) {
		t.Errorf("product changed by a rejected update:\n got  %+v\n want %+v", got, orig)
	}
}

func TestUpdateProduct_ForeignVariantIDNotHijacked(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	aID, err := repo.CreateProduct(ctx, sampleProduct("tee", "maica", "TS-S", "TS-M"))
	if err != nil {
		t.Fatal(err)
	}
	bID, err := repo.CreateProduct(ctx, sampleProduct("hat", "kapa", "H-S", "H-M"))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := repo.GetProductByID(ctx, aID)
	bBefore, _ := repo.GetProductByID(ctx, bID)
	foreign := bBefore.Variants[0].ID

	next := *a
	next.Variants = []models.ProductVariant{
		{ID: a.Variants[0].ID, SKU: "TS-S", PriceMinor: 120000, VATRateBP: 1800, Enabled: true, ValueKeys: []string{"s"}},
		{ID: foreign, SKU: "TS-X", PriceMinor: 1, VATRateBP: 0, Enabled: true, Sort: 1, ValueKeys: []string{"m"}},
	}
	if err := repo.UpdateProduct(ctx, next, a.UpdatedAt.Format("2006-01-02 15:04:05")); err != nil {
		t.Fatalf("update: %v", err)
	}

	gotA, _ := repo.GetProductByID(ctx, aID)
	var x *models.ProductVariant
	for i := range gotA.Variants {
		if gotA.Variants[i].SKU == "TS-X" {
			x = &gotA.Variants[i]
		}
	}
	if x == nil {
		t.Fatalf("TS-X not inserted on A: %+v", gotA.Variants)
	}
	if x.ID == 0 || x.ID == foreign {
		t.Errorf("TS-X id = %d, want a new id (foreign %d)", x.ID, foreign)
	}
	bAfter, _ := repo.GetProductByID(ctx, bID)
	if !reflect.DeepEqual(bAfter.Variants, bBefore.Variants) {
		t.Errorf("B's variants changed:\n got  %+v\n want %+v", bAfter.Variants, bBefore.Variants)
	}
}

func TestUpdateProduct_RemovesDroppedTranslation(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	id, err := repo.CreateProduct(ctx, sampleProduct("tee", "maica", "TS-S", "TS-M"))
	if err != nil {
		t.Fatal(err)
	}
	cur, _ := repo.GetProductByID(ctx, id)
	next := *cur
	next.Translations = []models.ProductTranslation{cur.Translations[0]} // drop "mk"
	if err := repo.UpdateProduct(ctx, next, cur.UpdatedAt.Format("2006-01-02 15:04:05")); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, _ := repo.GetProductByID(ctx, id)
	if len(got.Translations) != 1 || got.Translations[0].LangCode != "en" {
		t.Errorf("translations = %+v, want only en", got.Translations)
	}
	if conflict, _ := repo.ProductSlugConflictExists(ctx, "maica", "mk", 0); conflict {
		t.Error("dropped mk slug still in use")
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

func publishedSample(t *testing.T, repo *models.Repository, slugEN, slugMK, skuA, skuB string) int64 {
	t.Helper()
	p := sampleProduct(slugEN, slugMK, skuA, skuB)
	past := time.Now().Add(-time.Hour)
	p.PublishedAt = &past
	id, err := repo.CreateProduct(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestListPublishedProducts_FiltersAndPrices(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	p1 := publishedSample(t, repo, "tee", "maica", "TS-S", "TS-M")
	if _, err := repo.CreateProduct(ctx, sampleProduct("draft", "nacrt", "D-S", "D-M")); err != nil {
		t.Fatal(err)
	}
	p3 := sampleProduct("hoodie", "duks", "H-S", "H-M")
	past := time.Now().Add(-time.Hour)
	p3.PublishedAt = &past
	p3.Options = nil
	p3.Variants = []models.ProductVariant{
		{SKU: "H-OFF", PriceMinor: 10000, Enabled: false, Sort: 0},
		{SKU: "H-ON", PriceMinor: 50000, Enabled: true, Sort: 1},
	}
	p3id, err := repo.CreateProduct(ctx, p3)
	if err != nil {
		t.Fatal(err)
	}

	catID, err := repo.CreateProductCategory(ctx, models.ProductCategory{
		Translations: []models.ProductCategoryTranslation{{LangCode: "en", Slug: "shirts", Name: "Shirts"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cur, _ := repo.GetProductByID(ctx, p1)
	cur.CategoryIDs = []int64{catID}
	if err := repo.UpdateProduct(ctx, *cur, cur.UpdatedAt.Format("2006-01-02 15:04:05")); err != nil {
		t.Fatal(err)
	}

	items, total, err := repo.ListPublishedProducts(ctx, "en", "en", "", 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("total=%d items=%d", total, len(items))
	}
	var one, three *models.PublicProduct
	for i := range items {
		switch items[i].ID {
		case p1:
			one = &items[i]
		case p3id:
			three = &items[i]
		}
	}
	if one == nil || three == nil {
		t.Fatalf("items = %+v", items)
	}
	if one.PriceMinMinor != 110000 || one.PriceMaxMinor != 120000 || one.RegularMinMinor != 120000 || !one.OnSale {
		t.Errorf("prices = %d %d %d %v", one.PriceMinMinor, one.PriceMaxMinor, one.RegularMinMinor, one.OnSale)
	}
	if len(three.Variants) != 1 || three.Variants[0].SKU != "H-ON" || three.PriceMinMinor != 50000 || three.OnSale {
		t.Errorf("three = %+v", three)
	}

	filtered, ftotal, err := repo.ListPublishedProducts(ctx, "en", "en", "shirts", 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	if ftotal != 1 || len(filtered) != 1 || filtered[0].ID != p1 {
		t.Errorf("filtered = %+v total=%d", filtered, ftotal)
	}
	if len(filtered[0].Categories) != 1 || filtered[0].Categories[0].Slug != "shirts" {
		t.Errorf("categories = %+v", filtered[0].Categories)
	}
}

func TestPublicProduct_OptionLabelFallback(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	publishedSample(t, repo, "tee", "maica", "TS-S", "TS-M")
	got, err := repo.GetPublishedProductBySlug(ctx, "maica", "mk", "en")
	if err != nil || got == nil {
		t.Fatalf("get: %v %v", got, err)
	}
	if got.LangCode != "mk" || got.Title != "Маица" {
		t.Errorf("product = %+v", got)
	}
	if len(got.Options) != 1 || got.Options[0].Name != "Size" || got.Options[0].Values[0].Label != "S" {
		t.Errorf("options = %+v", got.Options)
	}
	if none, err := repo.GetPublishedProductBySlug(ctx, "maica", "en", "en"); none != nil || err != nil {
		t.Errorf("wrong-lang slug = %v %v", none, err)
	}
}

func TestPublicProduct_ImagesResolveVariants(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	if _, err := repo.CreateMediaFile(ctx, models.MediaFile{
		Filename: "a.webp", OriginalName: "a.webp", MimeType: "image/webp", SizeBytes: 1,
		Width: 1200, Height: 800, ThumbFilename: "a-thumb.webp", OGFilename: "a-og.jpg",
	}); err != nil {
		t.Fatal(err)
	}
	publishedSample(t, repo, "tee", "maica", "TS-S", "TS-M")
	got, err := repo.GetPublishedProductBySlug(ctx, "tee", "en", "en")
	if err != nil || got == nil {
		t.Fatalf("get: %v %v", got, err)
	}
	want := models.CoverImage{Src: "a.webp", Thumb: "a-thumb.webp", OG: "a-og.jpg", Width: 1200, Height: 800}
	if len(got.Images) != 2 || got.Images[0] != want {
		t.Errorf("images = %+v", got.Images)
	}
	if got.Images[1] != (models.CoverImage{Src: "b.webp"}) {
		t.Errorf("unresolved image = %+v", got.Images[1])
	}
}

func TestDeleteProductCategory_KeepsProducts(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	catID, err := repo.CreateProductCategory(ctx, models.ProductCategory{
		Translations: []models.ProductCategoryTranslation{{LangCode: "en", Slug: "shirts", Name: "Shirts"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p := sampleProduct("tee", "maica", "TS-S", "TS-M")
	past := time.Now().Add(-time.Hour)
	p.PublishedAt = &past
	p.CategoryIDs = []int64{catID}
	id, err := repo.CreateProduct(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteProductCategory(ctx, catID); err != nil {
		t.Fatal(err)
	}
	items, total, err := repo.ListPublishedProducts(ctx, "en", "en", "", 10, 0)
	if err != nil || total != 1 || len(items) != 1 || len(items[0].Categories) != 0 {
		t.Fatalf("items=%+v total=%d err=%v", items, total, err)
	}
	got, _ := repo.GetProductByID(ctx, id)
	if len(got.CategoryIDs) != 0 {
		t.Errorf("category ids = %v", got.CategoryIDs)
	}
}

func TestProductCategories_CRUDAndSlugs(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	id, err := repo.CreateProductCategory(ctx, models.ProductCategory{Sort: 2, Translations: []models.ProductCategoryTranslation{
		{LangCode: "en", Slug: "shirts", Name: "Shirts"}, {LangCode: "mk", Slug: "maici", Name: "Маици"}}})
	if err != nil {
		t.Fatal(err)
	}
	id2, _ := repo.CreateProductCategory(ctx, models.ProductCategory{Sort: 1, Translations: []models.ProductCategoryTranslation{
		{LangCode: "en", Slug: "hats", Name: "Hats"}}})
	list, err := repo.ListProductCategories(ctx)
	if err != nil || len(list) != 2 || list[0].ID != id2 || len(list[1].Translations) != 2 {
		t.Fatalf("list = %+v %v", list, err)
	}
	if ok, _ := repo.ProductCategorySlugConflictExists(ctx, "shirts", "en", id2); !ok {
		t.Error("want conflict")
	}
	if ok, _ := repo.ProductCategorySlugConflictExists(ctx, "shirts", "en", id); ok {
		t.Error("want no conflict for self")
	}
	if err := repo.UpdateProductCategory(ctx, models.ProductCategory{ID: id, Sort: 5, Translations: []models.ProductCategoryTranslation{
		{LangCode: "en", Slug: "tees", Name: "Tees"}}}); err != nil {
		t.Fatal(err)
	}
	list, _ = repo.ListProductCategories(ctx)
	if list[1].ID != id || list[1].Sort != 5 || len(list[1].Translations) != 1 || list[1].Translations[0].Slug != "tees" {
		t.Errorf("after update = %+v", list)
	}
	pub, err := repo.ListPublicProductCategories(ctx, "mk")
	if err != nil || len(pub) != 0 {
		t.Errorf("mk public = %+v %v", pub, err)
	}
	pub, _ = repo.ListPublicProductCategories(ctx, "en")
	if len(pub) != 2 || pub[0].Slug != "hats" {
		t.Errorf("en public = %+v", pub)
	}
}

func TestProductCategories_ReorderCountsAndFilter(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	mk := func(slug string) int64 {
		id, err := repo.CreateProductCategory(ctx, models.ProductCategory{Translations: []models.ProductCategoryTranslation{
			{LangCode: "en", Slug: slug, Name: slug}}})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	a, b, c := mk("a"), mk("b"), mk("c")
	order := func() []int64 {
		list, err := repo.ListProductCategories(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for _, x := range list {
			ids = append(ids, x.ID)
		}
		return ids
	}
	if got := order(); fmt.Sprint(got) != fmt.Sprint([]int64{a, b, c}) {
		t.Fatalf("new categories not appended: %v", got)
	}
	if err := repo.ReorderProductCategories(ctx, []int64{c, a, b}); err != nil {
		t.Fatal(err)
	}
	if got := order(); fmt.Sprint(got) != fmt.Sprint([]int64{c, a, b}) {
		t.Fatalf("after reorder: %v", got)
	}
	// A new one still goes last.
	d := mk("d")
	if got := order(); got[3] != d {
		t.Fatalf("new after reorder: %v", got)
	}
	for _, bad := range [][]int64{{c, a, b}, {c, a, b, d, d}, {c, a, b, 999}, {c, a, b, d, 999}} {
		if err := repo.ReorderProductCategories(ctx, bad); !errors.Is(err, models.ErrCategoryOrderStale) {
			t.Errorf("reorder %v: err = %v, want stale", bad, err)
		}
	}
	if got := order(); fmt.Sprint(got) != fmt.Sprint([]int64{c, a, b, d}) {
		t.Fatalf("a rejected reorder changed the order: %v", got)
	}

	p := sampleProduct("tee", "maica", "TS-S", "TS-M")
	p.CategoryIDs = []int64{a, b}
	if _, err := repo.CreateProduct(ctx, p); err != nil {
		t.Fatal(err)
	}
	p2 := sampleProduct("cap", "kapa", "CAP-S", "CAP-M")
	p2.CategoryIDs = []int64{a}
	if _, err := repo.CreateProduct(ctx, p2); err != nil {
		t.Fatal(err)
	}
	list, _ := repo.ListProductCategories(ctx)
	counts := map[int64]int{}
	for _, x := range list {
		counts[x.ID] = x.ProductCount
	}
	if counts[a] != 2 || counts[b] != 1 || counts[c] != 0 {
		t.Errorf("counts = %v", counts)
	}
	if items, total, err := repo.ListAllProducts(ctx, 10, 0, b); err != nil || total != 1 || len(items) != 1 || items[0].Translations[0].Slug != "tee" {
		t.Errorf("filter b: total=%d items=%d err=%v", total, len(items), err)
	}
	if _, total, _ := repo.ListAllProducts(ctx, 10, 0, a); total != 2 {
		t.Errorf("filter a: total=%d", total)
	}
	if _, total, _ := repo.ListAllProducts(ctx, 10, 0, 0); total != 2 {
		t.Errorf("no filter: total=%d", total)
	}
}

func bookableProduct(slug, sku string) models.Product {
	return models.Product{
		Translations: []models.ProductTranslation{{LangCode: "en", Slug: slug, Title: "Session"}},
		Variants:     []models.ProductVariant{{SKU: sku, PriceMinor: 120000, VATRateBP: 1800, Enabled: true}},
		Booking: &models.ProductBooking{DurationMin: 50, IntervalMin: 30, BufferAfterMin: 10, ChoosePerson: true,
			Calendars: []models.ProductCalendar{{CalendarID: 2, FeeMinor: 0}, {CalendarID: 1, FeeMinor: 30000}}},
	}
}

func TestProductBooking_RoundTrip(t *testing.T) {
	database := openTestDB(t)
	repo := models.NewRepository(database)
	ctx := context.Background()

	// An ordinary product has no booking.
	plain, err := repo.CreateProduct(ctx, sampleProduct("tee", "maica", "TS-S", "TS-M"))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.GetProductByID(ctx, plain); got.Booking != nil {
		t.Fatalf("plain booking = %+v", got.Booking)
	}

	in := bookableProduct("session", "S50")
	id, err := repo.CreateProduct(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetProductByID(ctx, id)
	if err != nil || got == nil {
		t.Fatalf("get: %v %v", got, err)
	}
	if !reflect.DeepEqual(got.Booking, in.Booking) {
		t.Fatalf("booking = %+v, want %+v", got.Booking, in.Booking)
	}

	// Update: new settings, calendars reordered and one replaced.
	got.Booking = &models.ProductBooking{DurationMin: 30, IntervalMin: 15, BufferAfterMin: 0,
		Calendars: []models.ProductCalendar{{CalendarID: 3, FeeMinor: 500}, {CalendarID: 2, FeeMinor: 100}}}
	if err := repo.UpdateProduct(ctx, *got, got.UpdatedAt.UTC().Format("2006-01-02 15:04:05")); err != nil {
		t.Fatal(err)
	}
	upd, _ := repo.GetProductByID(ctx, id)
	if !reflect.DeepEqual(upd.Booking, got.Booking) {
		t.Fatalf("updated booking = %+v, want %+v", upd.Booking, got.Booking)
	}

	// Booking nil removes the rows of both tables.
	upd.Booking = nil
	if err := repo.UpdateProduct(ctx, *upd, upd.UpdatedAt.UTC().Format("2006-01-02 15:04:05")); err != nil {
		t.Fatal(err)
	}
	if again, _ := repo.GetProductByID(ctx, id); again.Booking != nil {
		t.Fatalf("booking after removal = %+v", again.Booking)
	}
	var nb, nc int
	_ = database.QueryRow(`SELECT COUNT(*) FROM product_booking WHERE product_id = ?`, id).Scan(&nb)
	_ = database.QueryRow(`SELECT COUNT(*) FROM product_calendars WHERE product_id = ?`, id).Scan(&nc)
	if nb != 0 || nc != 0 {
		t.Errorf("rows left: product_booking %d, product_calendars %d", nb, nc)
	}
}
