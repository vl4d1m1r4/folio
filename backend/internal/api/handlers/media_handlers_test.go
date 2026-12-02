package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/labstack/echo/v4"

	"folio/internal/db"
	"folio/internal/models"
)

func newMediaTestHandler(t *testing.T) (*AdminHandler, *models.Repository, string) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	repo := models.NewRepository(database)
	uploadDir := t.TempDir()
	h := NewAdminHandler(repo, nil, uploadDir)
	// Main-file optimizer fake: writes a real (resized) PNG, as cwebp would write a WebP.
	h.optimize = func(_ []byte, dstPath string, width, height int, _ bool) error {
		return os.WriteFile(dstPath, pngData(t, width, height), 0644)
	}
	h.webp = func(_ image.Image, dstPath string, _ int) error {
		return os.WriteFile(dstPath, []byte("RIFF\x00\x00\x00\x00WEBP"), 0644)
	}
	return h, repo, uploadDir
}

func uploadRequest(t *testing.T, name string, data []byte) (echo.Context, *httptest.ResponseRecorder) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(data); err != nil {
		t.Fatal(err)
	}
	mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/media", &body)
	req.Header.Set(echo.HeaderContentType, mw.FormDataContentType())
	rec := httptest.NewRecorder()
	return echo.New().NewContext(req, rec), rec
}

func deleteRequest(id int64) (echo.Context, *httptest.ResponseRecorder) {
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/media/"+strconv.FormatInt(id, 10), nil)
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(req, rec)
	c.SetParamNames("id")
	c.SetParamValues(strconv.FormatInt(id, 10))
	return c, rec
}

func fileExists(t *testing.T, dir, name string) bool {
	t.Helper()
	if name == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}

func TestUploadMedia_RecordsVariants(t *testing.T) {
	h, _, dir := newMediaTestHandler(t)
	c, rec := uploadRequest(t, "photo.png", pngData(t, 2400, 1200))

	if err := h.UploadMedia(c); err != nil {
		t.Fatalf("UploadMedia: %v", err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var mf models.MediaFile
	if err := json.Unmarshal(rec.Body.Bytes(), &mf); err != nil {
		t.Fatal(err)
	}
	if mf.Width != 1920 || mf.Height != 960 || mf.ThumbFilename == "" || mf.OGFilename == "" {
		t.Fatalf("media = %+v", mf)
	}
	for _, name := range []string{mf.Filename, mf.ThumbFilename, mf.OGFilename} {
		if !fileExists(t, dir, name) {
			t.Fatalf("%s missing on disk", name)
		}
	}
}

func TestUploadMedia_VariantFailureStillSucceeds(t *testing.T) {
	h, _, dir := newMediaTestHandler(t)
	h.webp = func(image.Image, string, int) error { return errors.New("boom") }
	c, rec := uploadRequest(t, "photo.png", pngData(t, 800, 400))

	if err := h.UploadMedia(c); err != nil {
		t.Fatalf("UploadMedia: %v", err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var mf models.MediaFile
	if err := json.Unmarshal(rec.Body.Bytes(), &mf); err != nil {
		t.Fatal(err)
	}
	if mf.ThumbFilename != "" || mf.OGFilename != "" || mf.Width != 800 {
		t.Fatalf("media = %+v, want dimensions without variants", mf)
	}
	if !fileExists(t, dir, mf.Filename) {
		t.Fatal("main file missing")
	}
}

func seedMedia(t *testing.T, repo *models.Repository, dir string, onDisk ...string) int64 {
	t.Helper()
	for _, name := range onDisk {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	id, err := repo.CreateMediaFile(context.Background(), models.MediaFile{
		Filename: "m.webp", OriginalName: "m.png", MimeType: "image/webp", SizeBytes: 1,
		Width: 10, Height: 10, ThumbFilename: "m-thumb.webp", OGFilename: "m-og.jpg",
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestDeleteMedia_RemovesAllFiles(t *testing.T) {
	h, repo, dir := newMediaTestHandler(t)
	id := seedMedia(t, repo, dir, "m.webp", "m-thumb.webp", "m-og.jpg")

	c, rec := deleteRequest(id)
	if err := h.DeleteMedia(c); err != nil {
		t.Fatalf("DeleteMedia: %v", err)
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d", rec.Code)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("upload dir has %d files left", len(entries))
	}
	if mf, _ := repo.GetMediaFile(context.Background(), id); mf != nil {
		t.Fatal("media row still present")
	}
}

func TestDeleteMedia_MissingVariantOnDisk(t *testing.T) {
	h, repo, dir := newMediaTestHandler(t)
	id := seedMedia(t, repo, dir, "m.webp", "m-thumb.webp") // og file missing

	c, rec := deleteRequest(id)
	if err := h.DeleteMedia(c); err != nil {
		t.Fatalf("DeleteMedia: %v", err)
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d", rec.Code)
	}
	if fileExists(t, dir, "m.webp") || fileExists(t, dir, "m-thumb.webp") {
		t.Fatal("main or thumbnail file left on disk")
	}
}
