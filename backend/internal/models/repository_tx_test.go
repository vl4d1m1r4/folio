package models_test

import (
	"context"
	"errors"
	"testing"

	"folio/internal/models"
)

func txTestPage(slug string) models.Page {
	return models.Page{Translations: []models.PageTranslation{{LangCode: "en", Slug: slug, Title: "T"}}}
}

func TestInTxCommits(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	var id int64
	err := repo.InTx(ctx, func(tx *models.Repository) error {
		var err error
		id, err = tx.CreatePage(ctx, txTestPage("committed"))
		return err
	})
	if err != nil {
		t.Fatalf("InTx: %v", err)
	}
	if _, err := repo.GetPageByID(ctx, id); err != nil {
		t.Fatalf("page not readable after commit: %v", err)
	}
}

func TestInTxRollsBack(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	boom := errors.New("boom")
	err := repo.InTx(ctx, func(tx *models.Repository) error {
		if _, err := tx.CreatePage(ctx, txTestPage("rolled-back")); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	_, total, err := repo.ListAllPages(ctx, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 0 {
		t.Fatalf("total pages = %d, want 0", total)
	}
}

func TestInTxNestedJoinsOuter(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	boom := errors.New("boom")
	err := repo.InTx(ctx, func(tx *models.Repository) error {
		if _, err := tx.CreateProduct(ctx, sampleProduct("nested", "vgneden", "N-S", "N-M")); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	_, total, err := repo.ListAllProducts(ctx, 10, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 0 {
		t.Fatalf("total products = %d, want 0", total)
	}
}

func TestGetSettingRow(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	if _, _, ok, err := repo.GetSettingRow(ctx, "nope"); err != nil || ok {
		t.Fatalf("missing key: ok=%v err=%v, want ok=false", ok, err)
	}
	if err := repo.SetSetting(ctx, "k", "v"); err != nil {
		t.Fatal(err)
	}
	v, at, ok, err := repo.GetSettingRow(ctx, "k")
	if err != nil || !ok || v != "v" || at == "" {
		t.Fatalf("row = %q %q %v %v", v, at, ok, err)
	}
	if err := repo.DeleteSetting(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, _ := repo.GetSettingRow(ctx, "k"); ok {
		t.Fatal("setting still present after DeleteSetting")
	}
}
