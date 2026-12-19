package services

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"folio/internal/changes"
	"folio/internal/media"
	"folio/internal/models"
)

const storageLimitMessage = "Storage limit reached. Delete media or buy more storage."

func tooLarge(msg string) *Error {
	return &Error{Status: http.StatusRequestEntityTooLarge, Code: "too_large", Message: msg}
}

func mediaRef(id int64) changes.Ref {
	return changes.Ref{Type: changes.Media, Key: strconv.FormatInt(id, 10)}
}

// SetStorageQuota enables the storage limit for media uploads (nil: none).
func (c *Core) SetStorageQuota(q *StorageQuota) { c.quota.Store(q) }

// mediaState is a media row as change sets snapshot it.
type mediaState struct {
	ID            int64     `json:"id"`
	Filename      string    `json:"filename"`
	OriginalName  string    `json:"original_name"`
	MimeType      string    `json:"mime_type"`
	SizeBytes     int64     `json:"size_bytes"`
	UploadedAt    time.Time `json:"uploaded_at"`
	Width         int       `json:"width"`
	Height        int       `json:"height"`
	ThumbFilename string    `json:"thumb_filename"`
	OGFilename    string    `json:"og_filename"`
	SourceKey     string    `json:"source_key"`
}

// registerMedia makes uploads undoable. Agents only create media, so the
// before state is always absent and undo deletes the upload, unless rendered
// content still names one of its files: then it is kept with a note. The
// row goes in the undo's transaction; the files are removed by afterRestore
// once that commits, so a rolled-back undo never loses them.
func (c *Core) registerMedia() {
	c.register(changes.Media, entityKind{
		state: func(ctx context.Context, r *models.Repository, key string) ([]byte, bool, error) {
			id, err := parseEntityID(key)
			if err != nil {
				return nil, false, err
			}
			mf, err := r.GetMediaFile(ctx, id)
			if err != nil || mf == nil {
				return nil, false, err
			}
			b, err := json.Marshal(mediaState{
				ID: mf.ID, Filename: mf.Filename, OriginalName: mf.OriginalName, MimeType: mf.MimeType,
				SizeBytes: mf.SizeBytes, UploadedAt: mf.UploadedAt, Width: mf.Width, Height: mf.Height,
				ThumbFilename: mf.ThumbFilename, OGFilename: mf.OGFilename, SourceKey: mf.SourceKey,
			})
			return b, err == nil, err
		},
		restore: func(ctx context.Context, r *models.Repository, key string, _ []byte, exists bool) (string, error) {
			id, err := parseEntityID(key)
			if err != nil {
				return "", err
			}
			// Drop files left queued by an earlier undo that rolled back.
			c.mediaRemovals.Delete(key)
			mf, err := r.GetMediaFile(ctx, id)
			if err != nil {
				return "", err
			}
			if exists {
				// Only uploads are undone. Undoing an undo that kept the
				// upload has nothing to do; one that deleted it can't bring
				// the files back.
				if mf != nil {
					return "", nil
				}
				return "", &ConflictError{Entities: []changes.Ref{{Type: changes.Media, Key: key}},
					Reasons: []string{fmt.Sprintf("media %d was deleted and can't be restored", id)}}
			}
			if mf == nil {
				return "", nil
			}
			files := []string{mf.Filename, mf.ThumbFilename, mf.OGFilename}
			for _, f := range files {
				ref, err := r.MediaReferenced(ctx, f)
				if err != nil {
					return "", err
				}
				if ref {
					return "kept " + mf.Filename + ": still referenced", nil
				}
			}
			if err := r.DeleteMediaFile(ctx, id); err != nil {
				return "", err
			}
			c.mediaRemovals.Store(key, files)
			return "", nil
		},
		afterRestore: func(ctx context.Context, key string) error {
			v, ok := c.mediaRemovals.LoadAndDelete(key)
			if !ok {
				return nil
			}
			// Remove the files only if the row is really gone: never those
			// of an upload whose deletion did not commit.
			id, err := parseEntityID(key)
			if err != nil {
				return err
			}
			if mf, err := c.repo.GetMediaFile(ctx, id); err != nil || mf != nil {
				return err
			}
			media.RemoveFiles(c.uploadDir, v.([]string)...)
			if q := c.quota.Load(); q != nil {
				q.Invalidate()
			}
			return nil
		},
	})
}

