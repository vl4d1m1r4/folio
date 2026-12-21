package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"

	"folio/internal/agentauth"
	"folio/internal/middleware"
	"folio/internal/models"
)

func newAgentsTestEnv(t *testing.T) (*echo.Echo, *models.Repository, string) {
	t.Helper()
	e, repo := newAuthTestEnv(t)
	h := NewAgentsHandler(repo)
	admin := e.Group("/api/v1/admin", middleware.JWTMiddleware(testJWTSecret, repo.AdminSessionCutoff))
	admin.GET("/agents/connection", h.Connection)
	admin.GET("/agents/tokens", h.ListTokens)
	admin.POST("/agents/tokens", h.CreateToken)
	admin.DELETE("/agents/tokens/:id", h.RevokeToken)
	admin.GET("/agents/grants", h.ListGrants)
	admin.DELETE("/agents/grants/:id", h.RevokeGrant)
	return e, repo, oldSession(t)
}

func TestCreatePATHandler(t *testing.T) {
	e, repo, session := newAgentsTestEnv(t)
	rec := doReq(e, http.MethodPost, "/api/v1/admin/agents/tokens",
		`{"name":"ci","scopes":["design","content"],"expires_in_days":30}`, withCookie(session))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var created struct {
		ID        int64      `json:"id"`
		Token     string     `json:"token"`
		Name      string     `json:"name"`
		Scopes    []string   `json:"scopes"`
		ExpiresAt *time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rec.Body.String(), `"owner":"admin"`) {
		t.Fatalf("create response lacks the owner: %s", rec.Body)
	}
	if !strings.HasPrefix(created.Token, agentauth.PATPrefix) || created.Name != "ci" ||
		strings.Join(created.Scopes, " ") != "content design" || created.ExpiresAt == nil {
		t.Fatalf("created = %+v", created)
	}
	if d := time.Until(*created.ExpiresAt); d < 29*24*time.Hour || d > 31*24*time.Hour {
		t.Fatalf("expires in %v", d)
	}
	ctx := context.Background()
	stored, err := repo.GetAgentTokenByHash(ctx, agentauth.HashToken(created.Token))
	if err != nil || stored == nil || stored.ID != created.ID || stored.Kind != models.TokenPAT {
		t.Fatalf("stored token by hash = %+v, %v", stored, err)
	}
	admin, _ := repo.GetAdminByUsername(ctx, "admin")
	if stored.UserID != admin.ID {
		t.Fatalf("token user %d, want %d", stored.UserID, admin.ID)
	}
	if strings.Contains(stored.TokenHash, created.Token) {
		t.Fatal("plaintext stored")
	}

	rec = doReq(e, http.MethodGet, "/api/v1/admin/agents/tokens", "", withCookie(session))
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	if strings.Contains(body, created.Token) || strings.Contains(body, stored.TokenHash) || strings.Contains(body, `"token"`) {
		t.Fatalf("list leaks the token: %s", body)
	}
	var list []map[string]any
	json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list) != 1 || list[0]["name"] != "ci" || list[0]["owner"] != "admin" || list[0]["last_used_at"] != nil {
		t.Fatalf("list = %s", body)
	}

	// Never-expiring token.
	rec = doReq(e, http.MethodPost, "/api/v1/admin/agents/tokens", `{"name":"forever","scopes":["code"],"expires_in_days":null}`, withCookie(session))
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"expires_at":null`) {
		t.Fatalf("no expiry: %d %s", rec.Code, rec.Body)
	}

	// Revoke the first one.
	rec = doReq(e, http.MethodDelete, "/api/v1/admin/agents/tokens/"+jsonInt(created.ID), "", withCookie(session))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body)
	}
	if _, err := agentauth.Verify(ctx, repo, created.Token, time.Now(), ""); err == nil {
		t.Fatal("revoked token still verifies")
	}
	rec = doReq(e, http.MethodDelete, "/api/v1/admin/agents/tokens/"+jsonInt(created.ID), "", withCookie(session))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("revoke twice: %d", rec.Code)
	}
	rec = doReq(e, http.MethodDelete, "/api/v1/admin/agents/tokens/abc", "", withCookie(session))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("revoke bad id: %d", rec.Code)
	}
}

func jsonInt(n int64) string { b, _ := json.Marshal(n); return string(b) }

func TestCreatePATValidation(t *testing.T) {
	e, repo, session := newAgentsTestEnv(t)
	for name, body := range map[string]string{
		"empty name":     `{"name":"  ","scopes":["content"]}`,
		"long name":      `{"name":"` + strings.Repeat("x", 101) + `","scopes":["content"]}`,
		"no scopes":      `{"name":"a","scopes":[]}`,
		"missing scopes": `{"name":"a"}`,
		"unknown scope":  `{"name":"a","scopes":["content","admin"]}`,
		"empty scope":    `{"name":"a","scopes":[""]}`,
		"bad expiry":     `{"name":"a","scopes":["content"],"expires_in_days":7}`,
		"zero expiry":    `{"name":"a","scopes":["content"],"expires_in_days":0}`,
	} {
		rec := doReq(e, http.MethodPost, "/api/v1/admin/agents/tokens", body, withCookie(session))
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := doReq(e, http.MethodPost, "/api/v1/admin/agents/tokens", `{"name":`, withCookie(session)); rec.Code != http.StatusBadRequest {
		t.Errorf("bad json: %d", rec.Code)
	}
	if rec := doReq(e, http.MethodPost, "/api/v1/admin/agents/tokens", `{"name":"a","scopes":["content"]}`, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no session: %d", rec.Code)
	}
	// A 100-character name is fine.
	if rec := doReq(e, http.MethodPost, "/api/v1/admin/agents/tokens", `{"name":"`+strings.Repeat("é", 100)+`","scopes":["content"],"expires_in_days":365}`, withCookie(session)); rec.Code != http.StatusCreated {
		t.Errorf("100 chars: %d %s", rec.Code, rec.Body)
	}
	if pats, _ := repo.ListPATs(context.Background()); len(pats) != 1 {
		t.Fatalf("stored %d tokens, want 1", len(pats))
	}
}

func TestAgentGrantsHandler(t *testing.T) {
	e, repo, session := newAgentsTestEnv(t)
	ctx := context.Background()
	admin, _ := repo.GetAdminByUsername(ctx, "admin")
	repo.CreateOAuthClient(ctx, models.OAuthClient{ClientID: "c1", ClientName: "Claude", RedirectURIs: []string{"https://claude.ai/cb"}})
	gid, err := repo.CreateGrant(ctx, models.AgentGrant{ClientID: "c1", UserID: admin.ID, Scopes: "content code", Resource: "https://x.example/mcp"})
	if err != nil {
		t.Fatal(err)
	}
	access, ah := agentauth.NewToken(agentauth.AccessPrefix)
	exp := time.Now().Add(time.Hour)
	repo.CreateAgentToken(ctx, models.AgentToken{Kind: models.TokenOAuthAccess, TokenHash: ah, Scopes: "content", UserID: admin.ID, GrantID: gid, ExpiresAt: &exp})

	rec := doReq(e, http.MethodGet, "/api/v1/admin/agents/grants", "", withCookie(session))
	var grants []map[string]any
	json.Unmarshal(rec.Body.Bytes(), &grants)
	if rec.Code != http.StatusOK || len(grants) != 1 || grants[0]["client_name"] != "Claude" || grants[0]["owner"] != "admin" {
		t.Fatalf("grants: %d %s", rec.Code, rec.Body)
	}
	if s, _ := grants[0]["scopes"].([]any); len(s) != 2 {
		t.Fatalf("grant scopes: %s", rec.Body)
	}
	rec = doReq(e, http.MethodDelete, "/api/v1/admin/agents/grants/"+jsonInt(gid), "", withCookie(session))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("revoke grant: %d %s", rec.Code, rec.Body)
	}
	if _, err := agentauth.Verify(ctx, repo, access, time.Now(), "https://x.example/mcp"); err == nil {
		t.Fatal("token of a revoked grant still verifies")
	}
	if rec := doReq(e, http.MethodDelete, "/api/v1/admin/agents/grants/"+jsonInt(gid), "", withCookie(session)); rec.Code != http.StatusNotFound {
		t.Fatalf("revoke twice: %d", rec.Code)
	}
}

func TestAgentConnectionHandler(t *testing.T) {
	e, repo, session := newAgentsTestEnv(t)
	t.Setenv("SITE_URL", "")
	get := func() map[string]any {
		t.Helper()
		rec := doReq(e, http.MethodGet, "/api/v1/admin/agents/connection", "", func(r *http.Request) {
			withCookie(session)(r)
			r.Host = "evil.example"
			r.Header.Set("X-Forwarded-Host", "evil.example")
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("connection: %d %s", rec.Code, rec.Body)
		}
		var m map[string]any
		json.Unmarshal(rec.Body.Bytes(), &m)
		return m
	}
	repo.SetSetting(context.Background(), "site", `{"url":"https://yourblog.com"}`)
	if m := get(); m["oauth_ready"] != false || m["mcp_url"] != "" || m["site_url_note"] == "" {
		t.Fatalf("placeholder: %v", m)
	}
	repo.SetSetting(context.Background(), "site", `{"url":"https://blog.example.com/"}`)
	if m := get(); m["oauth_ready"] != true || m["mcp_url"] != "https://blog.example.com/mcp" ||
		m["canonical_url"] != "https://blog.example.com" || m["source"] != "setting" {
		t.Fatalf("setting: %v", m)
	}
	t.Setenv("SITE_URL", "https://pinned.example.com/")
	if m := get(); m["mcp_url"] != "https://pinned.example.com/mcp" || m["source"] != "env" {
		t.Fatalf("env: %v", m)
	}
}
