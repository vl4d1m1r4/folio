package models_test

import (
	"context"
	"testing"
	"time"

	"folio/internal/models"
)

func TestChangeSetCreateGetList(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()

	if cs, err := repo.GetChangeSet(ctx, "cs_missing"); err != nil || cs != nil {
		t.Fatalf("missing set: got %+v, %v", cs, err)
	}
	if err := repo.CreateChangeSet(ctx, models.ChangeSet{ID: "cs_a", Label: "first", Owner: "pat:1", UserID: 1}); err != nil {
		t.Fatalf("create a: %v", err)
	}
	if err := repo.CreateChangeSet(ctx, models.ChangeSet{ID: "cs_b", Label: "second", Owner: "grant:2", Kind: "undo", Undoes: "cs_a"}); err != nil {
		t.Fatalf("create b: %v", err)
	}
	if _, err := repo.RecordEntityBefore(ctx, "cs_a", "setting", "k", []byte(`1`), true); err != nil {
		t.Fatalf("record: %v", err)
	}

	cs, err := repo.GetChangeSet(ctx, "cs_a")
	if err != nil || cs == nil {
		t.Fatalf("get a: %+v, %v", cs, err)
	}
	if cs.Label != "first" || cs.Owner != "pat:1" || cs.UserID != 1 || cs.Kind != "agent" ||
		cs.Status != "open" || cs.Entities != 1 || cs.ClosedAt != nil || cs.CreatedAt.IsZero() {
		t.Fatalf("get a: %+v", cs)
	}
	b, _ := repo.GetChangeSet(ctx, "cs_b")
	if b.Kind != "undo" || b.Undoes != "cs_a" || b.UserID != 0 {
		t.Fatalf("get b: %+v", b)
	}

	list, total, err := repo.ListChangeSets(ctx, "", 10, 0)
	if err != nil || total != 2 || len(list) != 2 {
		t.Fatalf("list all: %d/%d, %v", len(list), total, err)
	}
	list, total, err = repo.ListChangeSets(ctx, "pat:1", 10, 0)
	if err != nil || total != 1 || len(list) != 1 || list[0].ID != "cs_a" || list[0].Entities != 1 {
		t.Fatalf("list owner: %+v, %d, %v", list, total, err)
	}
	list, total, _ = repo.ListChangeSets(ctx, "", 1, 1)
	if total != 2 || len(list) != 1 {
		t.Fatalf("list page: %d/%d", len(list), total)
	}

	if err := repo.MarkChangeSetUndone(ctx, "cs_a", "cs_b"); err != nil {
		t.Fatalf("mark undone: %v", err)
	}
	if err := repo.CloseChangeSet(ctx, "cs_a"); err != nil {
		t.Fatalf("close: %v", err)
	}
	cs, _ = repo.GetChangeSet(ctx, "cs_a")
	if cs.UndoneBy != "cs_b" || cs.Status != "closed" || cs.ClosedAt == nil {
		t.Fatalf("after close: %+v", cs)
	}
}

func TestRecordEntityBeforeFirstOnly(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	if err := repo.CreateChangeSet(ctx, models.ChangeSet{ID: "cs_x", Label: "x", Owner: "pat:1"}); err != nil {
		t.Fatal(err)
	}

	first, err := repo.RecordEntityBefore(ctx, "cs_x", "page", "5", []byte(`{"v":1}`), true)
	if err != nil || !first {
		t.Fatalf("first record: %v, %v", first, err)
	}
	first, err = repo.RecordEntityBefore(ctx, "cs_x", "page", "5", []byte(`{"v":2}`), true)
	if err != nil || first {
		t.Fatalf("second record: first=%v, %v", first, err)
	}
	first, err = repo.RecordEntityBefore(ctx, "cs_x", "media", "a.jpg", nil, false)
	if err != nil || !first {
		t.Fatalf("media record: %v, %v", first, err)
	}
	if err := repo.SetEntityAfterHash(ctx, "cs_x", "page", "5", "h1"); err != nil {
		t.Fatal(err)
	}

	ents, err := repo.ListChangeEntities(ctx, "cs_x")
	if err != nil || len(ents) != 2 {
		t.Fatalf("entities: %+v, %v", ents, err)
	}
	p := ents[0]
	if p.Type != "page" || p.Key != "5" || string(p.Before) != `{"v":1}` || !p.BeforeExists || p.AfterHash != "h1" || p.Seq != 1 {
		t.Fatalf("page entity: %+v", p)
	}
	m := ents[1]
	if m.Type != "media" || m.Before != nil || m.BeforeExists || m.Seq != 2 {
		t.Fatalf("media entity: %+v", m)
	}
}

