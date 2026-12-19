package services

import (
	"os"
	"path/filepath"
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

func allows(q *StorageQuota, n int64) bool {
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
