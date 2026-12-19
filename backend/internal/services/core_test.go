package services

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"folio/internal/actor"
	"folio/internal/builds"
	"folio/internal/changes"
	"folio/internal/db"
	"folio/internal/models"
)

const scratchKey = "scratch_test_key"

func newTestCore(t *testing.T) (*Core, *models.Repository) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	repo := models.NewRepository(database)
	c := NewCore(CoreConfig{Repo: repo})
	// A test entity kind over one scratch setting key.
	c.register("scratch", entityKind{
		state: func(ctx context.Context, r *models.Repository, key string) ([]byte, bool, error) {
			v, _, ok, err := r.GetSettingRow(ctx, key)
			return []byte(v), ok, err
		},
	})
	return c, repo
}

func agentCtx(setID string) context.Context {
	return actor.With(context.Background(), actor.Actor{Kind: actor.Agent, Owner: "pat:1", ChangeSetID: setID})
}

func setScratch(ctx context.Context, c *Core, value string) (WriteResult, error) {
	return c.write(ctx, func(w *Writer) error {
		if err := w.Track(changes.Ref{Type: "scratch", Key: scratchKey}); err != nil {
			return err
		}
		return w.Repo.SetSetting(ctx, scratchKey, value)
	})
}

func TestWriteSnapshotsFirstBeforeOnly(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	if err := repo.SetSetting(ctx, scratchKey, `{"v":"orig"}`); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateChangeSet(ctx, models.ChangeSet{ID: "cs_1", Label: "l", Owner: "pat:1"}); err != nil {
		t.Fatal(err)
	}
	actx := agentCtx("cs_1")
	res, err := setScratch(actx, c, `{"v":"one"}`)
	if err != nil {
		t.Fatalf("write 1: %v", err)
	}
	if res.ChangeSetID != "cs_1" {
		t.Fatalf("ChangeSetID = %q", res.ChangeSetID)
	}
	if _, err := setScratch(actx, c, `{"v":"two"}`); err != nil {
		t.Fatalf("write 2: %v", err)
	}

	ents, err := repo.ListChangeEntities(ctx, "cs_1")
	if err != nil || len(ents) != 1 {
		t.Fatalf("entities: %+v, %v", ents, err)
	}
	e := ents[0]
	if string(e.Before) != `{"v":"orig"}` || !e.BeforeExists {
		t.Fatalf("before: %q exists=%v", e.Before, e.BeforeExists)
	}
	if want := changes.Hash([]byte(`{"v":"two"}`), true); e.AfterHash != want {
		t.Fatalf("after hash %q, want %q", e.AfterHash, want)
	}
}

func TestWriteCreatedRecordsAbsentBefore(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	repo.CreateChangeSet(ctx, models.ChangeSet{ID: "cs_c", Label: "l", Owner: "pat:1"})
	actx := agentCtx("cs_c")
	_, err := c.write(actx, func(w *Writer) error {
		if err := w.Repo.SetSetting(actx, scratchKey, `"new"`); err != nil {
			return err
		}
		return w.Created(changes.Ref{Type: "scratch", Key: scratchKey})
	})
	if err != nil {
		t.Fatal(err)
	}
	ents, _ := repo.ListChangeEntities(ctx, "cs_c")
	if len(ents) != 1 || ents[0].BeforeExists || ents[0].Before != nil ||
		ents[0].AfterHash != changes.Hash([]byte(`"new"`), true) {
		t.Fatalf("entities: %+v", ents)
	}
}

func TestWriteWithoutChangeSetRecordsNothing(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := actor.With(context.Background(), actor.Actor{Kind: actor.Admin, UserID: 1, Owner: "admin:1"})
	res, err := setScratch(ctx, c, `"x"`)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if res.ChangeSetID != "" {
		t.Fatalf("ChangeSetID = %q", res.ChangeSetID)
	}
	if v, _ := repo.GetSetting(ctx, scratchKey); v != `"x"` {
		t.Fatalf("value not written: %q", v)
	}
	if _, total, _ := repo.ListChangeSets(ctx, "", 10, 0); total != 0 {
		t.Fatalf("change sets recorded: %d", total)
	}
}

