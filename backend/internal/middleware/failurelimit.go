package middleware

import (
	"sync"
	"time"
)

// FailureLimiter counts failed attempts per key (e.g. a username) in a
// sliding window. Unlike RateLimit it counts only what the caller reports as
// a failure, and the key can come from anywhere, not just the client IP.
type FailureLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	fails  map[string][]time.Time
	now    func() time.Time
}

// NewFailureLimiter blocks a key once it has max failures within window.
func NewFailureLimiter(max int, window time.Duration) *FailureLimiter {
	return &FailureLimiter{max: max, window: window, fails: map[string][]time.Time{}, now: time.Now}
}

// prune drops failures older than the window, and keys left with none.
// Callers hold mu.
func (l *FailureLimiter) prune(now time.Time) {
	since := now.Add(-l.window)
	for k, ts := range l.fails {
		i := 0
		for i < len(ts) && !ts[i].After(since) {
			i++
		}
		if i == len(ts) {
			delete(l.fails, k)
		} else if i > 0 {
			l.fails[k] = ts[i:]
		}
	}
}

// Blocked reports whether key has used up its failures for now.
func (l *FailureLimiter) Blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.prune(l.now())
	return len(l.fails[key]) >= l.max
}

// Fail records a failure for key.
func (l *FailureLimiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.prune(now)
	l.fails[key] = append(l.fails[key], now)
}

// Begin counts an attempt for key before it is checked, atomically: it
// returns false, recording nothing, when key has used up its failures, and
// otherwise records the attempt as a failure and returns true. Concurrent
// attempts thus can't all pass a check before any failure lands. On success
// the caller calls Reset; Forgive takes back an attempt that was never
// checked.
func (l *FailureLimiter) Begin(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.prune(now)
	if len(l.fails[key]) >= l.max {
		return false
	}
	l.fails[key] = append(l.fails[key], now)
	return true
}

// Forgive takes back one attempt recorded by Begin (the newest) that turned
// out not to be checked.
func (l *FailureLimiter) Forgive(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ts := l.fails[key]
	switch {
	case len(ts) <= 1:
		delete(l.fails, key)
	default:
		l.fails[key] = ts[:len(ts)-1]
	}
}

// Reset forgets key's failures (after a success).
func (l *FailureLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, key)
}
