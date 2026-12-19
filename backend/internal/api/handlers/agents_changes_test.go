package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"

	"github.com/labstack/echo/v4"

	"folio/internal/actor"
	"folio/internal/agentauth"
	"folio/internal/builds"
	"folio/internal/changes"
	"folio/internal/commerce"
	"folio/internal/commerce/commercetest"
	"folio/internal/middleware"
	"folio/internal/models"
	"folio/internal/services"
)

// newAgentChangesEnv is newAgentsTestEnv plus the change-set routes, with a
// core whose builds do nothing.
func newAgentChangesEnv(t *testing.T) (*echo.Echo, *models.Repository, *services.Core, string) {
	t.Helper()
	return newAgentChangesEnvWith(t, nil)
}

// newAgentChangesEnvWith is newAgentChangesEnv with the core's booking
// client set (nil: commerce off).
func newAgentChangesEnvWith(t *testing.T, booking *commerce.Client) (*echo.Echo, *models.Repository, *services.Core, string) {
	t.Helper()
	e, repo := newAuthTestEnv(t)
	cfg := services.CoreConfig{
		Repo:   repo,
		Builds: builds.NewManager(func(context.Context) ([]byte, error) { return nil, nil }, 5),
	}
	if booking != nil {
		cfg.Booking = booking
	}
	core := services.NewCore(cfg)
	h := NewAgentsHandler(repo)
	h.SetCore(core)
	admin := e.Group("/api/v1/admin", middleware.JWTMiddleware(testJWTSecret, repo.AdminSessionCutoff))
	admin.GET("/agents/change-sets", h.ListChangeSets)
	admin.POST("/agents/change-sets/:id/undo", h.UndoChangeSet)
	admin.GET("/agents/settings", h.GetSettings)
	admin.PUT("/agents/settings", h.PutSettings)
	return e, repo, core, oldSession(t)
}

func testPage(slug, title string) models.Page {
	return models.Page{Translations: []models.PageTranslation{
		{LangCode: "en", Slug: slug, Title: title, Sections: json.RawMessage(`[]`)},
	}}
}

func adminCtxForTest() context.Context {
	return actor.With(context.Background(), actor.Actor{Kind: actor.Admin})
}

