package handlers

import (
	"context"
	"errors"
	"testing"
	"time"

	"folio/internal/db"
	"folio/internal/models"
)

func newSchedulerTest(t *testing.T, now time.Time) (*PublishScheduler, *models.Repository, *int, *error) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	repo := models.NewRepository(database)
	calls := 0
	var rebuildErr error
	s := &PublishScheduler{
		repo: repo,
		now:  func() time.Time { return now },
		rebuild: func() error {
			calls++
			return rebuildErr
		},
	}
	return s, repo, &calls, &rebuildErr
}

func addArticle(t *testing.T, repo *models.Repository, slug string, publishedAt time.Time) {
	t.Helper()
	_, err := repo.CreateArticle(context.Background(), models.Article{
		PublishedAt:  &publishedAt,
		Translations: []models.ArticleTranslation{{LangCode: "en", Slug: slug, Title: "T"}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
}

func watermark(t *testing.T, repo *models.Repository) string {
	t.Helper()
	v, ok, err := repo.GetSchedulerState(context.Background(), publishWatermarkKey)
	if err != nil || !ok {
		t.Fatalf("watermark: ok=%v err=%v", ok, err)
	}
	return v
}

var schedNow = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

func TestTick_InitialisesWatermark(t *testing.T) {
	s, repo, calls, _ := newSchedulerTest(t, schedNow)
	addArticle(t, repo, "old", schedNow.Add(-time.Hour))
	if err := s.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if *calls != 0 {
		t.Errorf("rebuild calls = %d, want 0", *calls)
	}
	if got := watermark(t, repo); got != "2026-12-04 12:00:00" {
		t.Errorf("watermark = %q", got)
	}
}

func TestTick_DueArticleRebuildsAndAdvances(t *testing.T) {
	s, repo, calls, _ := newSchedulerTest(t, schedNow)
	ctx := context.Background()
	_ = repo.SetSchedulerState(ctx, publishWatermarkKey, "2026-12-04 11:00:00")
	addArticle(t, repo, "due", schedNow.Add(-30*time.Minute))
	if err := s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if *calls != 1 {
		t.Errorf("rebuild calls = %d, want 1", *calls)
	}
	if got := watermark(t, repo); got != "2026-12-04 12:00:00" {
		t.Errorf("watermark = %q", got)
	}
	// The same article is not due again.
	if err := s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if *calls != 1 {
		t.Errorf("rebuild calls after second tick = %d, want 1", *calls)
	}
}

func TestTick_NothingDue(t *testing.T) {
	s, repo, calls, _ := newSchedulerTest(t, schedNow)
	ctx := context.Background()
	_ = repo.SetSchedulerState(ctx, publishWatermarkKey, "2026-12-04 11:00:00")
	addArticle(t, repo, "earlier", schedNow.Add(-2*time.Hour))
	addArticle(t, repo, "future", schedNow.Add(time.Hour))
	if err := s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if *calls != 0 {
		t.Errorf("rebuild calls = %d, want 0", *calls)
	}
}

func TestTick_RebuildFailureKeepsWatermark(t *testing.T) {
	s, repo, calls, rebuildErr := newSchedulerTest(t, schedNow)
	ctx := context.Background()
	_ = repo.SetSchedulerState(ctx, publishWatermarkKey, "2026-12-04 11:00:00")
	addArticle(t, repo, "due", schedNow.Add(-30*time.Minute))
	*rebuildErr = errors.New("build failed")
	if err := s.Tick(ctx); err == nil {
		t.Error("want error from failed rebuild")
	}
	if got := watermark(t, repo); got != "2026-12-04 11:00:00" {
		t.Errorf("watermark advanced to %q after failure", got)
	}
	*rebuildErr = nil
	if err := s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if *calls != 2 {
		t.Errorf("rebuild calls = %d, want 2 (retry)", *calls)
	}
}
