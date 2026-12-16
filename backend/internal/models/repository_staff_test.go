package models_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"folio/internal/models"
)

func sampleStaff(calendarID int64) models.Staff {
	return models.Staff{
		CalendarID: calendarID,
		Active:     true,
		Image:      "a.webp",
		Sort:       1,
		Translations: []models.StaffTranslation{
			{LangCode: "en", Name: "Ana", Description: "Therapist"},
			{LangCode: "mk", Name: "Ана", Description: "Терапевт"},
		},
	}
}

func TestStaff_CRUDAndTranslations(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()

	id, err := repo.CreateStaff(ctx, sampleStaff(7))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := repo.GetStaff(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.ID != id || got.CalendarID != 7 || !got.Active || got.Image != "a.webp" || got.Sort != 1 {
		t.Errorf("got %+v", got)
	}
	if !reflect.DeepEqual(got.Translations, sampleStaff(7).Translations) {
		t.Errorf("translations = %+v", got.Translations)
	}

	// Update replaces translations: mk dropped, en changed.
	upd := *got
	upd.CalendarID = 8
	upd.Active = false
	upd.Image = ""
	upd.Translations = []models.StaffTranslation{{LangCode: "en", Name: "Ana B", Description: ""}}
	if err := repo.UpdateStaff(ctx, upd); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, err = repo.GetStaff(ctx, id)
	if err != nil {
		t.Fatalf("get after update: %v", err)
	}
	if got.CalendarID != 8 || got.Active || got.Image != "" {
		t.Errorf("after update %+v", got)
	}
	if !reflect.DeepEqual(got.Translations, upd.Translations) {
		t.Errorf("translations after update = %+v", got.Translations)
	}

	// List orders by sort, then id.
	id2, err := repo.CreateStaff(ctx, models.Staff{CalendarID: 9, Active: true, Sort: 0,
		Translations: []models.StaffTranslation{{LangCode: "en", Name: "Bo"}}})
	if err != nil {
		t.Fatalf("create 2: %v", err)
	}
	list, err := repo.ListStaff(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 || list[0].ID != id2 || list[1].ID != id {
		t.Fatalf("list = %+v", list)
	}
	if list[1].Translations[0].Name != "Ana B" {
		t.Errorf("list translations = %+v", list[1].Translations)
	}

	byCal, err := repo.StaffByCalendar(ctx)
	if err != nil {
		t.Fatalf("by calendar: %v", err)
	}
	if len(byCal) != 2 || byCal[8].ID != id || byCal[9].ID != id2 {
		t.Errorf("by calendar = %+v", byCal)
	}

	if err := repo.DeleteStaff(ctx, id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := repo.GetStaff(ctx, id); !errors.Is(err, models.ErrNotFound) {
		t.Errorf("get deleted: want ErrNotFound, got %v", err)
	}
	if err := repo.DeleteStaff(ctx, id); !errors.Is(err, models.ErrNotFound) {
		t.Errorf("delete missing: want ErrNotFound, got %v", err)
	}
	if err := repo.UpdateStaff(ctx, upd); !errors.Is(err, models.ErrNotFound) {
		t.Errorf("update missing: want ErrNotFound, got %v", err)
	}
}

func TestStaff_DuplicateCalendar(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	if _, err := repo.CreateStaff(ctx, sampleStaff(7)); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := repo.CreateStaff(ctx, sampleStaff(7)); !errors.Is(err, models.ErrDuplicate) {
		t.Fatalf("create dup: want ErrDuplicate, got %v", err)
	}
	id2, err := repo.CreateStaff(ctx, sampleStaff(8))
	if err != nil {
		t.Fatalf("create 2: %v", err)
	}
	s := sampleStaff(7)
	s.ID = id2
	if err := repo.UpdateStaff(ctx, s); !errors.Is(err, models.ErrDuplicate) {
		t.Fatalf("update dup: want ErrDuplicate, got %v", err)
	}
}

func TestListPublicStaff_ActiveOnlyWithFallback(t *testing.T) {
	database := openTestDB(t)
	repo := models.NewRepository(database)
	ctx := context.Background()

	a := sampleStaff(1) // en + mk, active
	if _, err := repo.CreateStaff(ctx, a); err != nil {
		t.Fatal(err)
	}
	inactive := sampleStaff(2)
	inactive.Active = false
	if _, err := repo.CreateStaff(ctx, inactive); err != nil {
		t.Fatal(err)
	}
	// sq has a description but a blank name: the name falls back to mk.
	b := models.Staff{CalendarID: 3, Active: true, Sort: 5, Image: "b.webp", Translations: []models.StaffTranslation{
		{LangCode: "mk", Name: "Бојан", Description: "Масер"},
		{LangCode: "sq", Name: "", Description: "Masazhist"},
	}}
	if _, err := repo.CreateStaff(ctx, b); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO media_files (filename, original_name, mime_type, size_bytes, thumb_filename, width, height)
		VALUES ('b.webp', 'b.jpg', 'image/webp', 1, 'b-thumb.webp', 800, 600)`); err != nil {
		t.Fatalf("insert media: %v", err)
	}

	list, err := repo.ListPublicStaff(ctx, "sq", "mk")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("want 2 active, got %+v", list)
	}
	if list[0].CalendarID != 1 || list[0].Name != "Ана" || list[0].Description != "Терапевт" {
		t.Errorf("first = %+v", list[0])
	}
	if list[0].Image == nil || list[0].Image.Src != "a.webp" {
		t.Errorf("first image = %+v", list[0].Image)
	}
	if list[1].CalendarID != 3 || list[1].Name != "Бојан" || list[1].Description != "Masazhist" {
		t.Errorf("second = %+v", list[1])
	}
	if list[1].Image == nil || list[1].Image.Thumb != "b-thumb.webp" || list[1].Image.Width != 800 {
		t.Errorf("second image = %+v", list[1].Image)
	}

	// No image → nil.
	c := models.Staff{CalendarID: 4, Active: true, Sort: 9, Translations: []models.StaffTranslation{{LangCode: "mk", Name: "Ц"}}}
	if _, err := repo.CreateStaff(ctx, c); err != nil {
		t.Fatal(err)
	}
	list, err = repo.ListPublicStaff(ctx, "mk", "mk")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[2].Image != nil {
		t.Errorf("no-image staff = %+v", list[len(list)-1])
	}
}

func TestProductIDsUsingCalendar(t *testing.T) {
	database := openTestDB(t)
	repo := models.NewRepository(database)
	ctx := context.Background()
	p1, err := repo.CreateProduct(ctx, sampleProduct("a", "a", "A-S", "A-M"))
	if err != nil {
		t.Fatal(err)
	}
	p2, err := repo.CreateProduct(ctx, sampleProduct("b", "b", "B-S", "B-M"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO product_calendars (product_id, calendar_id) VALUES (?, 5), (?, 5), (?, 6)`, p2, p1, p1); err != nil {
		t.Fatalf("insert: %v", err)
	}
	ids, err := repo.ProductIDsUsingCalendar(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ids, []int64{p1, p2}) {
		t.Errorf("ids = %v", ids)
	}
	ids, err = repo.ProductIDsUsingCalendar(ctx, 99)
	if err != nil || len(ids) != 0 {
		t.Errorf("none: %v %v", ids, err)
	}
}
