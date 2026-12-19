package agentauth

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strconv"
	"testing"
	"time"

	"folio/internal/actor"
	"folio/internal/db"
	"folio/internal/models"
)

const testResource = "https://blog.example.com/mcp"

func testRepo(t *testing.T) (*models.Repository, int64) {
	t.Helper()
	_, repo, uid := testDB(t)
	return repo, uid
}

func testDB(t *testing.T) (*sql.DB, *models.Repository, int64) {
	t.Helper()
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	res, err := conn.Exec(`INSERT INTO admin_users (username, password_hash) VALUES ('admin', 'h')`)
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := res.LastInsertId()
	return conn, models.NewRepository(conn), uid
}

func mustScopes(t *testing.T, s string) actor.ScopeSet {
	t.Helper()
	set, err := actor.ParseScopes(s)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func issuePAT(t *testing.T, repo *models.Repository, uid int64, expiresAt *time.Time) (string, int64) {
	t.Helper()
	plain, id, err := IssuePAT(context.Background(), repo, uid, "ci", mustScopes(t, "content design"), expiresAt)
	if err != nil {
		t.Fatalf("IssuePAT: %v", err)
	}
	return plain, id
}

// oauthPair registers a client, a grant for resource and an access and a
// refresh token on it.
func oauthPair(t *testing.T, repo *models.Repository, uid int64, resource string) (access, refresh string, grantID int64) {
	t.Helper()
	ctx := context.Background()
	if err := repo.CreateOAuthClient(ctx, models.OAuthClient{ClientID: "c1", ClientName: "Claude", RedirectURIs: []string{"https://claude.ai/cb"}}); err != nil {
		t.Fatal(err)
	}
	grantID, err := repo.CreateGrant(ctx, models.AgentGrant{ClientID: "c1", UserID: uid, Scopes: "content", Resource: resource})
	if err != nil {
		t.Fatal(err)
	}
	exp := time.Now().Add(time.Hour)
	access, ah := NewToken(AccessPrefix)
	if _, err := repo.CreateAgentToken(ctx, models.AgentToken{Kind: models.TokenOAuthAccess, TokenHash: ah, Scopes: "content", UserID: uid, GrantID: grantID, ExpiresAt: &exp}); err != nil {
		t.Fatal(err)
	}
	rexp := time.Now().Add(90 * 24 * time.Hour)
	refresh, rh := NewToken(RefreshPrefix)
	if _, err := repo.CreateAgentToken(ctx, models.AgentToken{Kind: models.TokenOAuthRefresh, TokenHash: rh, Scopes: "content", UserID: uid, GrantID: grantID, ExpiresAt: &rexp}); err != nil {
		t.Fatal(err)
	}
	return access, refresh, grantID
}

func wantInvalid(t *testing.T, cred *Credential, err error) {
	t.Helper()
	if cred != nil || !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("want ErrInvalidToken, got cred=%+v err=%v", cred, err)
	}
}

func TestNewTokenFormat(t *testing.T) {
	for _, p := range []string{PATPrefix, AccessPrefix, RefreshPrefix} {
		plain, hash := NewToken(p)
		if !regexp.MustCompile(`^` + p + `[A-Za-z0-9_-]{43}$`).MatchString(plain) {
			t.Errorf("token %q does not match %s + 43 base64url chars", plain, p)
		}
		if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(hash) || hash != HashToken(plain) {
			t.Errorf("hash %q is not the hex SHA-256 of the token", hash)
		}
		other, _ := NewToken(p)
		if other == plain {
			t.Error("two tokens are equal")
		}
	}
}

func TestVerifyPAT(t *testing.T) {
	repo, uid := testRepo(t)
	ctx := context.Background()
	plain, id := issuePAT(t, repo, uid, nil)

	cred, err := Verify(ctx, repo, plain, time.Now(), "")
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if cred.TokenID != id || cred.UserID != uid || cred.GrantID != 0 || cred.Kind != models.TokenPAT ||
		cred.Owner != "pat:"+strconv.FormatInt(id, 10) || cred.Scopes.String() != "content design" {
		t.Fatalf("credential = %+v", cred)
	}

	cred, err = Verify(ctx, repo, plain+"x", time.Now(), "")
	wantInvalid(t, cred, err)
	cred, err = Verify(ctx, repo, "", time.Now(), "")
	wantInvalid(t, cred, err)

	info, err := Verifier(repo)(ctx, plain, nil)
	if err != nil {
		t.Fatalf("Verifier: %v", err)
	}
	if info.UserID != strconv.FormatInt(uid, 10) || len(info.Scopes) != 2 || info.Scopes[0] != "content" ||
		info.Extra["owner"] != cred0Owner(id) || info.Extra["token_id"] != id {
		t.Fatalf("TokenInfo = %+v", info)
	}
	if d := time.Until(info.Expiration); d < 23*time.Hour || d > 25*time.Hour {
		t.Fatalf("PAT without expiry: Expiration in %v, want ~24h", d)
	}
	if _, err := Verifier(repo)(ctx, "folio_pat_nope", nil); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("Verifier bad token: %v", err)
	}
}

