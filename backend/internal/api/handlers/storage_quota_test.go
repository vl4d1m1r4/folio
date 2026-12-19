package handlers

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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

// allows checks whether n bytes fit, without keeping the reservation.
func allows(q *storageQuota, n int64) bool {
	r, ok, _ := q.Reserve(n)
	r.Release()
	return ok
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
	r, ok, err := q.Reserve(50)
	if err != nil || !ok {
		t.Fatalf("Reserve(50) = %v, %v; want true, nil", ok, err)
	}
	r.Release()
	_, ok, err = q.Reserve(51)
	if err != nil || ok {
		t.Fatalf("Reserve(51) = %v, %v; want false, nil", ok, err)
	}
}

func TestStorageQuota_CachesUntilInvalidated(t *testing.T) {
	uploads := t.TempDir()
	writeSized(t, filepath.Join(uploads, "a.bin"), 100)
	q := newStorageQuota(250, nil, uploads)
	now := time.Now()
	q.now = func() time.Time { return now }

	if ok := allows(q, 100); !ok {
		t.Fatal("first Allows(100) should be true")
	}
	writeSized(t, filepath.Join(uploads, "b.bin"), 100)
	now = now.Add(30 * time.Second)
	if ok := allows(q, 100); !ok {
		t.Fatal("cached result should be unchanged within 60s")
	}
	q.Invalidate()
	if ok := allows(q, 100); ok {
		t.Fatal("after Invalidate the new file should count")
	}

	// Separate instance for TTL expiry.
	uploads2 := t.TempDir()
	writeSized(t, filepath.Join(uploads2, "a.bin"), 100)
	q2 := newStorageQuota(250, nil, uploads2)
	now2 := time.Now()
	q2.now = func() time.Time { return now2 }
	if ok := allows(q2, 100); !ok {
		t.Fatal("first Allows(100) should be true")
	}
	writeSized(t, filepath.Join(uploads2, "b.bin"), 100)
	now2 = now2.Add(61 * time.Second)
	if ok := allows(q2, 100); ok {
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

// Concurrent reservations see each other: of 20 requests for 100 bytes
// under a 1000-byte quota, exactly 10 are allowed.
func TestStorageQuota_ConcurrentReservations(t *testing.T) {
	q := newStorageQuota(1000, nil, t.TempDir())
	var allowed atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, ok, err := q.Reserve(100); err == nil && ok {
				allowed.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if got := allowed.Load(); got != 10 {
		t.Fatalf("allowed = %d, want 10", got)
	}
}

// Release frees the reserved bytes (once, however often it is called), and
// Add grows a reservation so others see bytes written after the check.
func TestStorageQuota_ReleaseAndAdd(t *testing.T) {
	q := newStorageQuota(1000, nil, t.TempDir())
	r, ok, _ := q.Reserve(600)
	if !ok {
		t.Fatal("first Reserve(600) should fit")
	}
	if allows(q, 600) {
		t.Fatal("second Reserve(600) should not fit while the first is held")
	}
	r.Release()
	r.Release()
	if !allows(q, 1000) {
		t.Fatal("after Release the whole quota should be free")
	}
	r, _, _ = q.Reserve(100)
	r.Add(500)
	if allows(q, 401) {
		t.Fatal("Add should count against the quota")
	}
	r.Release()
	if q.pending != 0 {
		t.Fatalf("pending = %d after release, want 0", q.pending)
	}
}

// Every upload, failed or successful, gives its reservation back.
func TestUploadMedia_ReleasesReservation(t *testing.T) {
	h, _, dir := newMediaTestHandler(t)
	q := newStorageQuota(1<<30, nil, dir)
	h.SetStorageQuota(q)

	c, rec := uploadRequest(t, "bad.png", []byte("\x89PNG\r\n\x1a\nnot a real png"))
	if err := h.UploadMedia(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("invalid image: status = %d, want 415", rec.Code)
	}
	if q.pending != 0 {
		t.Fatalf("pending = %d after a failed upload, want 0", q.pending)
	}
	c, rec = uploadRequest(t, "a.png", pngData(t, 64, 64))
	if err := h.UploadMedia(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: status = %d, want 201", rec.Code)
	}
	if q.pending != 0 {
		t.Fatalf("pending = %d after an upload, want 0", q.pending)
	}
}
