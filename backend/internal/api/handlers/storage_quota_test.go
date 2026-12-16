package handlers

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeSized(t *testing.T, path string, n int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, n), 0644); err != nil {
		t.Fatal(err)
	}
}

func dirUsage(t *testing.T, dir string) int64 {
	t.Helper()
	var total int64
	err := filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return total
}

func TestStorageQuota_AllowsUpToLimit(t *testing.T) {
	root := t.TempDir()
	db := filepath.Join(root, "blog.db")
	wal := db + "-wal"
	writeSized(t, db, 100)
	writeSized(t, wal, 50)
	uploads := filepath.Join(root, "uploads")
	writeSized(t, filepath.Join(uploads, "sub", "a.bin"), 200)

	q := newStorageQuota(400, []string{db, wal, db + "-shm", filepath.Join(root, "commerce.db")}, uploads)
	ok, err := q.Allows(50)
	if err != nil || !ok {
		t.Fatalf("Allows(50) = %v, %v; want true, nil", ok, err)
	}
	ok, err = q.Allows(51)
	if err != nil || ok {
		t.Fatalf("Allows(51) = %v, %v; want false, nil", ok, err)
	}
}

func TestStorageQuota_CachesUntilInvalidated(t *testing.T) {
	uploads := t.TempDir()
	writeSized(t, filepath.Join(uploads, "a.bin"), 100)
	q := newStorageQuota(250, nil, uploads)
	now := time.Now()
	q.now = func() time.Time { return now }

	if ok, _ := q.Allows(100); !ok {
		t.Fatal("first Allows(100) should be true")
	}
	writeSized(t, filepath.Join(uploads, "b.bin"), 100)
	now = now.Add(30 * time.Second)
	if ok, _ := q.Allows(100); !ok {
		t.Fatal("cached result should be unchanged within 60s")
	}
	q.Invalidate()
	if ok, _ := q.Allows(100); ok {
		t.Fatal("after Invalidate the new file should count")
	}

	// Separate instance for TTL expiry.
	uploads2 := t.TempDir()
	writeSized(t, filepath.Join(uploads2, "a.bin"), 100)
	q2 := newStorageQuota(250, nil, uploads2)
	now2 := time.Now()
	q2.now = func() time.Time { return now2 }
	if ok, _ := q2.Allows(100); !ok {
		t.Fatal("first Allows(100) should be true")
	}
	writeSized(t, filepath.Join(uploads2, "b.bin"), 100)
	now2 = now2.Add(61 * time.Second)
	if ok, _ := q2.Allows(100); ok {
		t.Fatal("after 61s the new file should count")
	}
}

const quotaBody = `{"error":"Storage limit reached. Delete media or buy more storage."}`

func TestUploadMedia_RefusedOverQuota(t *testing.T) {
	h, repo, dir := newMediaTestHandler(t)
	h.SetStorageQuota(newStorageQuota(dirUsage(t, dir)+10, nil, dir))
	before := dirUsage(t, dir)

	c, rec := uploadRequest(t, "a.png", pngData(t, 64, 64))
	if err := h.UploadMedia(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != quotaBody {
		t.Fatalf("body = %s", got)
	}
	if after := dirUsage(t, dir); after != before {
		t.Fatalf("upload dir changed: %d -> %d", before, after)
	}
	list, total, err := repo.ListMediaFiles(context.Background(), 10, 0)
	if err != nil || total != 0 || len(list) != 0 {
		t.Fatalf("media rows = %d (%v), want 0", total, err)
	}
}

func TestUploadMedia_NoQuotaUnchanged(t *testing.T) {
	h, _, _ := newMediaTestHandler(t)
	c, rec := uploadRequest(t, "a.png", pngData(t, 64, 64))
	if err := h.UploadMedia(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", rec.Code)
	}
}

func TestUploadMedia_InvalidatesQuotaAfterUpload(t *testing.T) {
	h, _, dir := newMediaTestHandler(t)
	data := pngData(t, 64, 64)
	// Room for one upload (the stored files are at most a few times the input size,
	// but the check only compares the incoming size) and not for a second one.
	q := newStorageQuota(int64(len(data))+1, nil, dir)
	h.SetStorageQuota(q)

	c, rec := uploadRequest(t, "a.png", data)
	if err := h.UploadMedia(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("first upload status = %d, want 201", rec.Code)
	}
	c, rec = uploadRequest(t, "b.png", data)
	if err := h.UploadMedia(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("second upload status = %d, want 413", rec.Code)
	}
}