func cred0Owner(id int64) string { return "pat:" + strconv.FormatInt(id, 10) }

func TestVerifyExpired(t *testing.T) {
	repo, uid := testRepo(t)
	past := time.Now().Add(-time.Minute)
	plain, _ := issuePAT(t, repo, uid, &past)
	cred, err := Verify(context.Background(), repo, plain, time.Now(), "")
	wantInvalid(t, cred, err)

	future := time.Now().Add(time.Hour)
	plain, _ = issuePAT(t, repo, uid, &future)
	if _, err := Verify(context.Background(), repo, plain, time.Now(), ""); err != nil {
		t.Fatalf("unexpired: %v", err)
	}
	// Past the expiry by the caller's clock.
	cred, err = Verify(context.Background(), repo, plain, time.Now().Add(2*time.Hour), "")
	wantInvalid(t, cred, err)
}

func TestVerifyRevoked(t *testing.T) {
	repo, uid := testRepo(t)
	ctx := context.Background()
	plain, id := issuePAT(t, repo, uid, nil)
	ok, err := repo.RevokeAgentToken(ctx, id)
	if err != nil || !ok {
		t.Fatalf("revoke: %v %v", ok, err)
	}
	cred, err := Verify(ctx, repo, plain, time.Now(), "")
	wantInvalid(t, cred, err)
}

func TestVerifyRefreshKindRejected(t *testing.T) {
	repo, uid := testRepo(t)
	ctx := context.Background()
	access, refresh, grantID := oauthPair(t, repo, uid, testResource)

	cred, err := Verify(ctx, repo, refresh, time.Now(), testResource)
	wantInvalid(t, cred, err)

	cred, err = Verify(ctx, repo, access, time.Now(), testResource)
	if err != nil {
		t.Fatalf("access token: %v", err)
	}
	if cred.Kind != models.TokenOAuthAccess || cred.GrantID != grantID || cred.Owner != "grant:"+strconv.FormatInt(grantID, 10) {
		t.Fatalf("credential = %+v", cred)
	}
}

func TestVerifyRejectsBeforeSessionCutoff(t *testing.T) {
	repo, uid := testRepo(t)
	ctx := context.Background()
	plain, _ := issuePAT(t, repo, uid, nil)
	access, _, _ := oauthPair(t, repo, uid, testResource)
	// A password change after the tokens were created.
	if err := repo.UpdateAdminPassword(ctx, uid, "h2", time.Now().Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	cred, err := Verify(ctx, repo, plain, time.Now(), "")
	wantInvalid(t, cred, err)
	cred, err = Verify(ctx, repo, access, time.Now(), testResource)
	wantInvalid(t, cred, err)
}

func TestVerifyGrantRevoked(t *testing.T) {
	conn, repo, uid := testDB(t)
	ctx := context.Background()
	access, _, grantID := oauthPair(t, repo, uid, testResource)
	// Revoke the grant row only, leaving the token itself unrevoked.
	if _, err := conn.ExecContext(ctx, `UPDATE agent_grants SET revoked_at = CURRENT_TIMESTAMP WHERE id = ?`, grantID); err != nil {
		t.Fatal(err)
	}
	cred, err := Verify(ctx, repo, access, time.Now(), testResource)
	wantInvalid(t, cred, err)
}

func TestVerifyResourceMismatch(t *testing.T) {
	repo, uid := testRepo(t)
	ctx := context.Background()
	access, _, _ := oauthPair(t, repo, uid, testResource)
	cred, err := Verify(ctx, repo, access, time.Now(), "https://moved.example.com/mcp")
	wantInvalid(t, cred, err)
	cred, err = Verify(ctx, repo, access, time.Now(), "")
	wantInvalid(t, cred, err)

	// PATs are not bound to a resource.
	plain, _ := issuePAT(t, repo, uid, nil)
	if _, err := Verify(ctx, repo, plain, time.Now(), "https://moved.example.com/mcp"); err != nil {
		t.Fatalf("PAT: %v", err)
	}
}

func TestVerifierUsesCanonicalResource(t *testing.T) {
	repo, uid := testRepo(t)
	ctx := context.Background()
	t.Setenv("SITE_URL", "")
	access, _, _ := oauthPair(t, repo, uid, testResource)
	if _, err := Verifier(repo)(ctx, access, nil); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("no canonical URL: %v", err)
	}
	if err := repo.SetSetting(ctx, "site", `{"url":"https://blog.example.com/"}`); err != nil {
		t.Fatal(err)
	}
	info, err := Verifier(repo)(ctx, access, nil)
	if err != nil {
		t.Fatalf("matching canonical URL: %v", err)
	}
	if d := time.Until(info.Expiration); d < 59*time.Minute || d > time.Hour+time.Minute {
		t.Fatalf("access token Expiration in %v, want ~1h", d)
	}
}

