package handlers

import (
	"context"
	"log"

	"folio/internal/media"
	"folio/internal/models"
)

// logWriter adapts the standard logger to an io.Writer for backfill output.
type logWriter struct{}

func (logWriter) Write(p []byte) (int, error) {
	log.Printf("[media backfill] %s", p)
	return len(p), nil
}

// StartupMediaBackfill generates missing thumbnails/social images for media
// uploaded before variants existed (e.g. after upgrading) and rebuilds the
// static site when anything changed. Run it in a goroutine at server start;
// once every image is processed it is a single cheap query.
func StartupMediaBackfill(repo *models.Repository, uploadDir string) {
	backfillAndRebuild(context.Background(), repo, uploadDir, media.CWebP, triggerSiteRebuild)
}

func backfillAndRebuild(ctx context.Context, repo *models.Repository, uploadDir string, enc media.WebPEncoder, rebuild func() <-chan error) int {
	processed, failed, err := media.Backfill(ctx, repo, uploadDir, enc, logWriter{})
	if err != nil {
		log.Printf("[media backfill] stopped: %v", err)
	}
	if processed == 0 && failed == 0 {
		return 0
	}
	log.Printf("[media backfill] processed %d, failed %d", processed, failed)
	if processed > 0 {
		if rerr := <-rebuild(); rerr != nil {
			log.Printf("[media backfill] site rebuild failed: %v", rerr)
		}
	}
	return processed
}
