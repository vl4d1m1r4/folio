package mcpserver

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"folio/internal/actor"
	"folio/internal/agentauth"
	"folio/internal/agentguide"
	"folio/internal/blocks"
	"folio/internal/builds"
	"folio/internal/changes"
	"folio/internal/db"
	"folio/internal/models"
	"folio/internal/services"
)

const testSite = "https://ex.test"

// TestMain silences the build and tool-error logs the tests provoke.
func TestMain(m *testing.M) {
	log.SetOutput(io.Discard)
	os.Exit(m.Run())
}

type testEnv struct {
	t     *testing.T
	repo  *models.Repository
	db    *sql.DB
	uid   int64
	deps  Deps
	srv   *httptest.Server
	build *fakeRunner
	// up serves UploadHandler with the same ticket store.
	up *httptest.Server
}

// fakeRunner is a build runner each build of which waits for a value on
// release (nil = success).
type fakeRunner struct {
	release chan error
}

func (f *fakeRunner) run(ctx context.Context) ([]byte, error) {
	err := <-f.release
	if err != nil {
		return []byte("build log\nboom at line 3"), err
	}
	return []byte("ok"), nil
}

// newEnv starts an MCP server over a fresh database. extra, when non-nil,
// adds test-only tools to every server the handler builds.
func newEnv(t *testing.T, rate float64, burst int, extra func(s *mcp.Server, granted actor.ScopeSet)) *testEnv {
	t.Helper()
	return newEnvWith(t, rate, burst, extra, nil)
}