// ── Media ─────────────────────────────────────────────────────────────────────

// ListMedia lists uploads newest first; a non-empty query keeps those whose
// original or stored file name contains it (case-insensitive).
func (c *Core) ListMedia(ctx context.Context, query string, limit, offset int) ([]models.MediaFile, int, error) {
	if q := strings.TrimSpace(query); q != "" {
		return c.repo.SearchMediaFiles(ctx, q, limit, offset)
	}
	return c.repo.ListMediaFiles(ctx, limit, offset)
}

// UploadMedia stores an upload of size bytes from src: JPEG and PNG are
// converted to WebP, thumbnail and social variants are generated, and the
// storage quota applies. With a sourceKey, an upload already recorded under
// it is returned with existed=true and src is not read. Uploads never
// rebuild the site.
func (c *Core) UploadMedia(ctx context.Context, src io.Reader, size int64, filename, sourceKey string) (*models.MediaFile, bool, WriteResult, error) {
	return c.uploadMedia(ctx, src, size, filename, filename, sourceKey)
}

// uploadMedia is UploadMedia with storeName, the name whose extension a
// stored original keeps (non-JPEG/PNG content), apart from filename, which
// is only recorded as the original name.
func (c *Core) uploadMedia(ctx context.Context, src io.Reader, size int64, filename, storeName, sourceKey string) (*models.MediaFile, bool, WriteResult, error) {
	if sourceKey != "" {
		existing, err := c.repo.FindMediaBySource(ctx, sourceKey)
		if err != nil {
			return nil, false, WriteResult{}, internalError("failed to look up media", err)
		}
		if existing != nil {
			return existing, true, WriteResult{}, nil
		}
	}
	if size > maxUploadSize {
		return nil, false, WriteResult{}, tooLarge(errUploadTooLarge.Error())
	}

	reserve := &QuotaReservation{}
	if q := c.quota.Load(); q != nil {
		// The reservation is held until UploadMedia returns: a failed upload
		// releases it, a successful one Invalidates first so the re-measure
		// takes over from it.
		res, ok, err := q.Reserve(size)
		defer res.Release()
		reserve = res
		if err != nil {
			// Never block an upload on a measuring failure.
			log.Printf("[media] storage quota check failed, allowing upload: %v", err)
		} else if !ok {
			return nil, false, WriteResult{}, tooLarge(storageLimitMessage)
		}
	}

	stored, err := storeMediaUpload(src, storeName, c.uploadDir, c.mediaOptimize)
	if err != nil {
		switch {
		case errors.Is(err, errUploadTooLarge):
			return nil, false, WriteResult{}, tooLarge(err.Error())
		case errors.Is(err, errInvalidImage), errors.Is(err, errImageTooLarge), errors.Is(err, errUnsafeSVG):
			return nil, false, WriteResult{}, &Error{Status: http.StatusUnsupportedMediaType, Code: "unsupported_media", Message: err.Error()}
		default:
			log.Printf("[media] failed to store %q: %v", filename, err)
			return nil, false, WriteResult{}, &Error{Status: http.StatusInternalServerError, Code: "internal", Message: "failed to save file"}
		}
	}

	// Variants are best-effort: a failure here never fails the upload.
	variants, err := media.Process(c.uploadDir, stored.Filename, c.mediaWebP)
	if err != nil {
		log.Printf("[media] variants for %q: %v", stored.Filename, err)
	}
	// Count what was written beyond the reserved input size (a larger
	// re-encode, the thumbnail and OG variants) until the re-measure.
	reserve.Add(stored.Size - size + fileSizes(c.uploadDir, variants.ThumbFilename, variants.OGFilename))

	mf := models.MediaFile{
		Filename:      stored.Filename,
		OriginalName:  filename,
		MimeType:      stored.MimeType,
		SizeBytes:     stored.Size,
		Width:         variants.Width,
		Height:        variants.Height,
		ThumbFilename: variants.ThumbFilename,
		OGFilename:    variants.OGFilename,
		SourceKey:     sourceKey,
	}
	res, err := c.write(ctx, func(w *Writer) error {
		id, err := w.Repo.CreateMediaFile(ctx, mf)
		if err != nil {
			return err
		}
		mf.ID = id
		return w.Created(mediaRef(id))
	})
	if err != nil {
		media.RemoveFiles(c.uploadDir, stored.Filename, variants.ThumbFilename, variants.OGFilename)
		// A concurrent upload of the same source won the unique index.
		if sourceKey != "" && strings.Contains(err.Error(), "UNIQUE constraint failed") {
			if existing, ferr := c.repo.FindMediaBySource(ctx, sourceKey); ferr == nil && existing != nil {
				return existing, true, WriteResult{}, nil
			}
		}
		return nil, false, WriteResult{}, internalError("failed to record media", err)
	}
	if q := c.quota.Load(); q != nil {
		q.Invalidate()
	}
	return &mf, false, res, nil
}