func TestWriteRollbackLeavesNoEntityRows(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	repo.SetSetting(ctx, scratchKey, `"orig"`)
	repo.CreateChangeSet(ctx, models.ChangeSet{ID: "cs_r", Label: "l", Owner: "pat:1"})
	boom := errors.New("boom")
	actx := agentCtx("cs_r")
	_, err := c.write(actx, func(w *Writer) error {
		if err := w.Track(changes.Ref{Type: "scratch", Key: scratchKey}); err != nil {
			return err
		}
		if err := w.Repo.SetSetting(actx, scratchKey, `"changed"`); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if ents, _ := repo.ListChangeEntities(ctx, "cs_r"); len(ents) != 0 {
		t.Fatalf("entity rows left: %+v", ents)
	}
	if v, _ := repo.GetSetting(ctx, scratchKey); v != `"orig"` {
		t.Fatalf("write not rolled back: %q", v)
	}
}

func TestTrackUnknownEntityType(t *testing.T) {
	c, repo := newTestCore(t)
	repo.CreateChangeSet(context.Background(), models.ChangeSet{ID: "cs_u", Label: "l", Owner: "pat:1"})
	_, err := c.write(agentCtx("cs_u"), func(w *Writer) error {
		return w.Track(changes.Ref{Type: "nope", Key: "1"})
	})
	if err == nil {
		t.Fatal("want error for an unregistered entity type")
	}
}

func TestRebuildOnlyForAgentsOrLegacy(t *testing.T) {
	var runs atomic.Int32
	mgr := builds.NewManager(func(context.Context) ([]byte, error) {
		runs.Add(1)
		return nil, nil
	}, 10)
	c := NewCore(CoreConfig{Builds: mgr})

	adminCtx := actor.With(context.Background(), actor.Actor{Kind: actor.Admin, UserID: 1})
	if id, ch := c.rebuild(adminCtx, false); id != 0 || ch != nil {
		t.Fatalf("admin, not legacy: got build %d", id)
	}
	id, ch := c.rebuild(adminCtx, true)
	if id == 0 || ch == nil {
		t.Fatal("admin, legacy: no build")
	}
	res := WriteResult{BuildID: id, build: ch}
	if err, done := res.WaitBuild(5 * time.Second); !done || err != nil {
		t.Fatalf("wait: %v, %v", err, done)
	}
	id, ch = c.rebuild(agentCtx(""), false)
	if id == 0 || ch == nil {
		t.Fatal("agent: no build")
	}
	<-ch
	if runs.Load() != 2 {
		t.Fatalf("runs = %d", runs.Load())
	}
}

func TestWaitBuild(t *testing.T) {
	if err, done := (WriteResult{}).WaitBuild(time.Millisecond); err != nil || !done {
		t.Fatalf("zero build: %v, %v", err, done)
	}
	ch := make(chan error, 1)
	if _, done := (WriteResult{build: ch}).WaitBuild(10 * time.Millisecond); done {
		t.Fatal("pending build reported finished")
	}
	ch <- errors.New("failed")
	if err, done := (WriteResult{build: ch}).WaitBuild(time.Second); !done || err == nil {
		t.Fatalf("finished build: %v, %v", err, done)
	}
}

func TestErrors(t *testing.T) {
	cases := []struct {
		err  *Error
		want int
	}{
		{Invalid("bad"), http.StatusUnprocessableEntity},
		{Conflict("c"), http.StatusConflict},
		{NotFound("n"), http.StatusNotFound},
		{Forbidden("f"), http.StatusForbidden},
		{Unavailable("commerce_down", "u"), http.StatusServiceUnavailable},
		{Gateway("g"), http.StatusBadGateway},
	}
	for _, tc := range cases {
		if tc.err.Status != tc.want || tc.err.Code == "" {
			t.Fatalf("%+v: want status %d", tc.err, tc.want)
		}
	}
	if Unavailable("commerce_down", "u").Code != "commerce_down" {
		t.Fatal("Unavailable must keep its code")
	}
	wrapped := errors.Join(errors.New("ctx"), &Error{Status: 422, Code: "invalid", Message: "must be x", Path: "sections[0]"})
	se, ok := AsError(wrapped)
	if !ok || se.Path != "sections[0]" {
		t.Fatalf("AsError: %+v, %v", se, ok)
	}
	if se.Error() != "sections[0]: must be x" {
		t.Fatalf("Error() = %q", se.Error())
	}
	if _, ok := AsError(errors.New("plain")); ok {
		t.Fatal("plain error matched")
	}
}