// newEnvWith is newEnv with the core configuration adjusted by cfg (when
// non-nil), e.g. to plug in a booking API.
func newEnvWith(t *testing.T, rate float64, burst int, extra func(s *mcp.Server, granted actor.ScopeSet), cfg func(*services.CoreConfig)) *testEnv {
	t.Helper()
	t.Setenv("SITE_URL", testSite)
	conn, err := db.Open(filepath.Join(t.TempDir(), "folio.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	res, err := conn.Exec(`INSERT INTO admin_users (username, password_hash) VALUES ('admin', 'h')`)
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := res.LastInsertId()
	repo := models.NewRepository(conn)
	fr := &fakeRunner{release: make(chan error)}
	t.Cleanup(func() { close(fr.release) })
	mgr := builds.NewManager(fr.run, 50)
	reg := blocks.Default()
	cc := services.CoreConfig{Repo: repo, Blocks: reg, Builds: mgr, UploadDir: t.TempDir(),
		MediaOptimize: func(data []byte, dstPath string, _, _ int, _ bool) error { return os.WriteFile(dstPath, data, 0o644) },
		MediaWebP: func(_ image.Image, dstPath string, _ int) error {
			return os.WriteFile(dstPath, []byte("RIFF\x00\x00\x00\x00WEBP"), 0o644)
		},
	}
	if cfg != nil {
		cfg(&cc)
	}
	core := services.NewCore(cc)
	d := Deps{Core: core, Repo: repo, Blocks: reg, Builds: mgr, Guide: agentguide.New(reg),
		CommerceEnabled: cc.Booking != nil, Version: "test", RatePerSec: rate, Burst: burst,
		Tickets: NewUploadTickets()}
	h := newHandler(d, func(scopes actor.ScopeSet) *mcp.Server {
		s := newServer(d, scopes)
		if extra != nil {
			extra(s, scopes)
		}
		return s
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	up := httptest.NewServer(UploadHandler(d))
	t.Cleanup(up.Close)
	return &testEnv{t: t, repo: repo, db: conn, uid: uid, deps: d, srv: srv, build: fr, up: up}
}

func (e *testEnv) pat(scopes string) (string, int64) {
	e.t.Helper()
	set, err := actor.ParseScopes(scopes)
	if err != nil {
		e.t.Fatal(err)
	}
	plain, id, err := agentauth.IssuePAT(context.Background(), e.repo, e.uid, "test", set, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	return plain, id
}

// oauthTokens makes n access tokens on one grant (as after rotations).
func (e *testEnv) oauthTokens(n int) []string {
	e.t.Helper()
	ctx := context.Background()
	if err := e.repo.CreateOAuthClient(ctx, models.OAuthClient{ClientID: "c1", ClientName: "Claude", RedirectURIs: []string{"https://claude.ai/cb"}}); err != nil {
		e.t.Fatal(err)
	}
	grantID, err := e.repo.CreateGrant(ctx, models.AgentGrant{ClientID: "c1", UserID: e.uid, Scopes: "content", Resource: testSite + "/mcp"})
	if err != nil {
		e.t.Fatal(err)
	}
	var out []string
	exp := time.Now().Add(time.Hour)
	for range n {
		plain, hash := agentauth.NewToken(agentauth.AccessPrefix)
		if _, err := e.repo.CreateAgentToken(ctx, models.AgentToken{Kind: models.TokenOAuthAccess, TokenHash: hash,
			Scopes: "content", UserID: e.uid, GrantID: grantID, ExpiresAt: &exp}); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, plain)
	}
	return out
}

type bearer struct {
	token string
	host  string
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	if b.host != "" {
		r.Host = b.host
	}
	return http.DefaultTransport.RoundTrip(r)
}

func (e *testEnv) client(token string) *mcp.ClientSession {
	e.t.Helper()
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := c.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:             e.srv.URL,
		HTTPClient:           &http.Client{Transport: bearer{token: token}},
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}, nil)
	if err != nil {
		e.t.Fatalf("connect: %v", err)
	}
	e.t.Cleanup(func() { cs.Close() })
	return cs
}

// raw POSTs one JSON-RPC request and returns the status, headers and the
// response body (the data of the first SSE event, or the plain body).
func (e *testEnv) raw(token, host, method string, params any) (int, http.Header, string) {
	e.t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	req, _ := http.NewRequest(http.MethodPost, e.srv.URL, strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if host != "" {
		req.Host = host
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				return resp.StatusCode, resp.Header, data
			}
		}
		return resp.StatusCode, resp.Header, ""
	}
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(b)
}

func toolNames(t *testing.T, cs *mcp.ClientSession) map[string]bool {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, tl := range res.Tools {
		out[tl.Name] = true
	}
	return out
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res
}

func resultText(res *mcp.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func decode[T any](t *testing.T, res *mcp.CallToolResult) T {
	t.Helper()
	if res.IsError {
		t.Fatalf("tool error: %s", resultText(res))
	}
	var out T
	b, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("decode %s: %v", b, err)
	}
	return out
}

type probeIn struct {
	Text string `json:"text,omitempty"`
}
type probeOut struct {
	Scopes string `json:"scopes"`
}

func probe(ctx context.Context, in probeIn) (probeOut, error) {
	return probeOut{Scopes: actor.From(ctx).Scopes.String()}, nil
}

func withDesignProbe(s *mcp.Server, granted actor.ScopeSet) {
	addTool(s, granted, actor.Design, &mcp.Tool{Name: "design_probe", Description: "test"}, probe)
}

// ── Tests ─────────────────────────────────────────────────────────────────────

func TestMCPUnauthorized401(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	status, h, _ := e.raw("", "", "tools/list", map[string]any{})
	if status != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", status)
	}
	want := `resource_metadata="https://ex.test/.well-known/oauth-protected-resource/mcp"`
	if got := h.Get("WWW-Authenticate"); !strings.Contains(got, want) {
		t.Fatalf("WWW-Authenticate = %q, want it to contain %s", got, want)
	}
}

func TestMCPUnauthorizedWithoutSiteURL(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	t.Setenv("SITE_URL", "")
	status, h, _ := e.raw("", "", "tools/list", map[string]any{})
	if status != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", status)
	}
	if got := h.Get("WWW-Authenticate"); strings.Contains(got, "resource_metadata") {
		t.Fatalf("WWW-Authenticate = %q names a resource without a canonical URL", got)
	}
}

