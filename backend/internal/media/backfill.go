package media

import (
	"context"
	"fmt"
	"io"

	"folio/internal/models"
)

// Backfill generates dimensions and variants for every media row that still
// needs them. It is idempotent: fully processed rows are skipped. A row that
// cannot be processed or saved counts as failed and does not stop the run;
// err is only returned when the media list itself cannot be read.
func Backfill(ctx context.Context, repo *models.Repository, uploadDir string, enc WebPEncoder, out io.Writer) (processed, failed int, err error) {
	files, err := repo.ListAllMediaFiles(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("list media: %w", err)
	}
	for _, mf := range files {
		if ctx.Err() != nil {
			return processed, failed, ctx.Err()
		}
		// Older uploads stored the client's Content-Type (often
		// application/octet-stream); trust the file's own bytes instead.
		contentType := mf.MimeType
		if !IsRaster(contentType) {
			if sniffed, serr := SniffFile(uploadDir, mf.Filename); serr == nil {
				contentType = sniffed
			}
		}
		if !NeedsProcessing(contentType, mf.Width, mf.ThumbFilename, mf.OGFilename) {
			continue
		}
		res, perr := Process(uploadDir, mf.Filename, enc)
		if res.Width > 0 {
			if uerr := repo.UpdateMediaVariants(ctx, mf.ID, res.Width, res.Height, res.ThumbFilename, res.OGFilename); uerr != nil {
				// Don't leave files the database doesn't know about.
				RemoveFiles(uploadDir, res.ThumbFilename, res.OGFilename)
				failed++
				fmt.Fprintf(out, "failed  %s: save: %v\n", mf.Filename, uerr)
				continue
			}
		}
		switch {
		case perr != nil:
			failed++
			fmt.Fprintf(out, "failed  %s: %v\n", mf.Filename, perr)
		case res.Width == 0:
			failed++
			fmt.Fprintf(out, "failed  %s: not a decodable image\n", mf.Filename)
		default:
			processed++
			fmt.Fprintf(out, "ok      %s\n", mf.Filename)
		}
	}
	return processed, failed, nil
}