func TestCloseIdleAndPurge(t *testing.T) {
	database := openTestDB(t)
	repo := models.NewRepository(database)
	ctx := context.Background()
	for _, id := range []string{"cs_old", "cs_idle", "cs_busy"} {
		if err := repo.CreateChangeSet(ctx, models.ChangeSet{ID: id, Label: id, Owner: "pat:1"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.RecordEntityBefore(ctx, "cs_old", "setting", "k", []byte(`1`), true); err != nil {
		t.Fatal(err)
	}
	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := database.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`UPDATE change_sets SET created_at = datetime('now','-100 days'), last_write_at = datetime('now','-100 days') WHERE id = 'cs_old'`)
	mustExec(`UPDATE change_sets SET last_write_at = datetime('now','-31 minutes') WHERE id = 'cs_idle'`)

	n, err := repo.CloseIdleChangeSets(ctx, time.Now().Add(-30*time.Minute))
	if err != nil || n != 2 {
		t.Fatalf("close idle: %d, %v", n, err)
	}
	for id, want := range map[string]string{"cs_old": "closed", "cs_idle": "closed", "cs_busy": "open"} {
		cs, _ := repo.GetChangeSet(ctx, id)
		if cs.Status != want {
			t.Fatalf("%s: status %q, want %q", id, cs.Status, want)
		}
	}
	if n, _ := repo.CloseIdleChangeSets(ctx, time.Now().Add(-30*time.Minute)); n != 0 {
		t.Fatalf("second close: %d", n)
	}

	n, err = repo.PurgeChangeSets(ctx, time.Now().AddDate(0, 0, -90))
	if err != nil || n != 1 {
		t.Fatalf("purge: %d, %v", n, err)
	}
	if cs, _ := repo.GetChangeSet(ctx, "cs_old"); cs != nil {
		t.Fatal("cs_old survived purge")
	}
	var left int
	database.QueryRow(`SELECT COUNT(*) FROM change_set_entities`).Scan(&left)
	if left != 0 {
		t.Fatalf("entity rows not cascaded: %d", left)
	}
	if cs, _ := repo.GetChangeSet(ctx, "cs_busy"); cs == nil {
		t.Fatal("cs_busy purged")
	}
}

func TestTouchChangeSet(t *testing.T) {
	database := openTestDB(t)
	repo := models.NewRepository(database)
	ctx := context.Background()
	if err := repo.CreateChangeSet(ctx, models.ChangeSet{ID: "cs_t", Label: "t", Owner: "pat:1"}); err != nil {
		t.Fatal(err)
	}
	database.Exec(`UPDATE change_sets SET last_write_at = datetime('now','-1 hour') WHERE id = 'cs_t'`)
	if err := repo.TouchChangeSet(ctx, "cs_t"); err != nil {
		t.Fatal(err)
	}
	cs, _ := repo.GetChangeSet(ctx, "cs_t")
	if time.Since(cs.LastWriteAt) > time.Minute {
		t.Fatalf("not touched: %v", cs.LastWriteAt)
	}
}

func TestDeleteChangeSetIfEmpty(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	for _, id := range []string{"cs_empty", "cs_used"} {
		if err := repo.CreateChangeSet(ctx, models.ChangeSet{ID: id, Label: id, Owner: "pat:1"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.RecordEntityBefore(ctx, "cs_used", "setting", "k", []byte(`1`), true); err != nil {
		t.Fatal(err)
	}
	if deleted, err := repo.DeleteChangeSetIfEmpty(ctx, "cs_empty"); err != nil || !deleted {
		t.Fatalf("empty set: deleted=%v err=%v", deleted, err)
	}
	if cs, _ := repo.GetChangeSet(ctx, "cs_empty"); cs != nil {
		t.Fatal("empty set still there")
	}
	if deleted, err := repo.DeleteChangeSetIfEmpty(ctx, "cs_used"); err != nil || deleted {
		t.Fatalf("used set: deleted=%v err=%v", deleted, err)
	}
	if cs, _ := repo.GetChangeSet(ctx, "cs_used"); cs == nil {
		t.Fatal("used set was deleted")
	}
}