// Review Focus 5: a password change makes the next MCP call answer 401 with
// the resource metadata challenge.
func TestMCP401AfterPasswordChange(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("content")
	if status, _, _ := e.raw(tok, "", "tools/list", map[string]any{}); status != http.StatusOK {
		t.Fatalf("before: status = %d", status)
	}
	if err := e.repo.UpdateAdminPassword(context.Background(), e.uid, "h2", time.Now()); err != nil {
		t.Fatal(err)
	}
	status, h, _ := e.raw(tok, "", "tools/list", map[string]any{})
	if status != http.StatusUnauthorized {
		t.Fatalf("after: status = %d, want 401", status)
	}
	if got := h.Get("WWW-Authenticate"); !strings.Contains(got, `error="invalid_token"`) ||
		!strings.Contains(got, `resource_metadata="https://ex.test/.well-known/oauth-protected-resource/mcp"`) {
		t.Fatalf("WWW-Authenticate = %q", got)
	}
}

func TestMCPToolsFilteredByScope(t *testing.T) {
	e := newEnv(t, 0, 0, withDesignProbe)
	content, _ := e.pat("content")
	design, _ := e.pat("design")

	got := toolNames(t, e.client(content))
	for _, name := range []string{"get_guide", "list_block_types", "get_block_schema", "get_site_overview",
		"begin_change", "end_change", "list_changes", "undo_change", "get_build_status", "wait_for_build"} {
		if !got[name] {
			t.Errorf("content token lacks %s", name)
		}
	}
	if got["design_probe"] {
		t.Error("content token lists design_probe")
	}
	got = toolNames(t, e.client(design))
	if !got["get_guide"] || !got["design_probe"] {
		t.Errorf("design token tools = %v", got)
	}
}

func TestMCPScopeEnforcedOnCall(t *testing.T) {
	e := newEnv(t, 0, 0, withDesignProbe)
	content, _ := e.pat("content")
	status, _, body := e.raw(content, "", "tools/call", map[string]any{"name": "design_probe", "arguments": map[string]any{}})
	if status != http.StatusOK {
		t.Fatalf("status = %d (%s)", status, body)
	}
	if !strings.Contains(body, `unknown tool \"design_probe\"`) || !strings.Contains(body, `"error"`) {
		t.Fatalf("body = %s, want a JSON-RPC unknown tool error", body)
	}
}

func TestAddToolCallTimeScopeRecheck(t *testing.T) {
	called := false
	h := toolHandler([]actor.Scope{actor.Design}, func(ctx context.Context, in probeIn) (probeOut, error) {
		called = true
		return probeOut{}, nil
	})
	req := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{TokenInfo: &auth.TokenInfo{
		UserID: "1", Scopes: []string{"content"}, Extra: map[string]any{"owner": "pat:1"}}}}
	res, _, err := h(context.Background(), req, probeIn{})
	if err != nil {
		t.Fatal(err)
	}
	if res == nil || !res.IsError || called {
		t.Fatalf("res = %+v, called = %v; want an isError result without calling the tool", res, called)
	}
	if !strings.Contains(resultText(res), "design") {
		t.Errorf("message = %q, want it to name the scope", resultText(res))
	}

	// With the scope the handler runs and sees the agent actor.
	req.Extra.TokenInfo.Scopes = []string{"design"}
	res, _, err = h(context.Background(), req, probeIn{})
	if err != nil || (res != nil && res.IsError) || !called {
		t.Fatalf("res = %+v, err = %v, called = %v", res, err, called)
	}
}

func TestAddToolAnyRegistration(t *testing.T) {
	e := newEnv(t, 0, 0, func(s *mcp.Server, granted actor.ScopeSet) {
		addToolAny(s, granted, []actor.Scope{actor.Content, actor.Design},
			&mcp.Tool{Name: "tree_probe", Description: "test"}, probe)
	})
	for scopes, want := range map[string]bool{"content": true, "design": true, "code": false} {
		tok, _ := e.pat(scopes)
		names := toolNames(t, e.client(tok))
		if names["tree_probe"] != want {
			t.Errorf("%s token: tree_probe listed = %v, want %v", scopes, names["tree_probe"], want)
		}
		if !names["get_guide"] {
			t.Errorf("%s token lacks get_guide", scopes)
		}
	}
	tok, _ := e.pat("design")
	out := decode[probeOut](t, call(t, e.client(tok), "tree_probe", map[string]any{}))
	if out.Scopes != "design" {
		t.Errorf("handler saw scopes %q, want design", out.Scopes)
	}
}

