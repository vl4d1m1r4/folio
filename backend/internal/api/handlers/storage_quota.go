package handlers

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const storageQuotaCacheTTL = 60 * time.Second

// storageQuota enforces a byte limit over the database files plus the upload
// directory. The measured total is cached for a minute and dropped by
// Invalidate after uploads and deletions.
type storageQuota struct {
	limit     int64
	files     []string
	uploadDir string
	now       func() time.Time

	mu         sync.Mutex
	used       int64
	measuredAt time.Time
	valid      bool
}

func newStorageQuota(limitBytes int64, files []string, uploadDir string) *storageQuota {
	return &storageQuota{limit: limitBytes, files: files, uploadDir: uploadDir, now: time.Now}
}

// Allows reports whether addBytes more bytes fit under the limit.
func (q *storageQuota) Allows(addBytes int64) (bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.valid || q.now().Sub(q.measuredAt) >= storageQuotaCacheTTL {
		used, err := q.measure()
		if err != nil {
			return false, err
		}
		q.used, q.measuredAt, q.valid = used, q.now(), true
	}
	return q.used+addBytes <= q.limit, nil
}

// Invalidate forces the next Allows to re-measure.
func (q *storageQuota) Invalidate() {
	q.mu.Lock()
	q.valid = false
	q.mu.Unlock()
}

func (q *storageQuota) measure() (int64, error) {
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

// NewStorageQuota is the exported constructor for use from cmd/server.
func NewStorageQuota(limitBytes int64, files []string, uploadDir string) *storageQuota {
	return newStorageQuota(limitBytes, files, uploadDir)
}
