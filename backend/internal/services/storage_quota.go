package services

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const storageQuotaCacheTTL = 60 * time.Second

// StorageQuota enforces a byte limit over the database files plus the upload
// directory. The measured total is cached for a minute and dropped by
// Invalidate after uploads and deletions. Uploads in flight hold reservations
// (pending) that count on top of the measured total, so concurrent uploads
// see each other. It is a soft limit: bytes written after the check (image
// variants, a larger re-encode) are added to the reservation but never refuse
// the upload that wrote them.
type StorageQuota struct {
	limit     int64
	files     []string
	uploadDir string
	now       func() time.Time

	mu         sync.Mutex
	used       int64
	measuredAt time.Time
	valid      bool
	pending    int64 // bytes reserved by uploads in flight
}

func newStorageQuota(limitBytes int64, files []string, uploadDir string) *StorageQuota {
	return &StorageQuota{limit: limitBytes, files: files, uploadDir: uploadDir, now: time.Now}
}

// Reserve reports whether addBytes more bytes fit under the limit, counting
// the measured total plus every reservation still held. If they fit, they
// are reserved until the returned reservation is released; the caller must
// defer Release. When it returns false or an error nothing is reserved, and
// Release is a no-op.
func (q *StorageQuota) Reserve(addBytes int64) (*QuotaReservation, bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.valid || q.now().Sub(q.measuredAt) >= storageQuotaCacheTTL {
		used, err := q.measure()
		if err != nil {
			return &QuotaReservation{}, false, err
		}
		q.used, q.measuredAt, q.valid = used, q.now(), true
	}
	if q.used+q.pending+addBytes > q.limit {
		return &QuotaReservation{}, false, nil
	}
	q.pending += addBytes
	return &QuotaReservation{q: q, n: addBytes}, true, nil
}

// QuotaReservation is bytes held against a StorageQuota by one upload.
type QuotaReservation struct {
	q *StorageQuota
	n int64
}

// Add grows the reservation by n bytes written after the check (variants),
// so uploads still in flight see them before the next re-measure. It never
// refuses: the quota is a soft limit.
func (r *QuotaReservation) Add(n int64) {
	if r.q == nil || n <= 0 {
		return
	}
	r.q.mu.Lock()
	r.q.pending += n
	r.n += n
	r.q.mu.Unlock()
}

// Release gives the reserved bytes back. Call it after Invalidate on
// success, so the next check re-measures the written files; it is safe to
// call more than once.
func (r *QuotaReservation) Release() {
	if r.q == nil {
		return
	}
	r.q.mu.Lock()
	r.q.pending -= r.n
	r.n = 0
	r.q.mu.Unlock()
}

// Invalidate forces the next Reserve to re-measure.
func (q *StorageQuota) Invalidate() {
	q.mu.Lock()
	q.valid = false
	q.mu.Unlock()
}

func (q *StorageQuota) measure() (int64, error) {
	var total int64
	for _, f := range q.files {
		info, err := os.Lstat(f)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if info.Mode().IsRegular() {
			total += info.Size()
		}
	}
	err := filepath.WalkDir(q.uploadDir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		return 0, err
	}
	return total, nil
}

// NewStorageQuota limits the database files plus uploadDir to limitBytes.
func NewStorageQuota(limitBytes int64, files []string, uploadDir string) *StorageQuota {
	return newStorageQuota(limitBytes, files, uploadDir)
}

// Pending returns the bytes reserved by uploads in flight.
func (q *StorageQuota) Pending() int64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.pending
}
