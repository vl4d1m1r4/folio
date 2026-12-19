package models_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"folio/internal/db"
	"folio/internal/models"
)

func agentTestRepo(t *testing.T) (*sql.DB, *models.Repository, int64) {
	t.Helper()
	conn := openTestDB(t)
	res, err := conn.Exec(`INSERT INTO admin_users (username, password_hash) VALUES ('admin', 'h')`)
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := res.LastInsertId()
	return conn, models.NewRepository(conn), uid
}

func hashOf(s string) string { return strings.Repeat(s, 64)[:64] }

func newGrant(t *testing.T, repo *models.Repository, uid int64) int64 {
	t.Helper()
	ctx := context.Background()
	if c, _ := repo.GetOAuthClient(ctx, "c1"); c == nil {
		if err := repo.CreateOAuthClient(ctx, models.OAuthClient{ClientID: "c1", ClientName: "Claude", RedirectURIs: []string{"https://claude.ai/cb"}}); err != nil {
			t.Fatal(err)
		}
	}
	id, err := repo.CreateGrant(ctx, models.AgentGrant{ClientID: "c1", UserID: uid, Scopes: "content design", Resource: "https://x.example/mcp"})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestCreateAndListPATs(t *testing.T) {
	_, repo, uid := agentTestRepo(t)
	ctx := context.Background()
	exp := time.Now().Add(30 * 24 * time.Hour).UTC().Truncate(time.Second)
	id, err := repo.CreateAgentToken(ctx, models.AgentToken{Kind: models.TokenPAT, Name: "ci", TokenHash: hashOf("a"), Scopes: "content", UserID: uid, ExpiresAt: &exp})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateAgentToken(ctx, models.AgentToken{Kind: models.TokenPAT, Name: "gone", TokenHash: hashOf("b"), Scopes: "code", UserID: uid}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateAgentToken(ctx, models.AgentToken{Kind: models.TokenPAT, TokenHash: hashOf("a"), Scopes: "code", UserID: uid}); err == nil {
		t.Fatal("duplicate hash accepted")
	}
	// Revoking the second leaves only the first listed.
	pats, _ := repo.ListPATs(ctx)
	for _, p := range pats {
		if p.Name == "gone" {
			if ok, err := repo.RevokeAgentToken(ctx, p.ID); !ok || err != nil {
				t.Fatalf("revoke: %v %v", ok, err)
			}
		}
	}
	pats, err = repo.ListPATs(ctx)
	if err != nil || len(pats) != 1 {
		t.Fatalf("ListPATs = %+v, %v", pats, err)
	}
	p := pats[0]
	if p.ID != id || p.Name != "ci" || p.Scopes != "content" || p.ExpiresAt == nil || !p.ExpiresAt.Equal(exp) || p.CreatedAt.IsZero() || p.TokenHash != "" {
		t.Fatalf("listed PAT = %+v", p)
	}

	tok, err := repo.GetAgentTokenByHash(ctx, hashOf("a"))
	if err != nil || tok == nil || tok.ID != id || tok.UserID != uid || tok.Grant != nil {
		t.Fatalf("GetAgentTokenByHash = %+v, %v", tok, err)
	}
	if tok, err := repo.GetAgentTokenByHash(ctx, hashOf("z")); tok != nil || err != nil {
		t.Fatalf("missing hash = %+v, %v", tok, err)
	}
	if byID, err := repo.GetAgentTokenByID(ctx, id); err != nil || byID == nil || byID.TokenHash != hashOf("a") || byID.UserID != uid {
		t.Fatalf("GetAgentTokenByID = %+v, %v", byID, err)
	}
	if tok, err := repo.GetAgentTokenByID(ctx, 9999); tok != nil || err != nil {
		t.Fatalf("missing id = %+v, %v", tok, err)
	}
	if ok, _ := repo.RevokeAgentToken(ctx, 9999); ok {
		t.Fatal("revoked a missing token")
	}
}

func TestRevokeAgentTokenOnlyPATs(t *testing.T) {
	_, repo, uid := agentTestRepo(t)
	ctx := context.Background()
	gid := newGrant(t, repo, uid)
	id, err := repo.CreateAgentToken(ctx, models.AgentToken{Kind: models.TokenOAuthAccess, TokenHash: hashOf("a"), Scopes: "content", UserID: uid, GrantID: gid})
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.RevokeAgentToken(ctx, id); ok || err != nil {
		t.Fatalf("revoked an OAuth token through the PAT path: %v %v", ok, err)
	}
}

func TestRevokeGrantRevokesTokens(t *testing.T) {
	_, repo, uid := agentTestRepo(t)
	ctx := context.Background()
	gid := newGrant(t, repo, uid)
	other := newGrant(t, repo, uid)
	for i, h := range []string{"a", "b"} {
		kind := models.TokenOAuthAccess
		if i == 1 {
			kind = models.TokenOAuthRefresh
		}
		if _, err := repo.CreateAgentToken(ctx, models.AgentToken{Kind: kind, TokenHash: hashOf(h), Scopes: "content", UserID: uid, GrantID: gid}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.CreateAgentToken(ctx, models.AgentToken{Kind: models.TokenOAuthAccess, TokenHash: hashOf("c"), Scopes: "content", UserID: uid, GrantID: other}); err != nil {
		t.Fatal(err)
	}

	grants, err := repo.ListGrants(ctx)
	if err != nil || len(grants) != 2 || grants[0].ClientName != "Claude" || grants[0].Scopes != "content design" {
		t.Fatalf("ListGrants = %+v, %v", grants, err)
	}

	if ok, err := repo.RevokeGrant(ctx, gid); !ok || err != nil {
		t.Fatalf("RevokeGrant: %v %v", ok, err)
	}
	for _, h := range []string{"a", "b"} {
		tok, _ := repo.GetAgentTokenByHash(ctx, hashOf(h))
		if tok.RevokedAt == nil || tok.Grant == nil || tok.Grant.RevokedAt == nil {
			t.Fatalf("token %s after grant revoke: %+v grant %+v", h, tok, tok.Grant)
		}
	}
	if tok, _ := repo.GetAgentTokenByHash(ctx, hashOf("c")); tok.RevokedAt != nil || tok.Grant.RevokedAt != nil {
		t.Fatal("other grant's token revoked")
	}
	grants, _ = repo.ListGrants(ctx)
	if len(grants) != 1 || grants[0].ID != other {
		t.Fatalf("revoked grant still listed: %+v", grants)
	}
	if ok, _ := repo.RevokeGrant(ctx, gid); ok {
		t.Fatal("revoking twice reported success")
	}
}

func TestTouchAgentToken(t *testing.T) {
	conn, repo, uid := agentTestRepo(t)
	ctx := context.Background()
	gid := newGrant(t, repo, uid)
	id, _ := repo.CreateAgentToken(ctx, models.AgentToken{Kind: models.TokenOAuthAccess, TokenHash: hashOf("a"), Scopes: "content", UserID: uid, GrantID: gid})
	t0 := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	read := func() (string, string) {
		var a, b string
		conn.QueryRow(`SELECT t.last_used_at, g.last_used_at FROM agent_tokens t JOIN agent_grants g ON g.id = t.grant_id WHERE t.id = ?`, id).Scan(&a, &b)
		return a, b
	}
	for _, step := range []struct {
		at   time.Time
		want string
	}{
		{t0, "2026-12-19T10:00:00Z"},
		{t0.Add(59 * time.Second), "2026-12-19T10:00:00Z"},
		{t0.Add(60 * time.Second), "2026-12-19T10:01:00Z"},
	} {
		if err := repo.TouchAgentToken(ctx, id, gid, step.at); err != nil {
			t.Fatal(err)
		}
		if a, b := read(); a != step.want || b != step.want {
			t.Fatalf("at %v: token %q grant %q, want %q", step.at, a, b, step.want)
		}
	}
}

func TestOAuthClientsAndCodes(t *testing.T) {
	_, repo, uid := agentTestRepo(t)
	ctx := context.Background()
	if c, err := repo.GetOAuthClient(ctx, "nope"); c != nil || err != nil {
		t.Fatalf("missing client: %+v %v", c, err)
	}
	for _, id := range []string{"c1", "c2"} {
		if err := repo.CreateOAuthClient(ctx, models.OAuthClient{ClientID: id, ClientName: "App " + id, RedirectURIs: []string{"http://127.0.0.1:3000/cb", "https://a.example/cb"}}); err != nil {
			t.Fatal(err)
		}
	}
	c, err := repo.GetOAuthClient(ctx, "c1")
	if err != nil || c.ClientName != "App c1" || len(c.RedirectURIs) != 2 || c.RedirectURIs[1] != "https://a.example/cb" || c.FirstAuthorizedAt != nil {
		t.Fatalf("client = %+v, %v", c, err)
	}
	if n, _ := repo.CountOAuthClients(ctx); n != 2 {
		t.Fatalf("count = %d", n)
	}
	if err := repo.MarkClientAuthorized(ctx, "c1", time.Now()); err != nil {
		t.Fatal(err)
	}
	// Only the never-authorized c2 is purged.
	n, err := repo.PurgeUnauthorizedClients(ctx, time.Now().Add(time.Minute))
	if err != nil || n != 1 {
		t.Fatalf("purge = %d, %v", n, err)
	}
	if c, _ := repo.GetOAuthClient(ctx, "c2"); c != nil {
		t.Fatal("c2 not purged")
	}
	if c, _ := repo.GetOAuthClient(ctx, "c1"); c == nil || c.FirstAuthorizedAt == nil {
		t.Fatalf("c1 = %+v", c)
	}

	now := time.Now().UTC()
	code := models.OAuthCode{CodeHash: hashOf("k"), ClientID: "c1", UserID: uid, RedirectURI: "https://a.example/cb",
		CodeChallenge: "chal", Scopes: "content", Resource: "https://x.example/mcp", ExpiresAt: now.Add(5 * time.Minute)}
	if err := repo.CreateOAuthCode(ctx, code); err != nil {
		t.Fatal(err)
	}
	exp := now.Add(time.Hour)
	tok := func(h string) models.AgentToken { return models.AgentToken{TokenHash: hashOf(h), ExpiresAt: &exp} }
	ok := func(models.OAuthCode) error { return nil }
	got, gid, err := repo.ExchangeOAuthCode(ctx, hashOf("k"), now, ok, tok("a"), tok("r"))
	if err != nil || got == nil || gid == 0 || got.ClientID != "c1" || got.UserID != uid || got.CodeChallenge != "chal" || got.Resource != code.Resource {
		t.Fatalf("use code = %+v, %d, %v", got, gid, err)
	}
	for _, h := range []string{"a", "r"} {
		at, _ := repo.GetAgentTokenByHash(ctx, hashOf(h))
		if at == nil || at.GrantID != gid || at.Scopes != "content" || at.UserID != uid || at.RevokedAt != nil {
			t.Fatalf("token %s = %+v", h, at)
		}
	}
	// Second use: the grant issued from the code and its tokens are revoked.
	if got, _, err := repo.ExchangeOAuthCode(ctx, hashOf("k"), now, ok, tok("a2"), tok("r2")); got != nil || !errors.Is(err, models.ErrCodeReused) {
		t.Fatalf("second use = %+v, %v", got, err)
	}
	for _, h := range []string{"a", "r"} {
		if at, _ := repo.GetAgentTokenByHash(ctx, hashOf(h)); at == nil || at.RevokedAt == nil || at.Grant.RevokedAt == nil {
			t.Fatalf("token %s not revoked after code reuse: %+v", h, at)
		}
	}
	if at, _ := repo.GetAgentTokenByHash(ctx, hashOf("a2")); at != nil {
		t.Fatal("token issued on reuse")
	}
	code.CodeHash = hashOf("e")
	code.ExpiresAt = now.Add(-time.Second)
	repo.CreateOAuthCode(ctx, code)
	if got, _, err := repo.ExchangeOAuthCode(ctx, hashOf("e"), now, ok, tok("a3"), tok("r3")); got != nil || !errors.Is(err, models.ErrCodeInvalid) {
		t.Fatalf("expired code used: %+v, %v", got, err)
	}
	if _, _, err := repo.ExchangeOAuthCode(ctx, hashOf("u"), now, ok, tok("a3"), tok("r3")); !errors.Is(err, models.ErrCodeInvalid) {
		t.Fatalf("unknown code: %v", err)
	}
	// A failed check still consumes the code.
	code.CodeHash = hashOf("p")
	code.ExpiresAt = now.Add(5 * time.Minute)
	repo.CreateOAuthCode(ctx, code)
	bad := errors.New("pkce")
	if _, _, err := repo.ExchangeOAuthCode(ctx, hashOf("p"), now, func(models.OAuthCode) error { return bad }, tok("a4"), tok("r4")); err != bad {
		t.Fatalf("check error = %v", err)
	}
	if _, _, err := repo.ExchangeOAuthCode(ctx, hashOf("p"), now, ok, tok("a4"), tok("r4")); !errors.Is(err, models.ErrCodeReused) {
		t.Fatalf("code reusable after failed check: %v", err)
	}
}

func TestCreateOAuthClientCapped(t *testing.T) {
	_, repo, _ := agentTestRepo(t)
	ctx := context.Background()
	for i, want := range []bool{true, true, false} {
		ok, err := repo.CreateOAuthClientCapped(ctx, models.OAuthClient{ClientID: string(rune('a' + i)), ClientName: "x", RedirectURIs: []string{"https://a/cb"}}, 2)
		if err != nil || ok != want {
			t.Fatalf("insert %d = %v, %v; want %v", i, ok, err, want)
		}
	}
	if n, _ := repo.CountOAuthClients(ctx); n != 2 {
		t.Fatalf("count = %d", n)
	}
}

func TestRotateRefresh(t *testing.T) {
	_, repo, uid := agentTestRepo(t)
	ctx := context.Background()
	gid := newGrant(t, repo, uid)
	now := time.Now().UTC().Truncate(time.Second)
	exp := now.Add(90 * 24 * time.Hour)
	if _, err := repo.CreateAgentToken(ctx, models.AgentToken{Kind: models.TokenOAuthRefresh, TokenHash: hashOf("r"), Scopes: "content", UserID: uid, GrantID: gid, ExpiresAt: &exp}); err != nil {
		t.Fatal(err)
	}
	aexp := now.Add(time.Hour)
	grant, err := repo.RotateRefresh(ctx, hashOf("r"), now,
		models.AgentToken{TokenHash: hashOf("a"), ExpiresAt: &aexp},
		models.AgentToken{TokenHash: hashOf("s"), ExpiresAt: &exp})
	if err != nil || grant == nil || grant.ID != gid {
		t.Fatalf("rotate: %+v %v", grant, err)
	}
	for h, kind := range map[string]string{"a": models.TokenOAuthAccess, "s": models.TokenOAuthRefresh} {
		tok, _ := repo.GetAgentTokenByHash(ctx, hashOf(h))
		if tok == nil || tok.Kind != kind || tok.GrantID != gid || tok.UserID != uid || tok.Scopes != "content" {
			t.Fatalf("new %s token = %+v", kind, tok)
		}
	}
	// Reusing the rotated refresh token revokes the whole grant.
	_, err = repo.RotateRefresh(ctx, hashOf("r"), now,
		models.AgentToken{TokenHash: hashOf("b")}, models.AgentToken{TokenHash: hashOf("t")})
	if !errors.Is(err, models.ErrRefreshReused) {
		t.Fatalf("reuse: %v", err)
	}
	if tok, _ := repo.GetAgentTokenByHash(ctx, hashOf("s")); tok.RevokedAt == nil || tok.Grant.RevokedAt == nil {
		t.Fatal("grant not revoked after refresh reuse")
	}
	if tok, _ := repo.GetAgentTokenByHash(ctx, hashOf("b")); tok != nil {
		t.Fatal("tokens issued on reuse")
	}
	// The newest refresh token no longer works either.
	if _, err := repo.RotateRefresh(ctx, hashOf("s"), now, models.AgentToken{TokenHash: hashOf("c")}, models.AgentToken{TokenHash: hashOf("u")}); !errors.Is(err, models.ErrRefreshInvalid) {
		t.Fatalf("refresh on revoked grant: %v", err)
	}
	if _, err := repo.RotateRefresh(ctx, hashOf("q"), now, models.AgentToken{TokenHash: hashOf("c")}, models.AgentToken{TokenHash: hashOf("u")}); !errors.Is(err, models.ErrRefreshInvalid) {
		t.Fatalf("unknown refresh: %v", err)
	}
}

func TestRotateRefreshRejectsExpiredAndCutoff(t *testing.T) {
	_, repo, uid := agentTestRepo(t)
	ctx := context.Background()
	gid := newGrant(t, repo, uid)
	now := time.Now().UTC()
	past := now.Add(-time.Second)
	future := now.Add(time.Hour)
	repo.CreateAgentToken(ctx, models.AgentToken{Kind: models.TokenOAuthRefresh, TokenHash: hashOf("x"), Scopes: "content", UserID: uid, GrantID: gid, ExpiresAt: &past})
	repo.CreateAgentToken(ctx, models.AgentToken{Kind: models.TokenOAuthRefresh, TokenHash: hashOf("y"), Scopes: "content", UserID: uid, GrantID: gid, ExpiresAt: &future})
	repo.CreateAgentToken(ctx, models.AgentToken{Kind: models.TokenOAuthAccess, TokenHash: hashOf("z"), Scopes: "content", UserID: uid, GrantID: gid, ExpiresAt: &future})
	nt := func(h string) models.AgentToken { return models.AgentToken{TokenHash: hashOf(h)} }
	if _, err := repo.RotateRefresh(ctx, hashOf("x"), now, nt("1"), nt("2")); !errors.Is(err, models.ErrRefreshInvalid) {
		t.Fatalf("expired: %v", err)
	}
	if _, err := repo.RotateRefresh(ctx, hashOf("z"), now, nt("1"), nt("2")); !errors.Is(err, models.ErrRefreshInvalid) {
		t.Fatalf("access token as refresh: %v", err)
	}
	if err := repo.UpdateAdminPassword(ctx, uid, "h2", now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RotateRefresh(ctx, hashOf("y"), now, nt("1"), nt("2")); !errors.Is(err, models.ErrRefreshInvalid) {
		t.Fatalf("before session cutoff: %v", err)
	}
}

func TestRotateRefreshSessionCutoffBoundary(t *testing.T) {
	conn, repo, uid := agentTestRepo(t)
	ctx := context.Background()
	gid := newGrant(t, repo, uid)
	future := time.Now().Add(time.Hour)
	id, err := repo.CreateAgentToken(ctx, models.AgentToken{Kind: models.TokenOAuthRefresh, TokenHash: hashOf("r"), Scopes: "content", UserID: uid, GrantID: gid, ExpiresAt: &future})
	if err != nil {
		t.Fatal(err)
	}
	// The cutoff equals the refresh token's created_at.
	if _, err := conn.Exec(`UPDATE admin_users SET sessions_valid_after =
		strftime('%Y-%m-%d %H:%M:%S', (SELECT created_at FROM agent_tokens WHERE id = ?)) WHERE id = ?`, id, uid); err != nil {
		t.Fatal(err)
	}
	nt := func(h string) models.AgentToken { return models.AgentToken{TokenHash: hashOf(h)} }
	if _, err := repo.RotateRefresh(ctx, hashOf("r"), time.Now(), nt("1"), nt("2")); !errors.Is(err, models.ErrRefreshInvalid) {
		t.Fatalf("cutoff == created_at: %v", err)
	}
}

func TestListsIncludeOwnerUsername(t *testing.T) {
	conn, repo, uid := agentTestRepo(t)
	ctx := context.Background()
	res, err := conn.Exec(`INSERT INTO admin_users (username, password_hash) VALUES ('bob', 'h')`)
	if err != nil {
		t.Fatal(err)
	}
	bob, _ := res.LastInsertId()
	for i, u := range []int64{uid, bob} {
		if _, err := repo.CreateAgentToken(ctx, models.AgentToken{Kind: models.TokenPAT, Name: "t", TokenHash: hashOf(string(rune('a' + i))), Scopes: "content", UserID: u}); err != nil {
			t.Fatal(err)
		}
	}
	pats, err := repo.ListPATs(ctx)
	if err != nil || len(pats) != 2 || pats[0].Username != "bob" || pats[1].Username != "admin" {
		t.Fatalf("ListPATs owners = %+v, %v", pats, err)
	}
	newGrant(t, repo, bob)
	grants, err := repo.ListGrants(ctx)
	if err != nil || len(grants) != 1 || grants[0].Username != "bob" {
		t.Fatalf("ListGrants owners = %+v, %v", grants, err)
	}
}

// I3: an unknown code is refused from a plain read, so a flood of junk codes
// never queues behind (or takes) the write lock.
func TestExchangeUnknownCodeSkipsWriteLock(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "lock.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	repo := models.NewRepository(database)
	tx, err := database.BeginTx(context.Background(), nil) // BEGIN IMMEDIATE: holds the write lock
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO admin_users (username, password_hash) VALUES ('locker', 'h')`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	ok := func(models.OAuthCode) error { return nil }
	exp := time.Now().Add(time.Hour)
	tok := func(s string) models.AgentToken { return models.AgentToken{TokenHash: hashOf(s), ExpiresAt: &exp} }
	if got, _, err := repo.ExchangeOAuthCode(ctx, hashOf("j"), time.Now(), ok, tok("a"), tok("r")); got != nil || !errors.Is(err, models.ErrCodeInvalid) {
		t.Fatalf("junk code: %+v, %v (want ErrCodeInvalid without waiting for the lock)", got, err)
	}
}