// retitle sets page id's English title as whoever ctx says.
func retitle(t *testing.T, core *services.Core, ctx context.Context, id int64, title string) {
	t.Helper()
	p, err := core.GetPage(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	p.Translations[0].Title = title
	if _, _, err := core.UpdatePage(ctx, *p, p.UpdatedAt.UTC().Format("2006-01-02 15:04:05")); err != nil {
		t.Fatalf("retitle page %d: %v", id, err)
	}
}

// agentPageEdit creates a page as the admin, then retitles it as the agent
// holding PAT "builder", inside change set setID.
func agentPageEdit(t *testing.T, repo *models.Repository, core *services.Core, setID string) int64 {
	t.Helper()
	ctx := context.Background()
	p, _, err := core.CreatePage(adminCtxForTest(), testPage("about", "Original"))
	if err != nil {
		t.Fatal(err)
	}
	admin, _ := repo.GetAdminByUsername(ctx, "admin")
	_, patID, err := agentauth.IssuePAT(ctx, repo, admin.ID, "builder", 1<<len(actor.AllScopes)-1, nil)
	if err != nil {
		t.Fatal(err)
	}
	owner := "pat:" + strconv.FormatInt(patID, 10)
	if err := repo.CreateChangeSet(ctx, models.ChangeSet{ID: setID, Label: "Retitle about", Owner: owner, UserID: admin.ID}); err != nil {
		t.Fatal(err)
	}
	agent := actor.With(ctx, actor.Actor{Kind: actor.Agent, UserID: admin.ID, Owner: owner,
		Scopes: 1<<len(actor.AllScopes) - 1, ChangeSetID: setID})
	retitle(t, core, agent, p.ID, "Agent title")
	return p.ID
}

type changeSetsBody struct {
	Items []struct {
		ID         string `json:"id"`
		Label      string `json:"label"`
		OwnerLabel string `json:"owner_label"`
		Kind       string `json:"kind"`
		Status     string `json:"status"`
		Entities   int    `json:"entities"`
		UndoneBy   string `json:"undone_by"`
		Undoes     string `json:"undoes"`
	} `json:"items"`
	Total int `json:"total"`
	Page  int `json:"page"`
	Limit int `json:"limit"`
}

func listSets(t *testing.T, e *echo.Echo, session string) changeSetsBody {
	t.Helper()
	rec := doReq(e, http.MethodGet, "/api/v1/admin/agents/change-sets?page=1", "", withCookie(session))
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var body changeSetsBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

func TestChangeSetsListAndUndo(t *testing.T) {
	e, repo, core, session := newAgentChangesEnv(t)
	pageID := agentPageEdit(t, repo, core, "cs_0000000000000001")

	body := listSets(t, e, session)
	if body.Total != 1 || len(body.Items) != 1 || body.Page != 1 || body.Limit != 20 {
		t.Fatalf("list = %+v", body)
	}
	it := body.Items[0]
	if it.ID != "cs_0000000000000001" || it.Label != "Retitle about" || it.OwnerLabel != "builder" ||
		it.Kind != "agent" || it.Entities != 1 || it.UndoneBy != "" {
		t.Fatalf("item = %+v", it)
	}

	rec := doReq(e, http.MethodPost, "/api/v1/admin/agents/change-sets/cs_0000000000000001/undo", "", withCookie(session))
	if rec.Code != http.StatusOK {
		t.Fatalf("undo: %d %s", rec.Code, rec.Body)
	}
	var res struct {
		UndoChangeSetID string   `json:"undo_change_set_id"`
		Restored        []string `json:"restored"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.UndoChangeSetID == "" || len(res.Restored) != 1 || res.Restored[0] != "page:"+strconv.FormatInt(pageID, 10) {
		t.Fatalf("undo result = %s", rec.Body)
	}
	p, _ := repo.GetPageByID(context.Background(), pageID)
	if p.Translations[0].Title != "Original" {
		t.Fatalf("title = %q, want Original", p.Translations[0].Title)
	}

	body = listSets(t, e, session)
	if body.Total != 2 {
		t.Fatalf("after undo: %+v", body)
	}
	var orig, undo = body.Items[1], body.Items[0]
	if orig.ID != "cs_0000000000000001" || orig.UndoneBy != res.UndoChangeSetID {
		t.Fatalf("original after undo = %+v", orig)
	}
	if undo.ID != res.UndoChangeSetID || undo.Kind != "undo" || undo.Undoes != orig.ID || undo.OwnerLabel != "admin" {
		t.Fatalf("undo set = %+v", undo)
	}

	// Undoing again is a 409 without conflicts; an unknown set is a 404.
	rec = doReq(e, http.MethodPost, "/api/v1/admin/agents/change-sets/cs_0000000000000001/undo", "", withCookie(session))
	if rec.Code != http.StatusConflict {
		t.Fatalf("second undo: %d %s", rec.Code, rec.Body)
	}
	rec = doReq(e, http.MethodPost, "/api/v1/admin/agents/change-sets/cs_missing/undo", "", withCookie(session))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing: %d %s", rec.Code, rec.Body)
	}
}

func TestUndoConflict409Body(t *testing.T) {
	e, repo, core, session := newAgentChangesEnv(t)
	pageID := agentPageEdit(t, repo, core, "cs_0000000000000002")
	retitle(t, core, adminCtxForTest(), pageID, "Admin title")

	rec := doReq(e, http.MethodPost, "/api/v1/admin/agents/change-sets/cs_0000000000000002/undo", "", withCookie(session))
	if rec.Code != http.StatusConflict {
		t.Fatalf("undo: %d %s", rec.Code, rec.Body)
	}
	var body struct {
		Error     string   `json:"error"`
		Conflicts []string `json:"conflicts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	want := "page:" + strconv.FormatInt(pageID, 10)
	if body.Error == "" || len(body.Conflicts) != 1 || body.Conflicts[0] != want {
		t.Fatalf("409 body = %s, want conflicts [%s]", rec.Body, want)
	}
	p, _ := repo.GetPageByID(context.Background(), pageID)
	if p.Translations[0].Title != "Admin title" {
		t.Fatalf("title = %q, the refused undo changed it", p.Translations[0].Title)
	}
}

func TestRetentionSettingBounds(t *testing.T) {
	e, repo, _, session := newAgentChangesEnv(t)
	get := func() string {
		t.Helper()
		rec := doReq(e, http.MethodGet, "/api/v1/admin/agents/settings", "", withCookie(session))
		if rec.Code != http.StatusOK {
			t.Fatalf("get: %d %s", rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	if got := get(); got != "{\"retention_days\":90}\n" {
		t.Fatalf("default = %q", got)
	}
	for _, bad := range []string{`{"retention_days":0}`, `{"retention_days":3651}`, `{"retention_days":-5}`, `{}`, `{"retention_days":"30"}`} {
		rec := doReq(e, http.MethodPut, "/api/v1/admin/agents/settings", bad, withCookie(session))
		if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
			t.Fatalf("put %s: %d %s", bad, rec.Code, rec.Body)
		}
	}
	for _, ok := range []string{"1", "3650", "30"} {
		rec := doReq(e, http.MethodPut, "/api/v1/admin/agents/settings", `{"retention_days":`+ok+`}`, withCookie(session))
		if rec.Code != http.StatusOK {
			t.Fatalf("put %s: %d %s", ok, rec.Code, rec.Body)
		}
		if got := get(); got != "{\"retention_days\":"+ok+"}\n" {
			t.Fatalf("after put %s: %q", ok, got)
		}
	}
	if v, _ := repo.GetSetting(context.Background(), "agent_retention_days"); v != "30" {
		t.Fatalf("stored = %q", v)
	}
}

func TestUndoPartial502Body(t *testing.T) {
	f := commercetest.New(t, "agents-test-secret")
	e, repo, core, session := newAgentChangesEnvWith(t, f.Client())
	ctx := context.Background()
	cal, err := f.Client().CreateCalendar(ctx, "Ana", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := core.CreatePage(adminCtxForTest(), testPage("about", "Original"))
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateChangeSet(ctx, models.ChangeSet{ID: "cs_0000000000000003", Label: "Hours and title", Owner: "pat:1"}); err != nil {
		t.Fatal(err)
	}
	agent := actor.With(ctx, actor.Actor{Kind: actor.Agent, Owner: "pat:1",
		Scopes: 1<<len(actor.AllScopes) - 1, ChangeSetID: "cs_0000000000000003"})
	if _, _, _, err := core.SetRules(agent, cal.ID, json.RawMessage(`[{"kind":"weekly","weekday":1,"from_time":"09:00","to_time":"17:00"}]`)); err != nil {
		t.Fatal(err)
	}
	retitle(t, core, agent, p.ID, "Agent title")
	f.Fail(http.MethodPut, commercetest.RouteRules, http.StatusInternalServerError, `{"error":"boom"}`)

	rec := doReq(e, http.MethodPost, "/api/v1/admin/agents/change-sets/cs_0000000000000003/undo", "", withCookie(session))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("undo: %d %s", rec.Code, rec.Body)
	}
	var body struct {
		Error       string   `json:"error"`
		Code        string   `json:"code"`
		Restored    []string `json:"restored"`
		NotRestored []string `json:"not_restored"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	page := "page:" + strconv.FormatInt(p.ID, 10)
	rules := "calendar_rules:" + strconv.FormatInt(cal.ID, 10)
	if body.Error == "" || body.Code != services.UndoPartialCode ||
		!slices.Equal(body.Restored, []string{page}) || !slices.Equal(body.NotRestored, []string{rules}) {
		t.Fatalf("502 body = %s, want restored [%s], not_restored [%s]", rec.Body, page, rules)
	}
	got, _ := repo.GetPageByID(ctx, p.ID)
	if got.Translations[0].Title != "Original" {
		t.Fatalf("title = %q, want Original (the Folio side committed)", got.Translations[0].Title)
	}
}

// I1: a partial undo whose cause is a ConflictError (a calendar found in
// use at restore time) is answered as 502 undo_partial, not as a 409.
func TestUndoPartialWithConflictCause502(t *testing.T) {
	e := echo.New()
	rec := httptest.NewRecorder()
	c := e.NewContext(httptest.NewRequest(http.MethodPost, "/", nil), rec)
	cal := changes.Ref{Type: changes.Calendar, Key: "7"}
	page := changes.Ref{Type: changes.Page, Key: "1"}
	err := &services.PartialUndoError{Restored: []changes.Ref{page}, NotRestored: []changes.Ref{cal},
		Cause: &services.ConflictError{Entities: []changes.Ref{cal}, Reasons: []string{"calendar 7 has staff profile 2"}}}
	if err := undoError(c, err); err != nil {
		t.Fatal(err)
	}
	var body struct {
		Code        string   `json:"code"`
		Restored    []string `json:"restored"`
		NotRestored []string `json:"not_restored"`
	}
	if rec.Code != http.StatusBadGateway || json.Unmarshal(rec.Body.Bytes(), &body) != nil ||
		body.Code != services.UndoPartialCode || !slices.Equal(body.Restored, []string{"page:1"}) ||
		!slices.Equal(body.NotRestored, []string{"calendar:7"}) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestChangeSetsGrantOwnerLabel(t *testing.T) {
	e, repo, _, session := newAgentChangesEnv(t)
	ctx := context.Background()
	admin, _ := repo.GetAdminByUsername(ctx, "admin")
	if err := repo.CreateOAuthClient(ctx, models.OAuthClient{ClientID: "client-1", ClientName: "Claude Desktop",
		RedirectURIs: []string{"https://claude.ai/cb"}}); err != nil {
		t.Fatal(err)
	}
	gid, err := repo.CreateGrant(ctx, models.AgentGrant{ClientID: "client-1", UserID: admin.ID, Scopes: "content", Resource: "https://x.example/mcp"})
	if err != nil {
		t.Fatal(err)
	}
	owner := "grant:" + strconv.FormatInt(gid, 10)
	if err := repo.CreateChangeSet(ctx, models.ChangeSet{ID: "cs_0000000000000004", Label: "From the app", Owner: owner}); err != nil {
		t.Fatal(err)
	}
	// A revoked grant keeps its label; an unknown owner shows as is.
	if _, err := repo.RevokeGrant(ctx, gid); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateChangeSet(ctx, models.ChangeSet{ID: "cs_0000000000000005", Label: "Gone", Owner: "pat:999"}); err != nil {
		t.Fatal(err)
	}
	labels := map[string]string{}
	for _, it := range listSets(t, e, session).Items {
		labels[it.ID] = it.OwnerLabel
	}
	if labels["cs_0000000000000004"] != "Claude Desktop" || labels["cs_0000000000000005"] != "pat:999" {
		t.Fatalf("owner labels = %v", labels)
	}
}
