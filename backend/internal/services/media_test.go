package services

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"folio/internal/changes"
	"folio/internal/db"
	"folio/internal/models"
)

// newMediaTestCore is a core over an in-memory database with fake image
// encoders and a fetcher that may reach the loopback test servers.
func newMediaTestCore(t *testing.T) (*Core, *models.Repository, *sql.DB, string) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	repo := models.NewRepository(database)
	dir := t.TempDir()
	fetcher := NewURLFetcher()
	fetcher.AllowPrivate = true
	var runs int
	c := NewCore(CoreConfig{
		Repo:      repo,
		Builds:    newCountingBuilds(&runs),
		UploadDir: dir,
		MediaOptimize: func(_ []byte, dstPath string, width, height int, _ bool) error {
			return os.WriteFile(dstPath, pngData(t, width, height), 0644)
		},
		MediaWebP: func(_ image.Image, dstPath string, _ int) error {
			return os.WriteFile(dstPath, []byte("RIFF\x00\x00\x00\x00WEBP"), 0644)
		},
		Fetcher: fetcher,
	})
	t.Cleanup(func() {
		if runs != 0 {
			t.Errorf("media uploads started %d builds, want 0", runs)
		}
	})
	return c, repo, database, dir
}

func imageServer(t *testing.T, data []byte) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Write(data)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func mediaCount(t *testing.T, repo *models.Repository) int {
	t.Helper()
	_, total, err := repo.ListMediaFiles(context.Background(), 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	return total
}

func TestUploadFromURLIdempotent(t *testing.T) {
	c, repo, _, dir := newMediaTestCore(t)
	srv, hits := imageServer(t, pngData(t, 40, 20))
	ctx := agentCtx("")

	mf, existed, _, err := c.UploadMediaFromURL(ctx, srv.URL+"/img/hero.png#top", "")
	if err != nil || existed {
		t.Fatalf("first upload: %v, existed=%v", err, existed)
	}
	if mf.OriginalName != "hero.png" || mf.MimeType != "image/webp" || mf.Width != 40 || !fileExists(dir, mf.Filename) {
		t.Fatalf("media = %+v", mf)
	}
	again, existed, _, err := c.UploadMediaFromURL(ctx, srv.URL+"/img/hero.png", "other.png")
	if err != nil || !existed || again.ID != mf.ID || again.Filename != mf.Filename {
		t.Fatalf("second upload: %+v, existed=%v, %v", again, existed, err)
	}
	if n := mediaCount(t, repo); n != 1 {
		t.Fatalf("rows = %d, want 1", n)
	}
	if hits.Load() != 1 {
		t.Fatalf("server hit %d times, want 1 (a repeat must not refetch)", hits.Load())
	}
	stored, _ := repo.FindMediaBySource(context.Background(), "url:"+srv.URL+"/img/hero.png")
	if stored == nil || stored.ID != mf.ID {
		t.Fatalf("source key lookup = %+v", stored)
	}
}

func TestUploadBase64Idempotent(t *testing.T) {
	c, repo, _, _ := newMediaTestCore(t)
	data := pngData(t, 30, 30)
	b64 := base64.StdEncoding.EncodeToString(data)
	ctx := agentCtx("")

	mf, existed, _, err := c.UploadMediaBase64(ctx, b64, "logo.png")
	if err != nil || existed {
		t.Fatalf("first upload: %v, existed=%v", err, existed)
	}
	// The same bytes as a data URL, under another name, are the same upload.
	again, existed, _, err := c.UploadMediaBase64(ctx, "data:image/png;base64,"+b64, "logo-2.png")
	if err != nil || !existed || again.ID != mf.ID {
		t.Fatalf("second upload: %+v, existed=%v, %v", again, existed, err)
	}
	if n := mediaCount(t, repo); n != 1 {
		t.Fatalf("rows = %d, want 1", n)
	}
	sum := sha256.Sum256(data)
	if stored, _ := repo.FindMediaBySource(context.Background(), "sha256:"+hex.EncodeToString(sum[:])); stored == nil || stored.ID != mf.ID {
		t.Fatalf("source key lookup = %+v", stored)
	}

	_, _, _, err = c.UploadMediaBase64(ctx, "not base64!!", "x.png")
	wantStatus(t, err, http.StatusUnprocessableEntity)
	huge := strings.Repeat("A", base64.StdEncoding.EncodedLen(maxUploadSize+3))
	_, _, _, err = c.UploadMediaBase64(ctx, huge, "x.bin")
	wantStatus(t, err, http.StatusRequestEntityTooLarge)
}

func TestUploadFromURLAfterAdminDelete(t *testing.T) {
	c, repo, _, dir := newMediaTestCore(t)
	srv, hits := imageServer(t, pngData(t, 10, 10))
	ctx := agentCtx("")

	mf, _, _, err := c.UploadMediaFromURL(ctx, srv.URL+"/a.png", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteMedia(adminCtx(), mf.ID); err != nil {
		t.Fatal(err)
	}
	if fileExists(dir, mf.Filename) {
		t.Fatal("delete left the file")
	}
	again, existed, _, err := c.UploadMediaFromURL(ctx, srv.URL+"/a.png", "")
	if err != nil || existed || again.ID == mf.ID || !fileExists(dir, again.Filename) {
		t.Fatalf("re-upload: %+v, existed=%v, %v", again, existed, err)
	}
	if n := mediaCount(t, repo); n != 1 || hits.Load() != 2 {
		t.Fatalf("rows = %d, hits = %d; want 1, 2", n, hits.Load())
	}
	wantStatus(t, c.DeleteMedia(adminCtx(), mf.ID), http.StatusNotFound)
}

func TestUploadMediaErrors(t *testing.T) {
	c, repo, _, _ := newMediaTestCore(t)
	ctx := agentCtx("")

	_, _, _, err := c.UploadMedia(ctx, strings.NewReader(""), maxUploadSize+1, "big.png", "")
	if se := wantStatus(t, err, http.StatusRequestEntityTooLarge); se.Message != "file exceeds 20 MB limit" {
		t.Fatalf("message = %q", se.Message)
	}
	_, _, _, err = c.UploadMedia(ctx, strings.NewReader("\x89PNG\r\n\x1a\nbroken"), 14, "bad.png", "")
	if se := wantStatus(t, err, http.StatusUnsupportedMediaType); se.Message != "invalid image" {
		t.Fatalf("message = %q", se.Message)
	}
	_, _, _, err = c.UploadMediaFromURL(ctx, "file:///etc/passwd", "")
	wantStatus(t, err, http.StatusUnprocessableEntity)

	c.fetcher.AllowPrivate = false
	srv, _ := imageServer(t, pngData(t, 10, 10))
	_, _, _, err = c.UploadMediaFromURL(ctx, srv.URL+"/a.png", "")
	if se := wantStatus(t, err, http.StatusUnprocessableEntity); !strings.Contains(se.Message, "public") {
		t.Fatalf("message = %q", se.Message)
	}
	if n := mediaCount(t, repo); n != 0 {
		t.Fatalf("rows = %d, want 0", n)
	}

	q := NewStorageQuota(1, nil, t.TempDir())
	c.SetStorageQuota(q)
	_, _, _, err = c.UploadMediaBase64(ctx, base64.StdEncoding.EncodeToString(pngData(t, 5, 5)), "q.png")
	if se := wantStatus(t, err, http.StatusRequestEntityTooLarge); se.Message != "Storage limit reached. Delete media or buy more storage." {
		t.Fatalf("message = %q", se.Message)
	}
	if q.Pending() != 0 {
		t.Fatalf("pending = %d, want 0", q.Pending())
	}
}

func TestListMediaSearch(t *testing.T) {
	c, _, _, _ := newMediaTestCore(t)
	ctx := agentCtx("")
	for i, name := range []string{"Hero Banner.png", "logo.png", "hero_2.png", "100%.png"} {
		if _, _, _, err := c.UploadMediaBase64(ctx, base64.StdEncoding.EncodeToString(pngData(t, 5+i, 5)), name); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		query string
		want  int
	}{
		{"", 4}, {"hero", 2}, {"HERO", 2}, {"banner", 1}, {"%", 1}, {"_", 1}, {"missing", 0},
	}
	for _, tc := range cases {
		items, total, err := c.ListMedia(ctx, tc.query, 50, 0)
		if err != nil || total != tc.want || len(items) != tc.want {
			t.Errorf("ListMedia(%q) = %d items, total %d, %v; want %d", tc.query, len(items), total, err, tc.want)
		}
	}
	items, total, _ := c.ListMedia(ctx, "hero", 1, 1)
	if total != 2 || len(items) != 1 {
		t.Fatalf("paged search = %d items, total %d", len(items), total)
	}
	// The stored file name finds its upload too (the admin's link field
	// names a /uploads/<filename> link by its original name).
	stored := items[0].Filename
	items, total, _ = c.ListMedia(ctx, stored, 50, 0)
	if total != 1 || len(items) != 1 || items[0].Filename != stored {
		t.Fatalf("search by stored name %q = %+v, total %d", stored, items, total)
	}
}

func TestMediaReferenced(t *testing.T) {
	const name = "0b9c2f4e-1111-4222-8333-944445555666.webp"
	cases := []struct {
		column string
		sql    []string
	}{
		{"site_settings.value", []string{
			`INSERT INTO site_settings (key, value) VALUES ('home_sections', '[{"config":{"src":"/uploads/` + name + `"}}]')`}},
		{"page_translations.sections", []string{
			`INSERT INTO pages (id) VALUES (1)`,
			`INSERT INTO page_translations (page_id, lang_code, slug, sections) VALUES (1, 'en', 'p', '[{"config":{"image":"` + name + `"}}]')`}},
		{"page_translations.body", []string{
			`INSERT INTO pages (id) VALUES (1)`,
			`INSERT INTO page_translations (page_id, lang_code, slug, body) VALUES (1, 'en', 'p', '<img src="/uploads/` + name + `">')`}},
		{"article_translations.body", []string{
			`INSERT INTO articles (id) VALUES (1000)`,
			`INSERT INTO article_translations (article_id, lang_code, slug, body) VALUES (1000, 'en', 'zz-ref', '![x](/uploads/` + name + `)')`}},
		{"articles.cover_image_path", []string{
			`INSERT INTO articles (id, cover_image_path) VALUES (1000, '` + name + `')`}},
		{"product_images.path", []string{
			`INSERT INTO products (id) VALUES (1)`,
			`INSERT INTO product_images (product_id, path) VALUES (1, '` + name + `')`}},
		{"product_translations.description", []string{
			`INSERT INTO products (id) VALUES (1)`,
			`INSERT INTO product_translations (product_id, lang_code, slug, description) VALUES (1, 'en', 'p', '<img src="/uploads/` + name + `">')`}},
		{"product_translations.excerpt", []string{
			`INSERT INTO products (id) VALUES (1)`,
			`INSERT INTO product_translations (product_id, lang_code, slug, excerpt) VALUES (1, 'en', 'p', '/uploads/` + name + `')`}},
		{"staff.image", []string{
			`INSERT INTO staff (id, calendar_id, image) VALUES (1, 1, '` + name + `')`}},
		{"staff_translations.description", []string{
			`INSERT INTO staff (id, calendar_id) VALUES (1, 1)`,
			`INSERT INTO staff_translations (staff_id, lang_code, description) VALUES (1, 'en', '/uploads/` + name + `')`}},
	}
	for _, tc := range cases {
		t.Run(tc.column, func(t *testing.T) {
			_, repo, database, _ := newMediaTestCore(t)
			ctx := context.Background()
			if ref, err := repo.MediaReferenced(ctx, name); err != nil || ref {
				t.Fatalf("empty database: %v, %v", ref, err)
			}
			for _, q := range tc.sql {
				if _, err := database.Exec(q); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
			}
			if ref, err := repo.MediaReferenced(ctx, name); err != nil || !ref {
				t.Fatalf("MediaReferenced = %v, %v; want true", ref, err)
			}
			if ref, _ := repo.MediaReferenced(ctx, "other.webp"); ref {
				t.Fatal("another file counted as referenced")
			}
		})
	}
}

func TestMediaRestoreKeepsReferenced(t *testing.T) {
	c, repo, database, dir := newMediaTestCore(t)
	ctx := context.Background()
	repo.CreateChangeSet(ctx, models.ChangeSet{ID: "cs_m", Label: "l", Owner: "pat:1"})

	mf, _, res, err := c.UploadMediaBase64(agentCtx("cs_m"), base64.StdEncoding.EncodeToString(pngData(t, 20, 20)), "a.png")
	if err != nil || res.ChangeSetID != "cs_m" || res.BuildID != 0 {
		t.Fatalf("upload: %v %+v", err, res)
	}
	ents, _ := repo.ListChangeEntities(ctx, "cs_m")
	key := mediaRef(mf.ID).Key
	if len(ents) != 1 || ents[0].Type != string(changes.Media) || ents[0].Key != key || ents[0].BeforeExists {
		t.Fatalf("entities: %+v", ents)
	}
	k := c.entities[changes.Media]
	state, exists, err := k.state(ctx, repo, key)
	if err != nil || !exists || changes.Hash(state, exists) != ents[0].AfterHash {
		t.Fatalf("state hash does not match the after-hash: %s %v %v", state, exists, err)
	}
	// A repeat upload records nothing.
	if _, existed, _, _ := c.UploadMediaBase64(agentCtx("cs_m"), base64.StdEncoding.EncodeToString(pngData(t, 20, 20)), "a.png"); !existed {
		t.Fatal("repeat was not deduplicated")
	}

	// Referenced: the undo keeps the row and the files.
	if _, err := database.Exec(`INSERT INTO site_settings (key, value) VALUES ('site', ?)`, `{"logo":"/uploads/`+mf.Filename+`"}`); err != nil {
		t.Fatal(err)
	}
	note, err := k.restore(ctx, repo, key, nil, false)
	if err != nil || note != "kept "+mf.Filename+": still referenced" {
		t.Fatalf("restore = %q, %v", note, err)
	}
	if err := k.afterRestore(ctx, key); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.GetMediaFile(ctx, mf.ID); got == nil || !fileExists(dir, mf.Filename) || !fileExists(dir, mf.ThumbFilename) {
		t.Fatal("a referenced upload was removed")
	}

	// Unreferenced: the row goes in the restore, the files once it commits.
	if _, err := database.Exec(`DELETE FROM site_settings`); err != nil {
		t.Fatal(err)
	}
	note, err = k.restore(ctx, repo, key, nil, false)
	if err != nil || note != "" {
		t.Fatalf("restore = %q, %v", note, err)
	}
	if got, _ := repo.GetMediaFile(ctx, mf.ID); got != nil {
		t.Fatal("row still present")
	}
	if !fileExists(dir, mf.Filename) {
		t.Fatal("files removed before the restore committed")
	}
	if err := k.afterRestore(ctx, key); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{mf.Filename, mf.ThumbFilename, mf.OGFilename} {
		if fileExists(dir, f) {
			t.Fatalf("%s left on disk", f)
		}
	}
	// Restoring an already-deleted upload is a no-op.
	if note, err := k.restore(ctx, repo, key, nil, false); err != nil || note != "" {
		t.Fatalf("second restore = %q, %v", note, err)
	}
}

func fileExists(dir, name string) bool {
	if name == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}

func TestAgentUploadsRefuseOtherTypes(t *testing.T) {
	c, repo, _, _ := newMediaTestCore(t)
	ctx := agentCtx("")

	// HTML, even with an <svg> root inside it, is refused.
	page := `<!DOCTYPE html><html><body><svg xmlns="http://www.w3.org/2000/svg"></svg><script>alert(1)</script></body></html>`
	_, _, _, err := c.UploadMediaBase64(ctx, base64.StdEncoding.EncodeToString([]byte(page)), "logo.svg")
	if se := wantStatus(t, err, http.StatusUnsupportedMediaType); !strings.Contains(se.Message, "JPEG, PNG, WebP, GIF, SVG and PDF") {
		t.Fatalf("message = %q", se.Message)
	}

	// HTML served as image/png under a .png name is still refused.
	html := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("<!DOCTYPE html><html><script>fetch('/api/v1/admin/settings')</script></html>"))
	}))
	defer html.Close()
	_, _, _, err = c.UploadMediaFromURL(ctx, html.URL+"/photo.png", "")
	wantStatus(t, err, http.StatusUnsupportedMediaType)
	// "%PDF-" anywhere but at byte 0 is not a PDF.
	for _, fake := range []string{" %PDF-1.4\n", "\xef\xbb\xbf%PDF-1.4\n", "x%PDF-1.4\n"} {
		_, _, _, err = c.UploadMediaBase64(ctx, base64.StdEncoding.EncodeToString([]byte(fake)), "doc.pdf")
		wantStatus(t, err, http.StatusUnsupportedMediaType)
	}
	// A ZIP is refused.
	_, _, _, err = c.UploadMediaBase64(ctx, base64.StdEncoding.EncodeToString([]byte("PK\x03\x04\x14\x00\x00\x00")), "a.zip")
	wantStatus(t, err, http.StatusUnsupportedMediaType)
	if n := mediaCount(t, repo); n != 0 {
		t.Fatalf("rows = %d after rejected uploads, want 0", n)
	}

	gif := []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;")
	webp := []byte("RIFF\x1a\x00\x00\x00WEBPVP8 \x0e\x00\x00\x00")
	for name, data := range map[string][]byte{"a.gif": gif, "b.webp": webp} {
		if _, _, _, err := c.UploadMediaBase64(ctx, base64.StdEncoding.EncodeToString(data), name); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	srv, _ := imageServer(t, pngData(t, 12, 12))
	if mf, _, _, err := c.UploadMediaFromURL(ctx, srv.URL+"/ok.png", ""); err != nil || mf.MimeType != "image/webp" {
		t.Fatalf("PNG from URL: %+v, %v", mf, err)
	}
}