// UploadMediaFromURL fetches rawURL (public addresses only) and stores it
// under the source key "url:<rawURL without fragment>", so a repeat returns
// the first upload without fetching again. filename defaults to the URL's
// last path segment.
func (c *Core) UploadMediaFromURL(ctx context.Context, rawURL, filename string) (*models.MediaFile, bool, WriteResult, error) {
	rawURL, _, _ = strings.Cut(strings.TrimSpace(rawURL), "#")
	u, err := url.Parse(rawURL)
	if err != nil || !fetchableURL(u) {
		return nil, false, WriteResult{}, Invalid(errUnsupportedURL.Error())
	}
	key := "url:" + rawURL
	existing, err := c.repo.FindMediaBySource(ctx, key)
	if err != nil {
		return nil, false, WriteResult{}, internalError("failed to look up media", err)
	}
	if existing != nil {
		return existing, true, WriteResult{}, nil
	}

	data, err := c.fetcher.Fetch(ctx, rawURL)
	if err != nil {
		return nil, false, WriteResult{}, fetchError(err)
	}
	storeName, err := checkAgentImage(data)
	if err != nil {
		return nil, false, WriteResult{}, err
	}
	if filename == "" {
		filename = path.Base(u.Path)
		if filename == "." || filename == "/" {
			filename = "download"
		}
	}
	return c.uploadMedia(ctx, bytes.NewReader(data), int64(len(data)), filename, storeName, key)
}

// agentMediaTypes maps the content types agents may upload to the
// extension the stored file gets. Files under /uploads are served from the
// admin's origin with a type taken from the extension, so an agent-stored
// HTML file (or a polyglot named like one) would be a stored-XSS path to
// the admin session. SVG and PDF are allowed because /uploads is served
// with a CSP sandbox (PDFs open in the browser's viewer, outside the page
// origin); see registerUploads in cmd/server.
var agentMediaTypes = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/gif": ".gif",
	mimeSVG: ".svg", mimePDF: ".pdf",
}

// checkAgentImage accepts raster images, SVG and PDF only, judged by the
// content, never by the file name or a remote Content-Type header. It
// returns the name to store the file under: its extension comes from the
// detected type alone, never from the agent's name or the URL path.
func checkAgentImage(data []byte) (string, error) {
	ct := detectMediaType(data)
	ext, ok := agentMediaTypes[ct]
	if !ok {
		return "", &Error{Status: http.StatusUnsupportedMediaType, Code: "unsupported_media",
			Message: "only JPEG, PNG, WebP, GIF, SVG and PDF files can be uploaded (the content is " + ct + "); convert other formats to one of these first"}
	}
	return "upload" + ext, nil
}