func TestVerifyTouchesAtMostOncePerMinute(t *testing.T) {
	conn, repo, uid := testDB(t)
	ctx := context.Background()
	access, _, grantID := oauthPair(t, repo, uid, testResource)
	lastUsed := func() (tok, grant string) {
		t.Helper()
		var a, b *string
		if err := conn.QueryRowContext(ctx,
			`SELECT t.last_used_at, g.last_used_at FROM agent_tokens t JOIN agent_grants g ON g.id = t.grant_id
			 WHERE t.kind = 'oauth_access' AND g.id = ?`, grantID).Scan(&a, &b); err != nil {
			t.Fatal(err)
		}
		if a != nil {
			tok = *a
		}
		if b != nil {
			grant = *b
		}
		return
	}
	t0 := time.Now().UTC().Truncate(time.Second)
	if _, err := Verify(ctx, repo, access, t0, testResource); err != nil {
		t.Fatal(err)
	}
	tok1, grant1 := lastUsed()
	if tok1 == "" || grant1 == "" {
		t.Fatalf("last_used_at not set: token %q grant %q", tok1, grant1)
	}
	if _, err := Verify(ctx, repo, access, t0.Add(30*time.Second), testResource); err != nil {
		t.Fatal(err)
	}
	if tok2, grant2 := lastUsed(); tok2 != tok1 || grant2 != grant1 {
		t.Fatalf("touched within 60 s: %q→%q, %q→%q", tok1, tok2, grant1, grant2)
	}
	if _, err := Verify(ctx, repo, access, t0.Add(61*time.Second), testResource); err != nil {
		t.Fatal(err)
	}
	if tok3, grant3 := lastUsed(); tok3 == tok1 || grant3 == grant1 {
		t.Fatalf("not touched after 61 s: %q, %q", tok3, grant3)
	}
}

// setCutoffToCreatedAt sets the user's session cutoff to the token's own
// created_at plus offset seconds.
func setCutoffToCreatedAt(t *testing.T, conn *sql.DB, uid, tokenID int64, offset int) {
	t.Helper()
	if _, err := conn.Exec(`UPDATE admin_users SET sessions_valid_after =
		strftime('%Y-%m-%d %H:%M:%S', (SELECT created_at FROM agent_tokens WHERE id = ?), ? || ' seconds') WHERE id = ?`,
		tokenID, offset, uid); err != nil {
		t.Fatal(err)
	}
}

func TestVerifySessionCutoffBoundary(t *testing.T) {
	conn, repo, uid := testDB(t)
	ctx := context.Background()
	plain, id := issuePAT(t, repo, uid, nil)

	// A cutoff one second before the token was created leaves it valid.
	setCutoffToCreatedAt(t, conn, uid, id, -1)
	if _, err := Verify(ctx, repo, plain, time.Now(), ""); err != nil {
		t.Fatalf("cutoff before created_at: %v", err)
	}
	// A cutoff in the token's own second revokes it.
	setCutoffToCreatedAt(t, conn, uid, id, 0)
	cred, err := Verify(ctx, repo, plain, time.Now(), "")
	wantInvalid(t, cred, err)
}