func TestAgentUploadExtensionFromContentOnly(t *testing.T) {
	c, _, _, dir := newMediaTestCore(t)
	ctx := agentCtx("")
	gif := []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;<script>alert(1)</script>")
	webp := []byte("RIFF\x1a\x00\x00\x00WEBPVP8 \x0e\x00\x00\x00<svg onload=alert(1)>")
	cases := []struct {
		data     []byte
		name     string
		wantExt  string
		wantMime string
	}{
		{gif, "x.html", ".gif", "image/gif"},
		{webp, "x.svg", ".webp", "image/webp"},
		{gif, "", ".gif", "image/gif"},
	}
	for _, tc := range cases {
		// A distinct suffix per case keeps the content hashes apart.
		data := append(append([]byte{}, tc.data...), tc.name...)
		mf, _, _, err := c.UploadMediaBase64(ctx, base64.StdEncoding.EncodeToString(data), tc.name)
		if err != nil {
			t.Fatalf("%q: %v", tc.name, err)
		}
		if filepath.Ext(mf.Filename) != tc.wantExt || mf.MimeType != tc.wantMime || !fileExists(dir, mf.Filename) {
			t.Fatalf("%q stored as %s (%s), want %s", tc.name, mf.Filename, mf.MimeType, tc.wantExt)
		}
		if tc.name != "" && mf.OriginalName != tc.name {
			t.Fatalf("original name = %q, want %q", mf.OriginalName, tc.name)
		}
	}

	// GIF content from a URL whose path ends in .html.
	gifSrv, _ := imageServer(t, gif)
	mf, _, _, err := c.UploadMediaFromURL(ctx, gifSrv.URL+"/page.html", "")
	if err != nil || filepath.Ext(mf.Filename) != ".gif" || mf.OriginalName != "page.html" {
		t.Fatalf("GIF from .html URL: %+v, %v", mf, err)
	}
	// PNG content from a .html URL is converted (or kept as .png without cwebp).
	pngSrv, _ := imageServer(t, pngData(t, 8, 8))
	mf, _, _, err = c.UploadMediaFromURL(ctx, pngSrv.URL+"/page.html", "")
	if err != nil || (filepath.Ext(mf.Filename) != ".webp" && filepath.Ext(mf.Filename) != ".png") {
		t.Fatalf("PNG from .html URL: %+v, %v", mf, err)
	}
	for _, e := range mustReadDir(t, dir) {
		switch filepath.Ext(e) {
		case ".gif", ".webp", ".png", ".jpg":
		default:
			t.Fatalf("stored %s", e)
		}
	}
}

func mustReadDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// An undo that rolled back after deleting an upload's row must never let a
// later restore or afterRestore remove that (live) upload's files.
func TestMediaRestoreRollbackKeepsFiles(t *testing.T) {
	c, repo, database, dir := newMediaTestCore(t)
	ctx := context.Background()
	mf, _, _, err := c.UploadMediaBase64(agentCtx(""), base64.StdEncoding.EncodeToString(pngData(t, 9, 9)), "a.png")
	if err != nil {
		t.Fatal(err)
	}
	key := mediaRef(mf.ID).Key
	k := c.entities[changes.Media]
	rolledBack := errors.New("rollback")
	rollbackRestore := func() {
		err := repo.InTx(ctx, func(tx *models.Repository) error {
			if note, err := k.restore(ctx, tx, key, nil, false); err != nil || note != "" {
				t.Fatalf("restore = %q, %v", note, err)
			}
			return rolledBack
		})
		if !errors.Is(err, rolledBack) {
			t.Fatalf("InTx = %v", err)
		}
		if got, _ := repo.GetMediaFile(ctx, mf.ID); got == nil {
			t.Fatal("row gone after rollback")
		}
	}
	live := func(step string) {
		t.Helper()
		for _, f := range []string{mf.Filename, mf.ThumbFilename, mf.OGFilename} {
			if !fileExists(dir, f) {
				t.Fatalf("%s: %s removed from a live upload", step, f)
			}
		}
	}

	// afterRestore with a stale entry: the row still exists, files stay.
	rollbackRestore()
	if err := k.afterRestore(ctx, key); err != nil {
		t.Fatal(err)
	}
	live("afterRestore after rollback")

	// A later restore that keeps the (now referenced) upload clears the
	// stale entry first.
	rollbackRestore()
	if _, err := database.Exec(`INSERT INTO site_settings (key, value) VALUES ('site', ?)`, `{"logo":"/uploads/`+mf.Filename+`"}`); err != nil {
		t.Fatal(err)
	}
	if note, err := k.restore(ctx, repo, key, nil, false); err != nil || !strings.HasPrefix(note, "kept ") {
		t.Fatalf("restore = %q, %v", note, err)
	}
	if err := k.afterRestore(ctx, key); err != nil {
		t.Fatal(err)
	}
	live("kept restore after rollback")
	if _, ok := c.mediaRemovals.Load(key); ok {
		t.Fatal("stale removal entry left")
	}
}