// Review Focus 3: Docker/ONCE proxies reach /mcp from loopback with the
// public Host header.
func TestMCPLoopbackWithPublicHost(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("content")
	status, _, body := e.raw(tok, "example.com", "tools/list", map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("status = %d (%s), want 200", status, body)
	}
	if !strings.Contains(body, "get_guide") {
		t.Fatalf("body = %s", body)
	}
}

func TestMCPRateLimitPerCredential(t *testing.T) {
	e := newEnv(t, 1, 2, nil)
	a, _ := e.pat("content")
	b, _ := e.pat("content")
	for i := range 2 {
		if status, _, body := e.raw(a, "", "tools/list", map[string]any{}); status != http.StatusOK {
			t.Fatalf("call %d: status = %d (%s)", i+1, status, body)
		}
	}
	status, h, _ := e.raw(a, "", "tools/list", map[string]any{})
	if status != http.StatusTooManyRequests || h.Get("Retry-After") != "1" {
		t.Fatalf("third call: status = %d, Retry-After = %q; want 429 and 1", status, h.Get("Retry-After"))
	}
	if status, _, _ := e.raw(b, "", "tools/list", map[string]any{}); status != http.StatusOK {
		t.Fatalf("other credential: status = %d, want 200", status)
	}

	// Two access tokens of one grant share the grant's bucket.
	toks := e.oauthTokens(2)
	for i := range 2 {
		if status, _, body := e.raw(toks[0], "", "tools/list", map[string]any{}); status != http.StatusOK {
			t.Fatalf("grant call %d: status = %d (%s)", i+1, status, body)
		}
	}
	if status, _, _ := e.raw(toks[1], "", "tools/list", map[string]any{}); status != http.StatusTooManyRequests {
		t.Fatalf("second token of the grant: status = %d, want 429", status)
	}
}

func TestInstructionsSent(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("content design")
	cs := e.client(tok)
	ir := cs.InitializeResult()
	if ir == nil || strings.TrimSpace(ir.Instructions) == "" {
		t.Fatalf("instructions empty: %+v", ir)
	}
	for _, want := range []string{"get_guide", "begin_change", "wait_for_build", "content design"} {
		if !strings.Contains(ir.Instructions, want) {
			t.Errorf("instructions lack %q", want)
		}
	}
	if ir.ServerInfo == nil || ir.ServerInfo.Name != "folio" || ir.ServerInfo.Version != "test" {
		t.Errorf("server info = %+v", ir.ServerInfo)
	}
}

func TestGuideToolAndResources(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("content")
	cs := e.client(tok)

	out := decode[guideOut](t, call(t, cs, "get_guide", map[string]any{}))
	if out.Topic != "start" || out.Content == "" || len(out.Topics) == 0 {
		t.Fatalf("get_guide() = %+v", out)
	}
	out = decode[guideOut](t, call(t, cs, "get_guide", map[string]any{"topic": "blocks"}))
	if !strings.Contains(out.Content, "### text\n") {
		t.Fatalf("blocks topic = %.200s", out.Content)
	}
	res := call(t, cs, "get_guide", map[string]any{"topic": "nope"})
	if !res.IsError || !strings.Contains(resultText(res), "start") {
		t.Fatalf("unknown topic: %+v %s", res.IsError, resultText(res))
	}

	rr, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "folio://guide/start"})
	if err != nil || len(rr.Contents) != 1 || rr.Contents[0].MIMEType != "text/markdown" || rr.Contents[0].Text == "" {
		t.Fatalf("read resource: %+v, %v", rr, err)
	}
}

