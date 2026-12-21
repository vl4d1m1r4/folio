package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"folio/internal/actor"
	"folio/internal/changes"
	"folio/internal/commerce/commercetest"
	"folio/internal/models"
)

// undoAgent is an agent context of credential owner with every scope.
func undoAgent(owner string) context.Context {
	return actor.With(context.Background(), actor.Actor{Kind: actor.Agent, Owner: owner, Scopes: 1<<len(actor.AllScopes) - 1})
}

// adminPage creates a page as the admin (outside any change set).
func adminPage(t *testing.T, c *Core, slug string) *models.Page {
	t.Helper()
	p, _, err := c.CreatePage(adminCtx(), pageWith(slug, `[]`))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// retitlePage sets the page's English title, as whoever ctx says.
func retitlePage(t *testing.T, c *Core, ctx context.Context, id int64, title string) {
	t.Helper()
	p, err := c.GetPage(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	p.Translations[0].Title = title
	if _, _, err := c.UpdatePage(ctx, *p, knownAt(p)); err != nil {
		t.Fatalf("retitle page %d: %v", id, err)
	}
}

func pageTitle(t *testing.T, repo *models.Repository, id int64) string {
	t.Helper()
	p, err := repo.GetPageByID(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if p == nil {
		return "<absent>"
	}
	return p.Translations[0].Title
}

func wantConflict(t *testing.T, err error, refs ...changes.Ref) *ConflictError {
	t.Helper()
	var ce *ConflictError
	if !errors.As(err, &ce) {
		t.Fatalf("err = %v (%T), want *ConflictError", err, err)
	}
	if !slices.Equal(ce.Entities, refs) {
		t.Fatalf("conflict entities = %v, want %v (%v)", ce.Entities, refs, err)
	}
	wantServiceError(t, err, http.StatusConflict, UndoConflictCode)
	return ce
}

func wantPartial(t *testing.T, err error) *PartialUndoError {
	t.Helper()
	var pe *PartialUndoError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v (%T), want *PartialUndoError", err, err)
	}
	return pe
}

// changeSetCount is the number of change sets stored.
func changeSetCount(t *testing.T, repo *models.Repository) int {
	t.Helper()
	_, n, err := repo.ListChangeSets(context.Background(), "", 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func undoneBy(t *testing.T, repo *models.Repository, id string) string {
	t.Helper()
	cs, err := repo.GetChangeSet(context.Background(), id)
	if err != nil || cs == nil {
		t.Fatalf("set %s: %v %v", id, cs, err)
	}
	return cs.UndoneBy
}

func TestUndoUpdate(t *testing.T) {
	c, repo := newTestCore(t)
	p := adminPage(t, c, "about")
	retitlePage(t, c, agentSet(t, repo, "cs_1"), p.ID, "Agent")

	res, err := c.Undo(undoAgent("pat:1"), "cs_1")
	if err != nil {
		t.Fatalf("undo: %v", err)
	}
	if got := pageTitle(t, repo, p.ID); got != "Page" {
		t.Fatalf("title = %q, want Page", got)
	}
	if !slices.Equal(res.Restored, []changes.Ref{pageRef(p.ID)}) {
		t.Fatalf("restored = %v", res.Restored)
	}
	if res.UndoChangeSetID == "" || undoneBy(t, repo, "cs_1") != res.UndoChangeSetID {
		t.Fatalf("undo set %q, cs_1 undone_by %q", res.UndoChangeSetID, undoneBy(t, repo, "cs_1"))
	}
	us, _ := repo.GetChangeSet(context.Background(), res.UndoChangeSetID)
	if us.Kind != "undo" || us.Label != "Undo: l" || us.Undoes != "cs_1" || us.Owner != "pat:1" || us.Status != "closed" {
		t.Fatalf("undo set = %+v", us)
	}
	orig, _ := repo.GetChangeSet(context.Background(), "cs_1")
	if orig.Status != "closed" {
		t.Fatalf("original set status = %q, want closed", orig.Status)
	}

	// Undoing again is refused.
	_, err = c.Undo(undoAgent("pat:1"), "cs_1")
	se := wantStatus(t, err, http.StatusConflict)
	if se.Message != "already undone" {
		t.Fatalf("message = %q", se.Message)
	}
	_, err = c.Undo(undoAgent("pat:1"), "cs_missing")
	wantStatus(t, err, http.StatusNotFound)
}

func TestUndoCreate(t *testing.T) {
	c, repo := newTestCore(t)
	p, _, err := c.CreatePage(agentSet(t, repo, "cs_1"), pageWith("new", `[]`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Undo(undoAgent("pat:1"), "cs_1"); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if got := pageTitle(t, repo, p.ID); got != "<absent>" {
		t.Fatalf("page still there: %q", got)
	}
}

func TestUndoDelete(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	id, err := repo.CreateArticle(ctx, articleWith("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.DeleteArticle(agentSet(t, repo, "cs_1"), id); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Undo(undoAgent("pat:1"), "cs_1"); err != nil {
		t.Fatalf("undo: %v", err)
	}
	a, err := repo.GetArticleByID(ctx, id)
	if err != nil || a == nil || a.ID != id || a.Translations[0].Slug != "hello" {
		t.Fatalf("article = %+v, %v", a, err)
	}
}

func TestUndoConflictRefusesAll(t *testing.T) {
	c, repo := newTestCore(t)
	p1, p2 := adminPage(t, c, "one"), adminPage(t, c, "two")
	ctx := agentSet(t, repo, "cs_1")
	retitlePage(t, c, ctx, p1.ID, "Agent 1")
	retitlePage(t, c, ctx, p2.ID, "Agent 2")
	retitlePage(t, c, adminCtx(), p1.ID, "Admin")

	_, err := c.Undo(undoAgent("pat:1"), "cs_1")
	wantConflict(t, err, pageRef(p1.ID))
	if a, b := pageTitle(t, repo, p1.ID), pageTitle(t, repo, p2.ID); a != "Admin" || b != "Agent 2" {
		t.Fatalf("titles = %q, %q; want Admin, Agent 2", a, b)
	}
	if n := changeSetCount(t, repo); n != 1 {
		t.Fatalf("%d change sets, want 1 (no undo set left)", n)
	}
	if undoneBy(t, repo, "cs_1") != "" {
		t.Fatal("cs_1 marked undone")
	}
}

func TestUndoOfUndo(t *testing.T) {
	c, repo := newTestCore(t)
	p := adminPage(t, c, "about")
	created, _, err := c.CreatePage(agentSet(t, repo, "cs_1"), pageWith("new", `[]`))
	if err != nil {
		t.Fatal(err)
	}
	retitlePage(t, c, agentCtx("cs_1"), p.ID, "Agent")

	res, err := c.Undo(undoAgent("pat:1"), "cs_1")
	if err != nil {
		t.Fatalf("undo: %v", err)
	}
	if pageTitle(t, repo, p.ID) != "Page" || pageTitle(t, repo, created.ID) != "<absent>" {
		t.Fatal("first undo did not restore")
	}
	res2, err := c.Undo(undoAgent("pat:1"), res.UndoChangeSetID)
	if err != nil {
		t.Fatalf("undo of undo: %v", err)
	}
	if got := pageTitle(t, repo, p.ID); got != "Agent" {
		t.Fatalf("title = %q, want Agent", got)
	}
	if got := pageTitle(t, repo, created.ID); got != "Page" {
		t.Fatalf("created page = %q, want it back", got)
	}
	us, _ := repo.GetChangeSet(context.Background(), res2.UndoChangeSetID)
	if us.Label != "Undo: Undo: l" || us.Undoes != res.UndoChangeSetID {
		t.Fatalf("second undo set = %+v", us)
	}
}

// An undo that deleted a calendar its set created can't itself be undone:
// commerce can't re-create the calendar. The undo_change tool description
// and the booking guide say so.
func TestUndoOfUndoThatDeletedCalendarIsRefused(t *testing.T) {
	c, repo, f := newBookingCore(t)
	p := adminPage(t, c, "about")
	ctx := agentSet(t, repo, "cs_1")
	retitlePage(t, c, ctx, p.ID, "Agent")
	cal, _, err := c.CreateCalendar(ctx, "Ana", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Undo(undoAgent("pat:1"), "cs_1")
	if err != nil {
		t.Fatalf("undo: %v", err)
	}
	if f.Calendar(cal.ID) != nil || pageTitle(t, repo, p.ID) != "Page" {
		t.Fatal("first undo did not delete the calendar and restore the page")
	}

	_, err = c.Undo(undoAgent("pat:1"), res.UndoChangeSetID)
	ce := wantConflict(t, err, calendarRef(cal.ID))
	if !strings.Contains(strings.Join(ce.Reasons, ";"), "can't be re-created") {
		t.Fatalf("reasons = %v", ce.Reasons)
	}
	if got := pageTitle(t, repo, p.ID); got != "Page" {
		t.Fatalf("page = %q after the refused undo, want it untouched", got)
	}
	if undoneBy(t, repo, res.UndoChangeSetID) != "" {
		t.Fatal("refused undo marked the undo set undone")
	}
}

// deleteCalls counts DELETE requests the fake received after the first skip.
func callsSince(f *commercetest.Fake, skip int) []commercetest.Call {
	return f.Calls()[skip:]
}

func TestUndoCalendarInUse(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, repo *models.Repository, f *commercetest.Fake, calID int64)
		why   string
	}{
		{"staff outside the set", func(t *testing.T, repo *models.Repository, _ *commercetest.Fake, calID int64) {
			if _, err := repo.CreateStaff(context.Background(), models.Staff{CalendarID: calID, Active: true,
				Translations: []models.StaffTranslation{{LangCode: "en", Name: "Ana"}}}); err != nil {
				t.Fatal(err)
			}
		}, "staff"},
		{"live appointments", func(_ *testing.T, _ *models.Repository, f *commercetest.Fake, calID int64) {
			f.SetLiveAppointments(calID, 2)
		}, "appointment"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, repo, f := newBookingCore(t)
			p := adminPage(t, c, "about")
			ctx := agentSet(t, repo, "cs_1")
			retitlePage(t, c, ctx, p.ID, "Agent")
			cal, _, err := c.CreateCalendar(ctx, "Ana", "UTC")
			if err != nil {
				t.Fatal(err)
			}
			tc.setup(t, repo, f, cal.ID)
			skip := len(f.Calls())

			_, err = c.Undo(undoAgent("pat:1"), "cs_1")
			ce := wantConflict(t, err, calendarRef(cal.ID))
			if !strings.Contains(strings.Join(ce.Reasons, ";"), tc.why) {
				t.Fatalf("reasons = %v, want %q", ce.Reasons, tc.why)
			}
			if got := pageTitle(t, repo, p.ID); got != "Agent" {
				t.Fatalf("page restored to %q despite the conflict", got)
			}
			if f.Calendar(cal.ID) == nil {
				t.Fatal("calendar deleted")
			}
			for _, call := range callsSince(f, skip) {
				if call.Method != http.MethodGet {
					t.Errorf("unexpected write %s %s", call.Method, call.Path)
				}
			}
			if changeSetCount(t, repo) != 1 || undoneBy(t, repo, "cs_1") != "" {
				t.Fatal("undo set left behind or cs_1 marked undone")
			}
		})
	}
}

func TestUndoCalendarDeleteRacePartial(t *testing.T) {
	c, repo, f := newBookingCore(t)
	p := adminPage(t, c, "about")
	ctx := agentSet(t, repo, "cs_1")
	retitlePage(t, c, ctx, p.ID, "Agent")
	cal, _, err := c.CreateCalendar(ctx, "Ana", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	f.Fail(http.MethodDelete, commercetest.RouteCalendar, http.StatusConflict,
		`{"error":"the calendar has appointments","code":"calendar_in_use"}`)

	res, err := c.Undo(undoAgent("pat:1"), "cs_1")
	pe := wantPartial(t, err)
	if !slices.Equal(pe.Restored, []changes.Ref{pageRef(p.ID)}) || !slices.Equal(pe.NotRestored, []changes.Ref{calendarRef(cal.ID)}) {
		t.Fatalf("restored %v, not restored %v", pe.Restored, pe.NotRestored)
	}
	if se, ok := AsError(pe.Cause); !ok || se.Code != "calendar_in_use" {
		t.Fatalf("cause = %v", pe.Cause)
	}
	if se, ok := AsError(err); !ok || se.Code != UndoPartialCode {
		t.Fatalf("service error = %+v", se)
	}
	if pageTitle(t, repo, p.ID) != "Page" || f.Calendar(cal.ID) == nil {
		t.Fatal("wrong end state")
	}
	if res.UndoChangeSetID == "" || undoneBy(t, repo, "cs_1") != res.UndoChangeSetID {
		t.Fatalf("partial undo not recorded: %+v", res)
	}
}

func TestUndoCalendarWithStaffCreatedInSameSet(t *testing.T) {
	c, repo, f := newBookingCore(t)
	ctx := agentSet(t, repo, "cs_1")
	cal, _, err := c.CreateCalendar(ctx, "Ana", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := c.SetRules(ctx, cal.ID, json.RawMessage(`[{"kind":"weekly","weekday":1,"from_time":"09:00","to_time":"17:00"}]`)); err != nil {
		t.Fatal(err)
	}
	staff, _, err := c.CreateStaff(ctx, models.Staff{CalendarID: cal.ID, Active: true,
		Translations: []models.StaffTranslation{{LangCode: "en", Name: "Ana"}}})
	if err != nil {
		t.Fatal(err)
	}
	skip := len(f.Calls())

	res, err := c.Undo(undoAgent("pat:1"), "cs_1")
	if err != nil {
		t.Fatalf("undo: %v", err)
	}
	if _, err := repo.GetStaff(context.Background(), staff.ID); !errors.Is(err, models.ErrNotFound) {
		t.Fatalf("staff still there: %v", err)
	}
	if f.Calendar(cal.ID) != nil {
		t.Fatal("calendar not deleted")
	}
	deletes := 0
	for _, call := range callsSince(f, skip) {
		switch call.Method {
		case http.MethodDelete:
			deletes++
		case http.MethodGet:
		default:
			t.Errorf("unexpected write %s %s", call.Method, call.Path)
		}
	}
	if deletes != 1 {
		t.Fatalf("%d calendar deletes, want 1", deletes)
	}
	for _, ref := range []changes.Ref{staffRef(staff.ID), calendarRef(cal.ID), calendarRulesRef(cal.ID)} {
		if !slices.Contains(res.Restored, ref) {
			t.Errorf("restored %v lacks %v", res.Restored, ref)
		}
	}
}

func TestUndoCommercePartial(t *testing.T) {
	c, repo, f := newBookingCore(t)
	cal, err := f.Client().CreateCalendar(context.Background(), "Ana", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	p := adminPage(t, c, "about")
	ctx := agentSet(t, repo, "cs_1")
	if _, _, _, err := c.SetRules(ctx, cal.ID, json.RawMessage(`[{"kind":"weekly","weekday":1,"from_time":"09:00","to_time":"17:00"}]`)); err != nil {
		t.Fatal(err)
	}
	retitlePage(t, c, ctx, p.ID, "Agent")
	f.Fail(http.MethodPut, commercetest.RouteRules, http.StatusInternalServerError, `{"error":"boom"}`)

	_, err = c.Undo(undoAgent("pat:1"), "cs_1")
	pe := wantPartial(t, err)
	if !slices.Equal(pe.Restored, []changes.Ref{pageRef(p.ID)}) || !slices.Equal(pe.NotRestored, []changes.Ref{calendarRulesRef(cal.ID)}) {
		t.Fatalf("restored %v, not restored %v", pe.Restored, pe.NotRestored)
	}
	if pageTitle(t, repo, p.ID) != "Page" {
		t.Fatal("page not restored")
	}
	if !strings.Contains(err.Error(), "calendar_rules:"+strconv.FormatInt(cal.ID, 10)) {
		t.Fatalf("message %q doesn't name the rules", err.Error())
	}
}

func TestUndoRemoteChangedSinceRefusesAll(t *testing.T) {
	c, repo, f := newBookingCore(t)
	cal, err := f.Client().CreateCalendar(context.Background(), "Ana", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	p := adminPage(t, c, "about")
	ctx := agentSet(t, repo, "cs_1")
	if _, _, _, err := c.UpdateCalendar(ctx, cal.ID, "Ana B", "UTC"); err != nil {
		t.Fatal(err)
	}
	retitlePage(t, c, ctx, p.ID, "Agent")
	if _, _, err := f.Client().UpdateCalendar(context.Background(), cal.ID, "Admin", "UTC"); err != nil {
		t.Fatal(err)
	}
	_, err = c.Undo(undoAgent("pat:1"), "cs_1")
	wantConflict(t, err, calendarRef(cal.ID))
	if pageTitle(t, repo, p.ID) != "Agent" || f.Calendar(cal.ID).Name != "Admin" {
		t.Fatal("something was restored")
	}
}

func TestUndoRestoreUniqueConflict(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	staffID, err := repo.CreateStaff(ctx, models.Staff{CalendarID: 5, Active: true,
		Translations: []models.StaffTranslation{{LangCode: "en", Name: "Ana"}}})
	if err != nil {
		t.Fatal(err)
	}
	p := adminPage(t, c, "about")
	actx := agentSet(t, repo, "cs_1")
	retitlePage(t, c, actx, p.ID, "Agent")
	if _, err := c.DeleteStaff(actx, staffID); err != nil {
		t.Fatal(err)
	}
	// The admin gives calendar 5 to someone else.
	if _, err := repo.CreateStaff(ctx, models.Staff{CalendarID: 5, Active: true,
		Translations: []models.StaffTranslation{{LangCode: "en", Name: "Bo"}}}); err != nil {
		t.Fatal(err)
	}
	_, err = c.Undo(undoAgent("pat:1"), "cs_1")
	ce := wantConflict(t, err, staffRef(staffID))
	if !strings.Contains(strings.Join(ce.Reasons, ";"), "another staff profile") {
		t.Fatalf("reasons = %v", ce.Reasons)
	}
	if pageTitle(t, repo, p.ID) != "Agent" {
		t.Fatal("page restored despite the conflict")
	}
	if changeSetCount(t, repo) != 1 {
		t.Fatal("undo set left behind")
	}
}

func TestUndoFolioOnlyWithCommerceDown(t *testing.T) {
	c, repo, f := newBookingCore(t)
	p, _, err := c.CreatePage(agentSet(t, repo, "cs_1"), pageWith("new", `[]`))
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := c.Undo(undoAgent("pat:1"), "cs_1"); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if pageTitle(t, repo, p.ID) != "<absent>" {
		t.Fatal("page not removed")
	}
}

func TestUndoRemoteWithCommerceDownRestoresNothing(t *testing.T) {
	c, repo, f := newBookingCore(t)
	p := adminPage(t, c, "about")
	ctx := agentSet(t, repo, "cs_1")
	retitlePage(t, c, ctx, p.ID, "Agent")
	if _, _, err := c.CreateCalendar(ctx, "Ana", "UTC"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	_, err := c.Undo(undoAgent("pat:1"), "cs_1")
	wantServiceError(t, err, http.StatusServiceUnavailable, "commerce_unreachable")
	if pageTitle(t, repo, p.ID) != "Agent" || changeSetCount(t, repo) != 1 {
		t.Fatal("something was restored")
	}
}

func TestUndoTriggersOneBuild(t *testing.T) {
	c, repo := newTestCore(t)
	p1, p2 := adminPage(t, c, "one"), adminPage(t, c, "two")
	ctx := agentSet(t, repo, "cs_1")
	retitlePage(t, c, ctx, p1.ID, "Agent 1")
	retitlePage(t, c, ctx, p2.ID, "Agent 2")

	var runs int
	c.builds = newCountingBuilds(&runs)
	res, err := c.Undo(undoAgent("pat:1"), "cs_1")
	if err != nil {
		t.Fatalf("undo: %v", err)
	}
	if res.BuildID == 0 {
		t.Fatal("no build")
	}
	wctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, ok := c.builds.Wait(wctx, res.BuildID); !ok {
		t.Fatal("build did not finish")
	}
	if latest, _ := c.builds.Latest(); runs != 1 || latest.ID != res.BuildID {
		t.Fatalf("runs = %d, latest = %d, want 1 build %d", runs, latest.ID, res.BuildID)
	}
}

func TestUndoWrongOwnerForbidden(t *testing.T) {
	c, repo := newTestCore(t)
	p := adminPage(t, c, "about")
	retitlePage(t, c, agentSet(t, repo, "cs_1"), p.ID, "Agent")

	_, err := c.Undo(undoAgent("pat:2"), "cs_1")
	wantStatus(t, err, http.StatusForbidden)
	if pageTitle(t, repo, p.ID) != "Agent" || changeSetCount(t, repo) != 1 {
		t.Fatal("something was restored")
	}

	// The admin may undo any set; the undo set is theirs.
	admin := actor.With(context.Background(), actor.Actor{Kind: actor.Admin, UserID: 7})
	res, err := c.Undo(admin, "cs_1")
	if err != nil {
		t.Fatalf("admin undo: %v", err)
	}
	us, _ := repo.GetChangeSet(context.Background(), res.UndoChangeSetID)
	if us.Owner != "admin:7" || us.UserID != 7 || pageTitle(t, repo, p.ID) != "Page" {
		t.Fatalf("undo set %+v, title %q", us, pageTitle(t, repo, p.ID))
	}
}

func TestUndoMissingScopeForbidden(t *testing.T) {
	c, repo := newTestCore(t)
	p := adminPage(t, c, "about")
	ctx := agentSet(t, repo, "cs_1")
	retitlePage(t, c, ctx, p.ID, "Agent")
	if _, _, err := c.SetSetting(ctx, "block_patterns", json.RawMessage(`[]`)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		scopes, missing string
	}{
		{"design", "content"},
		{"content", "design"},
		{"content settings code catalog booking", "design"},
	} {
		s, _ := actor.ParseScopes(tc.scopes)
		ctx := actor.With(context.Background(), actor.Actor{Kind: actor.Agent, Owner: "pat:1", Scopes: s})
		_, err := c.Undo(ctx, "cs_1")
		se := wantStatus(t, err, http.StatusForbidden)
		if !strings.Contains(se.Message, tc.missing) {
			t.Fatalf("scopes %q: message %q doesn't name %q", tc.scopes, se.Message, tc.missing)
		}
	}
	if pageTitle(t, repo, p.ID) != "Agent" || changeSetCount(t, repo) != 1 {
		t.Fatal("something was restored")
	}
}

func TestCloseIdleAndPurgeChangeSets(t *testing.T) {
	c, repo, database := newFileTestCore(t)
	ctx := context.Background()
	for _, id := range []string{"cs_old", "cs_idle", "cs_fresh"} {
		openSet(t, repo, id)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := database.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	ago := func(d time.Duration) string { return time.Now().UTC().Add(-d).Format("2006-01-02 15:04:05") }
	exec(`UPDATE change_sets SET last_write_at = ? WHERE id = 'cs_idle'`, ago(31*time.Minute))
	exec(`UPDATE change_sets SET created_at = ?, last_write_at = ? WHERE id = 'cs_old'`, ago(91*24*time.Hour), ago(91*24*time.Hour))
	exec(`UPDATE change_sets SET last_write_at = ? WHERE id = 'cs_fresh'`, ago(29*time.Minute))

	if err := c.CloseIdleChangeSets(ctx); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"cs_idle": "closed", "cs_fresh": "open"} {
		if cs, _ := repo.GetChangeSet(ctx, id); cs.Status != want {
			t.Errorf("%s: status %q, want %q", id, cs.Status, want)
		}
	}
	if err := c.PurgeChangeSets(ctx); err != nil {
		t.Fatal(err)
	}
	if cs, _ := repo.GetChangeSet(ctx, "cs_old"); cs != nil {
		t.Fatal("cs_old not purged after 90 days")
	}
	// A shorter retention setting purges younger sets.
	exec(`UPDATE change_sets SET created_at = ? WHERE id = 'cs_idle'`, ago(10*24*time.Hour))
	if err := repo.SetSetting(ctx, "agent_retention_days", `7`); err != nil {
		t.Fatal(err)
	}
	if err := c.PurgeChangeSets(ctx); err != nil {
		t.Fatal(err)
	}
	if cs, _ := repo.GetChangeSet(ctx, "cs_idle"); cs != nil {
		t.Fatal("cs_idle not purged with 7-day retention")
	}
	if cs, _ := repo.GetChangeSet(ctx, "cs_fresh"); cs == nil {
		t.Fatal("cs_fresh purged")
	}
}

func TestUndoMediaUpload(t *testing.T) {
	c, repo, _, dir := newMediaTestCore(t)
	var runs int
	c.builds = newCountingBuilds(&runs) // the undo builds; the upload must not
	ctx := agentSet(t, repo, "cs_1")
	mf, _, _, err := c.UploadMediaBase64(ctx, base64.StdEncoding.EncodeToString(pngData(t, 20, 20)), "a.png")
	if err != nil {
		t.Fatal(err)
	}
	// A page created later in the set uses the upload; undoing the set
	// removes the page first, so the upload is free to go.
	if _, _, err := c.CreatePage(ctx, pageWith("pic", `[{"id":"image-1","type":"image","visible":true,"order":0,"config":{"src":"/uploads/`+mf.Filename+`"}}]`)); err != nil {
		t.Fatal(err)
	}
	res, err := c.Undo(undoAgent("pat:1"), "cs_1")
	if err != nil {
		t.Fatalf("undo: %v (notes %v)", err, res.Notes)
	}
	if got, _ := repo.GetMediaFile(context.Background(), mf.ID); got != nil {
		t.Fatal("media row still present")
	}
	for _, f := range []string{mf.Filename, mf.ThumbFilename} {
		if fileExists(dir, f) {
			t.Fatalf("%s left on disk", f)
		}
	}
	// The files are gone, so the undo can't be undone; nothing changes.
	_, err = c.Undo(undoAgent("pat:1"), res.UndoChangeSetID)
	wantConflict(t, err, mediaRef(mf.ID))
	if pages, n, _ := c.ListPages(context.Background(), 10, 0); n != 0 {
		t.Fatalf("pages came back: %+v", pages)
	}
}