// UploadMediaBytes is the base64 path without the decoding: the same bytes
// dedupe across both, and the same type rules apply.
func TestUploadMediaBytes(t *testing.T) {
	c, repo, _, _ := newMediaTestCore(t)
	data := pngData(t, 31, 30)
	ctx := agentCtx("")

	mf, existed, _, err := c.UploadMediaBytes(ctx, data, "raw.png")
	if err != nil || existed {
		t.Fatalf("first upload: %v, existed=%v", err, existed)
	}
	again, existed, _, err := c.UploadMediaBase64(ctx, base64.StdEncoding.EncodeToString(data), "b64.png")
	if err != nil || !existed || again.ID != mf.ID {
		t.Fatalf("base64 of the same bytes: %+v, existed=%v, %v", again, existed, err)
	}
	if n := mediaCount(t, repo); n != 1 {
		t.Fatalf("rows = %d, want 1", n)
	}
	if _, _, _, err := c.UploadMediaBytes(ctx, []byte(`<html><svg xmlns="http://www.w3.org/2000/svg"></svg></html>`), "x.svg"); err == nil {
		t.Fatal("HTML accepted")
	} else if se, ok := AsError(err); !ok || se.Status != http.StatusUnsupportedMediaType {
		t.Fatalf("HTML error = %v", err)
	}
	if _, _, _, err := c.UploadMediaBytes(ctx, nil, "x.png"); err == nil {
		t.Fatal("empty data accepted")
	}
	if _, _, _, err := c.UploadMediaBytes(ctx, make([]byte, MaxUploadSize+1), "x.png"); err == nil {
		t.Fatal("oversized data accepted")
	} else if se, ok := AsError(err); !ok || se.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized error = %v", err)
	}
}