func TestBlockTools(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("content")
	cs := e.client(tok)

	all := decode[blockTypesOut](t, call(t, cs, "list_block_types", map[string]any{}))
	if len(all.Types) != len(blocks.Default().Types()) {
		t.Fatalf("list_block_types: %d types, want %d", len(all.Types), len(blocks.Default().Types()))
	}
	article := decode[blockTypesOut](t, call(t, cs, "list_block_types", map[string]any{"mode": "article"}))
	if len(article.Types) == 0 || len(article.Types) >= len(all.Types) {
		t.Fatalf("article mode: %d of %d types", len(article.Types), len(all.Types))
	}
	if res := call(t, cs, "list_block_types", map[string]any{"mode": "bogus"}); !res.IsError {
		t.Fatal("bogus mode accepted")
	}

	schema := decode[blockSchemaOut](t, call(t, cs, "get_block_schema", map[string]any{"type": "text"}))
	if schema.Type != "text" || schema.Schema == nil {
		t.Fatalf("get_block_schema(text) = %+v", schema)
	}
	res := call(t, cs, "get_block_schema", map[string]any{"type": "nope"})
	if !res.IsError || !strings.Contains(resultText(res), "list_block_types") {
		t.Fatalf("unknown type: %s", resultText(res))
	}
}

func TestSiteOverview(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	ctx := context.Background()
	e.repo.SetSetting(ctx, "languages", `[{"code":"en","label":"English"},{"code":"mk","label":"Македонски","default":true}]`)
	e.repo.SetSetting(ctx, "theme", `{"preset":"default","colors":{"accent":"#123456"}}`)
	e.repo.SetSetting(ctx, "home_sections", `[{"id":"a","type":"text","visible":true,"order":0,"config":{}}]`)
	e.repo.SetSetting(ctx, "footer_sections", `[]`)
	e.repo.SetSetting(ctx, "shop", `{"catalog_enabled":true}`)
	tok, _ := e.pat("content code")
	out := decode[overviewOut](t, call(t, e.client(tok), "get_site_overview", map[string]any{}))

	if len(out.Languages) != 2 || out.Languages[0].Code != "mk" || !out.Languages[0].Default {
		t.Errorf("languages = %+v, want mk (default) first", out.Languages)
	}
	if out.Theme.Preset != "default" || out.Theme.Colors["accent"] != "#123456" {
		t.Errorf("theme = %+v", out.Theme)
	}
	if strings.Join(out.Sections, ",") != "home_sections" {
		t.Errorf("sections = %v, want only home_sections", out.Sections)
	}
	if !out.CatalogEnabled || out.CommerceEnabled || out.BookingAvailable {
		t.Errorf("catalog/commerce/booking = %v/%v/%v", out.CatalogEnabled, out.CommerceEnabled, out.BookingAvailable)
	}
	if strings.Join(out.Scopes, " ") != "content code" {
		t.Errorf("scopes = %v", out.Scopes)
	}
	if out.SiteURL != testSite || out.MCPURL != testSite+"/mcp" {
		t.Errorf("urls = %q %q", out.SiteURL, out.MCPURL)
	}
	// SITE_URL gives the site build its URL too, so no note.
	if slices.Contains(out.Notes, siteURLNote) {
		t.Errorf("notes = %v, want no site URL note with SITE_URL set", out.Notes)
	}
	t.Setenv("SITE_URL", "")
	out = decode[overviewOut](t, call(t, e.client(tok), "get_site_overview", map[string]any{}))
	if !slices.Contains(out.Notes, siteURLNote) || out.SiteURL != "" {
		t.Errorf("notes = %v, url = %q; want the site URL note and no url with neither set", out.Notes, out.SiteURL)
	}
	e.repo.SetSetting(ctx, "site", `{"name":"Blog","url":"https://blog.example"}`)
	out = decode[overviewOut](t, call(t, e.client(tok), "get_site_overview", map[string]any{}))
	if slices.Contains(out.Notes, siteURLNote) || out.SiteURL != "https://blog.example" {
		t.Errorf("notes = %v, url = %q; want no note once the admin URL is set", out.Notes, out.SiteURL)
	}
}

