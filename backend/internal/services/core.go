package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"folio/internal/actor"
	"folio/internal/blocks"
	"folio/internal/builds"
	"folio/internal/changes"
	"folio/internal/config"
	"folio/internal/media"
	"folio/internal/models"
)

// Error is a service failure that callers (REST handlers, MCP tools) turn
// into a response. Path locates the offending input, e.g.
// "sections[2].config.align"; it may be empty.
type Error struct {
	Status  int
	Code    string
	Message string
	Path    string
}

func (e *Error) Error() string {
	if e.Path != "" {
		return e.Path + ": " + e.Message
	}
	return e.Message
}

func Invalid(msg string) *Error {
	return &Error{Status: http.StatusUnprocessableEntity, Code: "invalid", Message: msg}
}
func Conflict(msg string) *Error {
	return &Error{Status: http.StatusConflict, Code: "conflict", Message: msg}
}
func NotFound(msg string) *Error {
	return &Error{Status: http.StatusNotFound, Code: "not_found", Message: msg}
}
func Forbidden(msg string) *Error {
	return &Error{Status: http.StatusForbidden, Code: "forbidden", Message: msg}
}
func Unavailable(code, msg string) *Error {
	return &Error{Status: http.StatusServiceUnavailable, Code: code, Message: msg}
}
func Gateway(msg string) *Error {
	return &Error{Status: http.StatusBadGateway, Code: "bad_gateway", Message: msg}
}

