package handlers

import (
	"context"
	"log"
	"os"
	"time"

	"folio/internal/models"
)

const (
	publishWatermarkKey = "publish_watermark"
	schedulerInterval   = time.Minute
	sqliteLayout        = "2006-01-02 15:04:05"
)

// PublishScheduler rebuilds the static site when future-dated articles come
// due. It remembers, in scheduler_state, the time up to which it has already
// published, so articles that came due while the server was down are picked
// up on the next start. It never writes to site_settings.
type PublishScheduler struct {
	repo    *models.Repository
	now     func() time.Time
	rebuild func() error
	// hooks run after every Tick, whatever it returned (e.g. closing idle
	// change sets, purging old ones).
	hooks []func(ctx context.Context) error
}

// Tick runs one check: if any article's publish date falls after the
// watermark and at or before now, rebuild the site and advance the watermark.
// A failed rebuild leaves the watermark, so the next tick retries.
func (s *PublishScheduler) Tick(ctx context.Context) error {
	now := s.now().UTC().Format(sqliteLayout)
	wm, ok, err := s.repo.GetSchedulerState(ctx, publishWatermarkKey)
	if err != nil {
		return err
	}
	if !ok {
		// First run (fresh install or upgrade): nothing is pending yet.
		return s.repo.SetSchedulerState(ctx, publishWatermarkKey, now)
	}
	due, err := s.repo.CountArticlesPublishedBetween(ctx, wm, now)
	if err != nil {
		return err
	}
	if due > 0 {
		log.Printf("[scheduler] %d scheduled article(s) due, rebuilding site", due)
		if err := s.rebuild(); err != nil {
			return err
		}
	}
	return s.repo.SetSchedulerState(ctx, publishWatermarkKey, now)
}

// runTick runs Tick and then every hook, logging their errors. The hooks run
// even when Tick fails or returns early on the first run.
func (s *PublishScheduler) runTick(ctx context.Context) {
	if err := s.Tick(ctx); err != nil {
		log.Printf("[scheduler] %v", err)
	}
	for _, hook := range s.hooks {
		if err := hook(ctx); err != nil {
			log.Printf("[scheduler] %v", err)
		}
	}
}

// StartPublishScheduler checks for due articles at start and then every
// minute, running hooks after each check. Run it in a goroutine. Set
// FOLIO_SKIP_SCHEDULER to disable it.
func StartPublishScheduler(repo *models.Repository, hooks ...func(ctx context.Context) error) {
	if os.Getenv("FOLIO_SKIP_SCHEDULER") != "" {
		return
	}
	s := &PublishScheduler{
		repo:    repo,
		now:     time.Now,
		rebuild: func() error { return <-triggerSiteRebuild() },
		hooks:   hooks,
	}
	ctx := context.Background()
	for {
		s.runTick(ctx)
		time.Sleep(schedulerInterval)
	}
}