func TestBeginEndChangeOwnership(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	a, _ := e.pat("content design settings")
	b, _ := e.pat("content design settings")
	ca, cb := e.client(a), e.client(b)

	begun := decode[beginOut](t, call(t, ca, "begin_change", map[string]any{"label": "Build the home page"}))
	if !strings.HasPrefix(begun.ChangeSetID, "cs_") {
		t.Fatalf("begin_change = %+v", begun)
	}
	if res := call(t, ca, "begin_change", map[string]any{"label": "  "}); !res.IsError {
		t.Fatal("empty label accepted")
	}

	// Another credential can neither end it nor list it.
	res := call(t, cb, "end_change", map[string]any{"change_set_id": begun.ChangeSetID})
	if !res.IsError || !strings.Contains(resultText(res), "belongs to another connection") {
		t.Fatalf("other end_change: %v %s", res.IsError, resultText(res))
	}
	if l := decode[listChangesOut](t, call(t, cb, "list_changes", map[string]any{})); len(l.ChangeSets) != 0 {
		t.Fatalf("other credential lists %+v", l.ChangeSets)
	}
	// Nor write into it.
	ctxB := actor.With(context.Background(), actor.Actor{Kind: actor.Agent, Owner: "pat:999"})
	if _, _, err := withChangeSet(ctxB, e.deps, ChangeArg{ChangeSetID: begun.ChangeSetID}, "x"); err == nil ||
		!strings.Contains(err.Error(), "belongs to another connection; call begin_change") {
		t.Fatalf("withChangeSet for another owner: %v", err)
	}

	l := decode[listChangesOut](t, call(t, ca, "list_changes", map[string]any{}))
	if len(l.ChangeSets) != 1 || l.ChangeSets[0].ID != begun.ChangeSetID || l.ChangeSets[0].Status != "open" {
		t.Fatalf("list_changes = %+v", l.ChangeSets)
	}

	// The owner writes into it, then ends it.
	set, _ := e.repo.GetChangeSet(context.Background(), begun.ChangeSetID)
	ctxA := actor.With(context.Background(), actor.Actor{Kind: actor.Agent, Owner: set.Owner, UserID: e.uid,
		Scopes: actor.ScopeSet(0xff)})
	wctx, done, err := withChangeSet(ctxA, e.deps, ChangeArg{ChangeSetID: begun.ChangeSetID}, "set_ui_strings")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.deps.Core.SetSetting(wctx, "robots_txt", json.RawMessage(`"User-agent: *"`)); err != nil {
		t.Fatal(err)
	}
	done()
	if cs, _ := e.repo.GetChangeSet(context.Background(), begun.ChangeSetID); cs == nil || cs.Status != "open" || cs.Entities != 1 {
		t.Fatalf("set after a write in it = %+v (done must not close a given set)", cs)
	}

	ended := decode[endOut](t, call(t, ca, "end_change", map[string]any{"change_set_id": begun.ChangeSetID}))
	if ended.Status != "closed" {
		t.Fatalf("end_change = %+v", ended)
	}
	if _, _, err := withChangeSet(ctxA, e.deps, ChangeArg{ChangeSetID: begun.ChangeSetID}, "x"); err == nil ||
		!strings.Contains(err.Error(), "is closed") {
		t.Fatalf("withChangeSet on a closed set: %v", err)
	}

	// Undo by another credential is refused; by the owner it restores.
	if res := call(t, cb, "undo_change", map[string]any{"change_set_id": begun.ChangeSetID}); !res.IsError {
		t.Fatal("other credential undid the set")
	}
	u := decode[undoOut](t, call(t, ca, "undo_change", map[string]any{"change_set_id": begun.ChangeSetID}))
	if len(u.Restored) != 1 || u.Restored[0] != "setting:robots_txt" || !strings.HasPrefix(u.UndoChangeSetID, "cs_") {
		t.Fatalf("undo_change = %+v", u)
	}
	if v, _ := e.repo.GetSetting(context.Background(), "robots_txt"); v != "" {
		t.Fatalf("robots_txt after undo = %q", v)
	}
	if res := call(t, ca, "undo_change", map[string]any{"change_set_id": begun.ChangeSetID}); !res.IsError ||
		!strings.Contains(resultText(res), "already undone") {
		t.Fatalf("second undo: %s", resultText(res))
	}
}