func fetchError(err error) error {
	switch {
	case errors.Is(err, errUploadTooLarge):
		return tooLarge(err.Error())
	case errors.Is(err, errBlockedAddress), errors.Is(err, errUnsupportedURL):
		return Invalid(err.Error())
	case errors.Is(err, errTooManyRedirects), errors.Is(err, errFetchStatus):
		return Gateway("failed to fetch URL: " + err.Error())
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return Gateway("failed to fetch URL: timed out")
	}
	log.Printf("[media] fetch: %v", err)
	return Gateway("failed to fetch URL")
}

// UploadMediaBase64 stores base64 data (optionally a data: URL) through
// UploadMediaBytes.
func (c *Core) UploadMediaBase64(ctx context.Context, b64, filename string) (*models.MediaFile, bool, WriteResult, error) {
	s := strings.TrimSpace(b64)
	if strings.HasPrefix(s, "data:") {
		meta, rest, ok := strings.Cut(s, ",")
		if !ok || !strings.HasSuffix(meta, ";base64") {
			return nil, false, WriteResult{}, Invalid("data URL must be base64-encoded")
		}
		s = rest
	}
	s = strings.Join(strings.Fields(s), "")
	if base64.StdEncoding.DecodedLen(len(s)) > maxUploadSize+2 {
		return nil, false, WriteResult{}, tooLarge(errUploadTooLarge.Error())
	}
	data, err := decodeBase64(s)
	if err != nil {
		return nil, false, WriteResult{}, Invalid("data is not valid base64")
	}
	return c.UploadMediaBytes(ctx, data, filename)
}

// MaxUploadSize is the largest media file accepted, in bytes.
const MaxUploadSize = maxUploadSize

// UploadMediaBytes stores an agent's raw bytes (raster images, SVG or PDF,
// judged by content) under the source key "sha256:<hex of the bytes>", so the same
// bytes uploaded again, here or as base64, return the first upload.
func (c *Core) UploadMediaBytes(ctx context.Context, data []byte, filename string) (*models.MediaFile, bool, WriteResult, error) {
	if len(data) == 0 {
		return nil, false, WriteResult{}, Invalid("data is empty")
	}
	if len(data) > maxUploadSize {
		return nil, false, WriteResult{}, tooLarge(errUploadTooLarge.Error())
	}
	storeName, err := checkAgentImage(data)
	if err != nil {
		return nil, false, WriteResult{}, err
	}
	if filename == "" {
		filename = "upload"
	}
	sum := sha256.Sum256(data)
	return c.uploadMedia(ctx, bytes.NewReader(data), int64(len(data)), filename, storeName, "sha256:"+hex.EncodeToString(sum[:]))
}

func decodeBase64(s string) ([]byte, error) {
	var err error
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		var data []byte
		if data, err = enc.DecodeString(s); err == nil {
			return data, nil
		}
	}
	return nil, err
}

// DeleteMedia deletes an upload and its files. The row goes first so a
// failed file removal never leaves a row pointing at missing files.
func (c *Core) DeleteMedia(ctx context.Context, id int64) error {
	mf, err := c.repo.GetMediaFile(ctx, id)
	if err != nil {
		return internalError("failed to find media", err)
	}
	if mf == nil {
		return NotFound("not found")
	}
	if err := c.repo.DeleteMediaFile(ctx, id); err != nil {
		return internalError("failed to delete media", err)
	}
	media.RemoveFiles(c.uploadDir, mf.Filename, mf.ThumbFilename, mf.OGFilename)
	if q := c.quota.Load(); q != nil {
		q.Invalidate()
	}
	return nil
}

// fileSizes sums the sizes of the named files in dir, skipping empty names
// and files that can't be read.
func fileSizes(dir string, names ...string) int64 {
	var total int64
	for _, n := range names {
		if n == "" {
			continue
		}
		if info, err := os.Stat(filepath.Join(dir, filepath.Base(n))); err == nil {
			total += info.Size()
		}
	}
	return total
}
