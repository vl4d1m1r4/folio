// Package builds runs site rebuilds one at a time, coalescing triggers that
// arrive while a build is running into a single follow-up build, and keeps a
// short history of recent builds.
package builds

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"sync"
	"time"
)

type Status string

const (
	Queued    Status = "queued"
	Running   Status = "running"
	Succeeded Status = "succeeded"
	Failed    Status = "failed"
)

const errorTailBytes = 4096

type Build struct {
	ID          int64      `json:"id"`
	Reason      string     `json:"reason"`
	TriggeredAt time.Time  `json:"triggered_at"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
	Status      Status     `json:"status"`
	ErrorTail   string     `json:"error_tail,omitempty"`
}

// Runner performs one build and returns its combined output.
type Runner func(ctx context.Context) ([]byte, error)

// ScriptRunner runs `bash script` with the current environment.
func ScriptRunner(script string) Runner {
	return func(ctx context.Context) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "bash", script)
		cmd.Env = os.Environ()
		return cmd.CombinedOutput()
	}
}

type entry struct {
	build   Build
	done    chan struct{} // closed when the build finishes
	waiters []chan error  // one buffered channel per Trigger caller
}

type Manager struct {
	run  Runner
	keep int

	mu      sync.Mutex
	nextID  int64
	running *entry
	queued  *entry
	items   map[int64]*entry
	order   []int64 // oldest first
}

func NewManager(run Runner, keep int) *Manager {
	if keep < 1 {
		keep = 1
	}
	return &Manager{run: run, keep: keep, items: map[int64]*entry{}}
}

// Trigger requests a build. If one is running, the request joins the single
// queued build (creating it if needed). Each caller gets its own buffered
// channel that receives that build's error (nil on success) exactly once.
func (m *Manager) Trigger(reason string) (int64, <-chan error) {
	ch := make(chan error, 1)
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.running != nil {
		if m.queued == nil {
			m.queued = m.newEntry(reason)
		}
		m.queued.waiters = append(m.queued.waiters, ch)
		return m.queued.build.ID, ch
	}
	e := m.newEntry(reason)
	e.waiters = append(e.waiters, ch)
	m.start(e)
	return e.build.ID, ch
}

// newEntry registers a queued build. Caller holds m.mu.
func (m *Manager) newEntry(reason string) *entry {
	m.nextID++
	e := &entry{
		build: Build{ID: m.nextID, Reason: reason, TriggeredAt: time.Now(), Status: Queued},
		done:  make(chan struct{}),
	}
	m.items[e.build.ID] = e
	m.order = append(m.order, e.build.ID)
	for len(m.order) > m.keep {
		old := m.order[0]
		if m.items[old] == m.running || m.items[old] == m.queued {
			break
		}
		delete(m.items, old)
		m.order = m.order[1:]
	}
	return e
}

// start marks e running and launches it. Caller holds m.mu.
func (m *Manager) start(e *entry) {
	now := time.Now()
	e.build.StartedAt = &now
	e.build.Status = Running
	m.running = e
	go m.execute(e)
}

func (m *Manager) execute(e *entry) {
	out, err := m.run(context.Background())
	var result error
	if err != nil {
		log.Printf("[site rebuild] ERROR: %v\n%s", err, out)
		result = fmt.Errorf("%w: %s", err, out)
	} else {
		log.Printf("[site rebuild] OK: %s", out)
	}

	m.mu.Lock()
	now := time.Now()
	e.build.FinishedAt = &now
	if err != nil {
		e.build.Status = Failed
		tail := out
		if len(tail) > errorTailBytes {
			tail = tail[len(tail)-errorTailBytes:]
		}
		if len(tail) == 0 {
			tail = []byte(err.Error())
		}
		e.build.ErrorTail = string(tail)
	} else {
		e.build.Status = Succeeded
	}
	waiters := e.waiters
	e.waiters = nil
	m.running = nil
	if m.queued != nil {
		next := m.queued
		m.queued = nil
		m.start(next)
	}
	m.mu.Unlock()

	close(e.done)
	for _, w := range waiters {
		w <- result
	}
}

func (m *Manager) Get(id int64) (Build, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.items[id]
	if !ok {
		return Build{}, false
	}
	return e.build, true
}

func (m *Manager) Latest() (Build, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.order) == 0 {
		return Build{}, false
	}
	return m.items[m.order[len(m.order)-1]].build, true
}

// Wait returns once build id has finished or ctx is done, with the build's
// state at that moment. ok is false when the build is unknown (or evicted).
func (m *Manager) Wait(ctx context.Context, id int64) (Build, bool) {
	m.mu.Lock()
	e, ok := m.items[id]
	m.mu.Unlock()
	if !ok {
		return Build{}, false
	}
	select {
	case <-e.done:
	case <-ctx.Done():
	}
	return m.Get(id)
}

var (
	defaultMu  sync.RWMutex
	defaultMgr *Manager
)

func SetDefault(m *Manager) {
	defaultMu.Lock()
	defaultMgr = m
	defaultMu.Unlock()
}

func Default() *Manager {
	defaultMu.RLock()
	defer defaultMu.RUnlock()
	return defaultMgr
}