func TestUndoConflictListsEntities(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("settings")
	cs := e.client(tok)
	begun := decode[beginOut](t, call(t, cs, "begin_change", map[string]any{"label": "robots"}))
	set, _ := e.repo.GetChangeSet(context.Background(), begun.ChangeSetID)
	ctx := actor.With(context.Background(), actor.Actor{Kind: actor.Agent, Owner: set.Owner, UserID: e.uid,
		Scopes: actor.ScopeSet(0xff)})
	wctx, done, err := withChangeSet(ctx, e.deps, ChangeArg{ChangeSetID: begun.ChangeSetID}, "x")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.deps.Core.SetSetting(wctx, "robots_txt", json.RawMessage(`"a"`)); err != nil {
		t.Fatal(err)
	}
	done()
	// Someone else changes it since.
	e.repo.SetSetting(context.Background(), "robots_txt", `"b"`)
	res := call(t, cs, "undo_change", map[string]any{"change_set_id": begun.ChangeSetID})
	if !res.IsError || !strings.Contains(resultText(res), "setting:robots_txt") {
		t.Fatalf("conflict: %v %s", res.IsError, resultText(res))
	}
}

func TestWithChangeSetEmptyCreatesAndCloses(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	ctx := actor.With(context.Background(), actor.Actor{Kind: actor.Agent, Owner: "pat:7", UserID: e.uid,
		Scopes: actor.ScopeSet(0xff)})

	// A write lands in a new set labelled with the tool name, closed after.
	wctx, done, err := withChangeSet(ctx, e.deps, ChangeArg{}, "set_robots")
	if err != nil {
		t.Fatal(err)
	}
	id := actor.From(wctx).ChangeSetID
	cs, _ := e.repo.GetChangeSet(context.Background(), id)
	if cs == nil || cs.Label != "set_robots" || cs.Owner != "pat:7" || cs.Status != "open" {
		t.Fatalf("auto set = %+v", cs)
	}
	if _, _, err := e.deps.Core.SetSetting(wctx, "robots_txt", json.RawMessage(`"x"`)); err != nil {
		t.Fatal(err)
	}
	done()
	if cs, _ := e.repo.GetChangeSet(context.Background(), id); cs == nil || cs.Status != "closed" || cs.Entities != 1 {
		t.Fatalf("after done: %+v, want closed with 1 entity", cs)
	}

	// A failed write leaves no empty set behind.
	wctx, done, err = withChangeSet(ctx, e.deps, ChangeArg{}, "set_bad")
	if err != nil {
		t.Fatal(err)
	}
	id = actor.From(wctx).ChangeSetID
	if _, _, err := e.deps.Core.SetSetting(wctx, "not_a_key", json.RawMessage(`1`)); err == nil {
		t.Fatal("bad key accepted")
	}
	done()
	if cs, _ := e.repo.GetChangeSet(context.Background(), id); cs != nil {
		t.Fatalf("empty auto set kept: %+v", cs)
	}

	// Unknown id.
	if _, _, err := withChangeSet(ctx, e.deps, ChangeArg{ChangeSetID: "cs_0000000000000000"}, "x"); err == nil {
		t.Fatal("unknown set accepted")
	}
}

