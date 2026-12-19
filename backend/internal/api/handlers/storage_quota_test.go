package handlers

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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

// Release frees the reserved bytes (once, however often it is called), and

// Add grows a reservation so others see bytes written after the check.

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
	if q.Pending() != 0 {
		t.Fatalf("pending = %d after a failed upload, want 0", q.Pending())
	}
	c, rec = uploadRequest(t, "a.png", pngData(t, 64, 64))
	if err := h.UploadMedia(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: status = %d, want 201", rec.Code)
	}
	if q.Pending() != 0 {
		t.Fatalf("pending = %d after an upload, want 0", q.Pending())
	}
}
