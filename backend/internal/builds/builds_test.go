package builds

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func recv(t *testing.T, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for build")
		return nil
	}
}

func TestTriggerCoalesces(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, 4)
	var runs atomic.Int32
	m := NewManager(func(ctx context.Context) ([]byte, error) {
		runs.Add(1)
		started <- struct{}{}
		<-release
		return nil, nil
	}, 50)

	a, chA := m.Trigger("a")
	<-started
	b, chB := m.Trigger("b")
	c, chC := m.Trigger("c")
	if a == b || b != c {
		t.Fatalf("ids a=%d b=%d c=%d", a, b, c)
	}
	if got, _ := m.Get(b); got.Status != Queued {
		t.Fatalf("status %q, want queued", got.Status)
	}
	release <- struct{}{}
	recv(t, chA)
	<-started
	release <- struct{}{}
	// Every coalesced caller must be notified.
	recv(t, chB)
	recv(t, chC)
	if n := runs.Load(); n != 2 {
		t.Fatalf("runner ran %d times, want 2", n)
	}
}

func TestFailedBuildKeepsTail(t *testing.T) {
	out := bytes.Repeat([]byte("x"), 9999)
	out = append(out, 'Z')
	m := NewManager(func(ctx context.Context) ([]byte, error) { return out, errors.New("boom") }, 50)
	id, ch := m.Trigger("t")
	if err := recv(t, ch); err == nil {
		t.Fatal("want error")
	}
	b, _ := m.Wait(context.Background(), id)
	if b.Status != Failed || len(b.ErrorTail) != 4096 || !strings.HasSuffix(b.ErrorTail, "Z") {
		t.Fatalf("status %q tail len %d", b.Status, len(b.ErrorTail))
	}
}

func TestRingKeepsLast50(t *testing.T) {
	m := NewManager(func(ctx context.Context) ([]byte, error) { return nil, nil }, 50)
	for i := 0; i < 60; i++ {
		_, ch := m.Trigger("r")
		recv(t, ch)
	}
	if _, ok := m.Get(1); ok {
		t.Fatal("build 1 should be evicted")
	}
	if _, ok := m.Get(60); !ok {
		t.Fatal("build 60 should be kept")
	}
	if b, ok := m.Latest(); !ok || b.ID != 60 {
		t.Fatalf("latest %+v", b)
	}
}

func TestWaitHonoursContext(t *testing.T) {
	release := make(chan struct{})
	m := NewManager(func(ctx context.Context) ([]byte, error) { <-release; return nil, nil }, 50)
	id, ch := m.Trigger("w")
	defer func() { close(release); recv(t, ch) }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	b, ok := m.Wait(ctx, id)
	if !ok || b.Status != Running {
		t.Fatalf("ok=%v status=%q", ok, b.Status)
	}
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func TestLogLines(t *testing.T) {
	buf := &syncBuf{}
	log.SetOutput(buf)
	defer log.SetOutput(os.Stderr)
	m := NewManager(func(ctx context.Context) ([]byte, error) { return []byte("fine"), nil }, 50)
	_, ch := m.Trigger("ok")
	recv(t, ch)
	m2 := NewManager(func(ctx context.Context) ([]byte, error) { return []byte("bad"), errors.New("e") }, 50)
	_, ch = m2.Trigger("bad")
	recv(t, ch)
	s := buf.String()
	if !strings.Contains(s, "[site rebuild] OK:") || !strings.Contains(s, "[site rebuild] ERROR:") {
		t.Fatalf("log output: %q", s)
	}
}