func TestWaitForBuild(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("content")
	cs := e.client(tok)

	if res := call(t, cs, "wait_for_build", map[string]any{"build_id": 42}); !res.IsError {
		t.Fatal("unknown build accepted")
	}
	st := decode[buildStatusOut](t, call(t, cs, "get_build_status", map[string]any{}))
	if st.Latest != nil || st.Queued != nil {
		t.Fatalf("status with no builds = %+v", st)
	}

	id1, _ := e.deps.Builds.Trigger("agent")
	id2, _ := e.deps.Builds.Trigger("agent") // queued behind id1

	st = decode[buildStatusOut](t, call(t, cs, "get_build_status", map[string]any{}))
	if st.Latest == nil || st.Latest.ID != id1 || st.Latest.Status != builds.Running ||
		st.Queued == nil || st.Queued.ID != id2 {
		t.Fatalf("status = %+v", st)
	}

	// Times out while running.
	out := decode[waitOut](t, call(t, cs, "wait_for_build", map[string]any{"build_id": id1, "timeout_s": 1}))
	if out.Status != string(builds.Running) || out.FinishedAt != nil {
		t.Fatalf("wait (timeout) = %+v", out)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	var got waitOut
	go func() {
		defer wg.Done()
		got = decode[waitOut](t, call(t, cs, "wait_for_build", map[string]any{"build_id": id1}))
	}()
	time.Sleep(50 * time.Millisecond)
	e.build.release <- nil
	wg.Wait()
	if got.Status != string(builds.Succeeded) || got.FinishedAt == nil || got.URL != testSite || got.BuildID != id1 {
		t.Fatalf("wait = %+v", got)
	}

	// The queued build now runs and fails.
	e.build.release <- errors.New("exit status 1")
	got = decode[waitOut](t, call(t, cs, "wait_for_build", map[string]any{"build_id": id2, "timeout_s": 5}))
	if got.Status != string(builds.Failed) || !strings.Contains(got.ErrorTail, "boom at line 3") {
		t.Fatalf("failed build = %+v", got)
	}
	if res := call(t, cs, "wait_for_build", map[string]any{"build_id": id2, "timeout_s": 301}); !res.IsError {
		t.Fatal("timeout_s over 300 accepted")
	}
}

func TestToolErrorText(t *testing.T) {
	ref := changes.Ref{Type: changes.Page, Key: "3"}
	partial := &services.PartialUndoError{Restored: []changes.Ref{ref},
		NotRestored: []changes.Ref{{Type: changes.Calendar, Key: "9"}}, Cause: &services.ConflictError{Entities: []changes.Ref{ref}}}
	cases := []struct {
		err  error
		want []string
	}{
		{partial, []string{"restored page:3", "not restored calendar:9"}},
		{&services.ConflictError{Entities: []changes.Ref{ref}}, []string{"page:3", "Undo is all or nothing"}},
		{&services.Error{Status: 422, Code: "invalid", Message: "must be one of left|center|right", Path: "sections[2].config.align"},
			[]string{"must be one of left|center|right (at sections[2].config.align)", "Fix"}},
		{services.Conflict(services.StaleWriteMessage), []string{"changed since you read it", "Read it again"}},
		{services.Conflict(`slug "about" already used in language "en"`), []string{`slug "about"`, "isn't taken"}},
		{services.ErrBookingDisabled, []string{"COMMERCE_ENABLED"}},
		{fmt.Errorf("disk on fire"), []string{"internal error"}},
	}
	for _, c := range cases {
		got := toolErrorText(c.err)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("toolErrorText(%v) = %q, want it to contain %q", c.err, got, w)
			}
		}
	}
	if strings.Contains(toolErrorText(fmt.Errorf("disk on fire")), "disk") {
		t.Error("internal error detail leaked to the agent")
	}
}

func TestRequireSettingScope(t *testing.T) {
	ctx := actor.With(context.Background(), actor.Actor{Kind: actor.Agent, Owner: "pat:1", Scopes: actor.ScopeSet(0)})
	design, _ := actor.ParseScopes("design")
	ctx = actor.With(ctx, actor.Actor{Kind: actor.Agent, Owner: "pat:1", Scopes: design})
	if err := requireSettingScope(ctx, "theme"); err != nil {
		t.Fatalf("theme with design: %v", err)
	}
	if err := requireSettingScope(ctx, "custom_code"); err == nil || !strings.Contains(err.Error(), "code") {
		t.Fatalf("custom_code with design: %v", err)
	}
	if err := requireSettingScope(ctx, "smtp"); err == nil {
		t.Fatal("unknown key accepted")
	}
}