// AsError finds a *Error in err's chain.
func AsError(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// WriteResult describes a completed write.
type WriteResult struct {
	ChangeSetID string
	BuildID     int64
	Warnings    []string
	build       <-chan error
}

// WaitBuild waits up to d for the write's build. finished is false on
// timeout. A write that started no build counts as finished with no error.
func (w WriteResult) WaitBuild(d time.Duration) (err error, finished bool) {
	if w.build == nil {
		return nil, true
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case err := <-w.build:
		return err, true
	case <-t.C:
		return nil, false
	}
}

type CoreConfig struct {
	Repo            *models.Repository
	Blocks          *blocks.Registry
	Builds          *builds.Manager
	UploadDir       string
	CommerceEnabled bool
	// AfterShopSave resyncs the commerce catalog after a settings write that
	// changed the shop currency or the languages; nil when commerce is off.
	AfterShopSave func(ctx context.Context) error
	// MediaOptimize converts uploaded JPEG/PNG to WebP; nil means cwebp.
	MediaOptimize ImageOptimizer
	// MediaWebP encodes thumbnails; nil means cwebp.
	MediaWebP media.WebPEncoder
	// StorageQuota refuses uploads past the storage limit; nil means none.
	StorageQuota *StorageQuota
	// Fetcher downloads URL uploads; nil means NewURLFetcher().
	Fetcher *URLFetcher
	// SiteConfig supplies the config.yaml languages, the fallback when the
	// "languages" setting is empty (catalog titles, staff validation).
	SiteConfig *config.Config
	// CatalogSyncer pushes product changes to commerce; nil when commerce
	// is off.
	CatalogSyncer CatalogSyncer
	// Booking is the commerce booking API; nil when commerce is off, which
	// makes every booking call fail with ErrBookingDisabled. Never set it to
	// a typed nil.
	Booking BookingAPI
}

// Core holds what every service shares: the repository, block schemas,
// builds, and the entity kinds that change sets can snapshot and restore.
type Core struct {
	repo            *models.Repository
	blocks          *blocks.Registry
	builds          *builds.Manager
	uploadDir       string
	commerceEnabled bool
	afterShopSave   func(ctx context.Context) error
	mediaOptimize   ImageOptimizer
	mediaWebP       media.WebPEncoder
	quota           atomic.Pointer[StorageQuota]
	fetcher         *URLFetcher
	// mediaRemovals holds the files of uploads an undo deleted, keyed by
	// entity key, until the undo commits (see registerMedia).
	mediaRemovals sync.Map
	siteConfig    *config.Config
	// syncer pushes catalog changes to commerce; nil when commerce is off.
	syncer CatalogSyncer
	// booking reaches commerce calendars, rules and booking settings; nil
	// when commerce is off.
	booking BookingAPI
	// bookingMu serializes booking writes, each from its before-read to its
	// change-set record (see writeRemote). Undo must hold it while it checks
	// and restores booking entities, so no agent write slips in between.
	bookingMu sync.Mutex
	// syncMu serializes pushes so an older product state is never pushed last.
	syncMu sync.Mutex
	// staffResyncs holds, per staff entity key, the calendars whose products
	// an undo must push again once it commits (see registerStaff).
	staffResyncs sync.Map
	// entities is filled by register during construction and only read
	// afterwards, so it needs no lock.
	entities map[changes.EntityType]entityKind
}

func NewCore(cfg CoreConfig) *Core {
	c := &Core{
		repo:            cfg.Repo,
		blocks:          cfg.Blocks,
		builds:          cfg.Builds,
		uploadDir:       cfg.UploadDir,
		commerceEnabled: cfg.CommerceEnabled,
		afterShopSave:   cfg.AfterShopSave,
		mediaOptimize:   cfg.MediaOptimize,
		mediaWebP:       cfg.MediaWebP,
		fetcher:         cfg.Fetcher,
		siteConfig:      cfg.SiteConfig,
		syncer:          cfg.CatalogSyncer,
		booking:         cfg.Booking,
		entities:        map[changes.EntityType]entityKind{},
	}
	if c.mediaOptimize == nil {
		c.mediaOptimize = OptimizeImageWithCWebP
	}
	if c.mediaWebP == nil {
		c.mediaWebP = media.CWebP
	}
	if c.fetcher == nil {
		c.fetcher = NewURLFetcher()
	}
	c.quota.Store(cfg.StorageQuota)
	c.registerPages()
	c.registerArticles()
	c.registerSettings()
	c.registerMedia()
	c.registerProducts()
	c.registerCategories()
	c.registerStaff()
	c.registerBooking()
	return c
}

// entityKind tells change sets how to read and restore one entity type.
type entityKind struct {
	// state returns the entity's full current state and whether it exists.
	state func(ctx context.Context, r *models.Repository, key string) ([]byte, bool, error)
	// restore puts the entity back to before (deleting it when !exists).
	restore func(ctx context.Context, r *models.Repository, key string, before []byte, exists bool) (note string, err error)
	// remote is true for entities that live outside Folio's database
	// (commerce), which undo restores after the Folio transaction.
	remote bool
	// afterRestore runs after the restore is committed, e.g. to resync.
	afterRestore func(ctx context.Context, key string) error
}

func (c *Core) register(t changes.EntityType, k entityKind) {
	c.entities[t] = k
}

// Writer is handed to a write's callback. Repo is bound to the write's
// transaction.
type Writer struct {
	Repo *models.Repository

	ctx     context.Context
	core    *Core
	setID   string
	tracked []changes.Ref
	seen    map[changes.Ref]bool
	// setOK is true once the set was found writable in this transaction.
	setOK bool
}

// checkSet fails with ChangeSetUnavailable unless the write's set is still
// open and not undone. The MCP tools check the set before the write, but an
// undo may close it in between; checking again inside the write's
// transaction (which SQLite serializes with the undo's) closes that gap.
func (w *Writer) checkSet() error {
	if w.setOK {
		return nil
	}
	if err := w.Repo.CheckChangeSetWritable(w.ctx, w.setID); err != nil {
		if errors.Is(err, models.ErrChangeSetUnavailable) {
			return ChangeSetUnavailable(w.setID)
		}
		return internalError("failed to load the change set", err)
	}
	w.setOK = true
	return nil
}

func (w *Writer) kind(ref changes.Ref) (entityKind, error) {
	k, ok := w.core.entities[ref.Type]
	if !ok || k.state == nil {
		return entityKind{}, fmt.Errorf("services: entity type %q is not registered", ref.Type)
	}
	return k, nil
}

func (w *Writer) remember(ref changes.Ref) {
	if !w.seen[ref] {
		w.seen[ref] = true
		w.tracked = append(w.tracked, ref)
	}
}

// Track snapshots ref's current state as its before, the first time the
// change set touches it. Call it before modifying the entity. Without a
// change set it does nothing.
//
// On a later touch the before is kept, so the current state must still be
// the set's own last write: if it isn't (the admin or another set changed
// the entity in between), the entity is marked tainted and undo refuses it,
// since restoring the first-touch before would silently drop that change.
func (w *Writer) Track(ref changes.Ref) error {
	if w.setID == "" || w.seen[ref] {
		return nil
	}
	k, err := w.kind(ref)
	if err != nil {
		return err
	}
	if err := w.checkSet(); err != nil {
		return err
	}
	state, exists, err := k.state(w.ctx, w.Repo, ref.Key)
	if err != nil {
		return fmt.Errorf("snapshot %s %s: %w", ref.Type, ref.Key, err)
	}
	if !exists {
		state = nil
	}
	first, err := w.Repo.RecordEntityBefore(w.ctx, w.setID, string(ref.Type), ref.Key, state, exists)
	if err != nil {
		return err
	}
	if !first {
		if err := w.Repo.TaintEntityIfChanged(w.ctx, w.setID, string(ref.Type), ref.Key, changes.Hash(state, exists)); err != nil {
			return err
		}
	}
	w.remember(ref)
	return nil
}

// Created records ref as absent before this change set. Call it after the
// insert that gives the entity its key. Without a change set it does nothing.
func (w *Writer) Created(ref changes.Ref) error {
	if w.setID == "" {
		return nil
	}
	if _, err := w.kind(ref); err != nil {
		return err
	}
	if err := w.checkSet(); err != nil {
		return err
	}
	if _, err := w.Repo.RecordEntityBefore(w.ctx, w.setID, string(ref.Type), ref.Key, nil, false); err != nil {
		return err
	}
	w.remember(ref)
	return nil
}

// finish stores the after-hash of every tracked entity and touches the set.
func (w *Writer) finish() error {
	if w.setID == "" {
		return nil
	}
	for _, ref := range w.tracked {
		k, _ := w.kind(ref)
		state, exists, err := k.state(w.ctx, w.Repo, ref.Key)
		if err != nil {
			return fmt.Errorf("hash %s %s: %w", ref.Type, ref.Key, err)
		}
		if err := w.Repo.SetEntityAfterHash(w.ctx, w.setID, string(ref.Type), ref.Key, changes.Hash(state, exists)); err != nil {
			return err
		}
	}
	return w.Repo.TouchChangeSet(w.ctx, w.setID)
}

// write runs fn in one transaction. With a change set on the actor, the
// entities fn tracks get their before snapshot (first touch only) and
// after-hash in that same transaction, and the set is touched.
func (c *Core) write(ctx context.Context, fn func(w *Writer) error) (WriteResult, error) {
	setID := actor.From(ctx).ChangeSetID
	err := c.repo.InTx(ctx, func(tx *models.Repository) error {
		w := &Writer{Repo: tx, ctx: ctx, core: c, setID: setID, seen: map[changes.Ref]bool{}}
		if err := fn(w); err != nil {
			return err
		}
		return w.finish()
	})
	if err != nil {
		return WriteResult{}, err
	}
	return WriteResult{ChangeSetID: setID}, nil
}

// rebuild triggers a site build when legacy is true (a REST path that has
// always rebuilt) or the actor is an agent; otherwise it returns 0, nil.
func (c *Core) rebuild(ctx context.Context, legacy bool) (int64, <-chan error) {
	a := actor.From(ctx)
	if !legacy && a.Kind != actor.Agent {
		return 0, nil
	}
	m := c.builds
	if m == nil {
		m = builds.Default()
	}
	if m == nil {
		return 0, nil
	}
	reason := "admin"
	if a.Kind == actor.Agent {
		reason = "agent"
	}
	return m.Trigger(reason)
}

// ChangeSetUnavailableCode is the error code of a write into a change set
// that is closed, undone or gone.
const ChangeSetUnavailableCode = "change_set_unavailable"

// ChangeSetUnavailable refuses a write into change set id, which is closed,
// undone, gone or another credential's.
func ChangeSetUnavailable(id string) *Error {
	return &Error{Status: http.StatusConflict, Code: ChangeSetUnavailableCode,
		Message: fmt.Sprintf("change set %s is closed or belongs to another connection; call begin_change", id)}
}
