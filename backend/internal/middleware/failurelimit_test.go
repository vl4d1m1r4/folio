package middleware

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestFailureLimiter(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := NewFailureLimiter(3, 15*time.Minute)
	l.now = func() time.Time { return now }

	for i := 0; i < 3; i++ {
		if l.Blocked("alice") {
			t.Fatalf("blocked after %d failures", i)
		}
		l.Fail("alice")
		now = now.Add(time.Minute)
	}
	if !l.Blocked("alice") {
		t.Fatal("not blocked after 3 failures")
	}
	if l.Blocked("bob") {
		t.Fatal("limit leaked to another key")
	}
	// The first failure ages out of the window 15 minutes after it happened.
	now = time.Unix(1_000_000, 0).Add(15*time.Minute + time.Second)
	if l.Blocked("alice") {
		t.Fatal("still blocked once the oldest failure left the window")
	}
	l.Fail("alice")
	if !l.Blocked("alice") {
		t.Fatal("not blocked after a new failure")
	}
	l.Reset("alice")
	if l.Blocked("alice") {
		t.Fatal("blocked after reset")
	}
	// Keys with only expired failures are dropped.
	l.Fail("carol")
	now = now.Add(time.Hour)
	l.Fail("alice")
	if _, ok := l.fails["carol"]; ok {
		t.Fatal("expired key kept")
	}
}

// Begin admits at most max concurrent attempts per key, Forgive takes one
// back, and Reset clears the key.
func TestFailureLimiter_Begin(t *testing.T) {
	l := NewFailureLimiter(10, 15*time.Minute)
	var admitted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if l.Begin("alice") {
				admitted.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := admitted.Load(); n != 10 {
		t.Fatalf("admitted %d, want 10", n)
	}
	if l.Begin("alice") || !l.Blocked("alice") {
		t.Fatal("alice should be blocked")
	}
	l.Forgive("alice")
	if !l.Begin("alice") {
		t.Fatal("Forgive should free one attempt")
	}
	l.Reset("alice")
	if l.Blocked("alice") || !l.Begin("bob") {
		t.Fatal("Reset should clear alice, bob is separate")
	}
}