func TestAgentUploadsAcceptPDFAndSVG(t *testing.T) {
	c, repo, _, dir := newMediaTestCore(t)
	ctx := agentCtx("")

	pdf := []byte("%PDF-1.7\n1 0 obj << /Type /Catalog >> endobj\n%%EOF\n")
	mf, existed, _, err := c.UploadMediaBytes(ctx, pdf, "brochure.html")
	if err != nil || existed {
		t.Fatalf("PDF: %v, existed=%v", err, existed)
	}
	if filepath.Ext(mf.Filename) != ".pdf" || mf.MimeType != "application/pdf" || !fileExists(dir, mf.Filename) {
		t.Fatalf("PDF stored as %s (%s)", mf.Filename, mf.MimeType)
	}
	if mf.Width != 0 || mf.ThumbFilename != "" || mf.OGFilename != "" {
		t.Fatalf("PDF got variants: %+v", mf)
	}
	// The same PDF again, as base64, is the same upload.
	again, existed, _, err := c.UploadMediaBase64(ctx, base64.StdEncoding.EncodeToString(pdf), "again.pdf")
	if err != nil || !existed || again.ID != mf.ID {
		t.Fatalf("PDF dedupe: %+v, existed=%v, %v", again, existed, err)
	}

	svgs := map[string]string{
		"plain":      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><rect width="1" height="1"/></svg>`,
		"no-ns":      `<svg viewBox="0 0 1 1"></svg>`,
		"decl":       `<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<svg xmlns="http://www.w3.org/2000/svg"/>`,
		"bom":        "\xef\xbb\xbf" + `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"/>`,
		"comment":    `<!-- Generator: Illustrator --> <svg xmlns="http://www.w3.org/2000/svg"/>`,
		"doctype":    `<?xml version="1.0" standalone="no"?>` + "\n" + `<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd">` + "\n<!-- c -->\n" + `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"/>`,
		"prefixed":   `<s:svg xmlns:s="http://www.w3.org/2000/svg"/>`,
		"whitespace": "\n\t  <svg xmlns=\"http://www.w3.org/2000/svg\"/>",
	}
	for name, src := range svgs {
		mf, _, _, err := c.UploadMediaBytes(ctx, []byte(src), name+".png")
		if err != nil {
			t.Fatalf("SVG %s: %v", name, err)
		}
		if filepath.Ext(mf.Filename) != ".svg" || mf.MimeType != "image/svg+xml" || !fileExists(dir, mf.Filename) {
			t.Fatalf("SVG %s stored as %s (%s)", name, mf.Filename, mf.MimeType)
		}
		if mf.ThumbFilename != "" || mf.OGFilename != "" {
			t.Fatalf("SVG %s got variants: %+v", name, mf)
		}
	}

	// An SVG that can run script is refused (svgScriptReason).
	_, _, _, err = c.UploadMediaBytes(ctx, []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), "x.svg")
	if se := wantStatus(t, err, http.StatusUnsupportedMediaType); !strings.Contains(se.Message, "<script>") {
		t.Fatalf("scripted SVG: %q", se.Message)
	}

	// From a URL too, whatever the path's extension.
	srv, _ := imageServer(t, []byte(`<svg xmlns="http://www.w3.org/2000/svg"><circle r="1"/></svg>`))
	if mf, _, _, err := c.UploadMediaFromURL(ctx, srv.URL+"/logo.html", ""); err != nil || filepath.Ext(mf.Filename) != ".svg" {
		t.Fatalf("SVG from URL: %+v, %v", mf, err)
	}

	for _, bad := range []string{
		`<html><svg xmlns="http://www.w3.org/2000/svg"/></html>`,
		`<svg xmlns="http://www.w3.org/1999/xhtml"/>`,
		`<x:svg xmlns:x="urn:other"/>`,
		`<!DOCTYPE html><svg/>`,
		`hello <svg/>`,
		`<?xml version="1.0"?><notsvg/>`,
		`<svg`,
	} {
		if _, _, _, err := c.UploadMediaBytes(ctx, []byte(bad), "x.svg"); err == nil {
			t.Fatalf("%q accepted", bad)
		} else {
			wantStatus(t, err, http.StatusUnsupportedMediaType)
		}
	}
	if n := mediaCount(t, repo); n != 1+len(svgs)+1 {
		t.Fatalf("rows = %d", n)
	}
}
