package main

import (
	"context"
	"fmt"
	"io"

	"folio/internal/media"
	"folio/internal/models"
)

// run generates dimensions and variants for every media row that still needs
// them. It is idempotent: rows that are fully processed are skipped. A row that
// cannot be processed counts as failed and does not stop the run.
func run(ctx context.Context, repo *models.Repository, uploadDir string, enc media.WebPEncoder, out io.Writer) (processed, failed int, err error) {
	files, err := repo.ListAllMediaFiles(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("list media: %w", err)
	}
	for _, mf := range files {
		// Older uploads stored the client's Content-Type (often
		// application/octet-stream); trust the file's own bytes instead.
		contentType := mf.MimeType
		if !media.IsRaster(contentType) {
			if sniffed, serr := media.SniffFile(uploadDir, mf.Filename); serr == nil {
				contentType = sniffed
			}
		}
		if !media.NeedsProcessing(contentType, mf.Width, mf.ThumbFilename, mf.OGFilename) {
			continue
		}
		res, perr := media.Process(uploadDir, mf.Filename, enc)
		if res.Width > 0 {
			if uerr := repo.UpdateMediaVariants(ctx, mf.ID, res.Width, res.Height, res.ThumbFilename, res.OGFilename); uerr != nil {
				return processed, failed, fmt.Errorf("update media %d: %w", mf.ID, uerr)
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
