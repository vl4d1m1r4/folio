package agentauth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"

	"folio/internal/db"
	"folio/internal/middleware"
	"folio/internal/models"
)

const (
	exIssuer   = "https://ex.test"
	exResource = "https://ex.test/mcp"
	exRedirect = "https://client.example/cb"
	exVerifier = "verifier-0123456789-0123456789-0123456789-abcdef"
)

type oauthEnv struct {
	t    *testing.T
	conn *sql.DB
	repo *models.Repository
	srv  *OAuthServer
	e    *echo.Echo
	uid  int64
	now  time.Time
}

// newOAuthEnv serves the OAuth routes with SITE_URL=https://ex.test. The
// admin group signs every request in as "admin".
func newOAuthEnv(t *testing.T) *oauthEnv {
	t.Helper()
	t.Setenv("SITE_URL", exIssuer)
	conn, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	res, err := conn.Exec(`INSERT INTO admin_users (username, password_hash) VALUES ('admin', 'h')`)
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := res.LastInsertId()
	env := &oauthEnv{t: t, conn: conn, repo: models.NewRepository(conn), uid: uid, now: time.Now().UTC()}
	env.srv = &OAuthServer{
		Repo:     env.repo,
		Now:      func() time.Time { return env.now },
		SiteName: func(context.Context) string { return "Ex Site" },
	}
	env.e = echo.New()
	admin := env.e.Group("/api/v1/admin", func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			c.Set("user", &middleware.JWTClaims{Username: "admin"})
			return next(c)
		}
	})
	env.srv.Register(env.e, admin, func(next echo.HandlerFunc) echo.HandlerFunc { return next })
	return env
}

func (env *oauthEnv) do(method, target, contentType, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set(echo.HeaderContentType, contentType)
	}
	rec := httptest.NewRecorder()
	env.e.ServeHTTP(rec, req)
	return rec
}

func decodeJSON(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return m
}

func (env *oauthEnv) registerClient(uris ...string) string {
	env.t.Helper()
	b, _ := json.Marshal(map[string]any{"redirect_uris": uris, "client_name": "Test agent"})
	rec := env.do(http.MethodPost, "/oauth/register", "application/json", string(b))
	if rec.Code != http.StatusCreated {
		env.t.Fatalf("register = %d %s", rec.Code, rec.Body)
	}
	return decodeJSON(env.t, rec)["client_id"].(string)
}

func challengeOf(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func authQuery(clientID string, mod func(url.Values)) url.Values {
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {exRedirect},
		"state":                 {"st4te"},
		"code_challenge":        {challengeOf(exVerifier)},
		"code_challenge_method": {"S256"},
		"scope":                 {"content design"},
		"resource":              {exResource},
	}
	if mod != nil {
		mod(q)
	}
	return q
}

// decide posts the consent decision and returns the response.
func (env *oauthEnv) decide(clientID string, approve bool, scopes []string, mod func(map[string]any)) *httptest.ResponseRecorder {
	env.t.Helper()
	body := map[string]any{
		"client_id": clientID, "redirect_uri": exRedirect, "state": "st4te",
		"code_challenge": challengeOf(exVerifier), "code_challenge_method": "S256",
		"scope": "content design", "resource": exResource, "approve": approve, "scopes": scopes,
	}
	if mod != nil {
		mod(body)
	}
	b, _ := json.Marshal(body)
	return env.do(http.MethodPost, "/api/v1/admin/oauth/authorize", "application/json", string(b))
}

// approveCode approves with scopes and returns the code from the redirect.
func (env *oauthEnv) approveCode(clientID string, scopes ...string) string {
	env.t.Helper()
	rec := env.decide(clientID, true, scopes, nil)
	if rec.Code != http.StatusOK {
		env.t.Fatalf("approve = %d %s", rec.Code, rec.Body)
	}
	u, err := url.Parse(decodeJSON(env.t, rec)["redirect_to"].(string))
	if err != nil {
		env.t.Fatal(err)
	}
	q := u.Query()
	if q.Get("state") != "st4te" || q.Get("iss") != exIssuer || q.Get("code") == "" {
		env.t.Fatalf("redirect_to = %s", u)
	}
	if u.Scheme+"://"+u.Host+u.Path != exRedirect {
		env.t.Fatalf("redirect_to base = %s", u)
	}
	return q.Get("code")
}

func (env *oauthEnv) token(form url.Values) (*httptest.ResponseRecorder, map[string]any) {
	env.t.Helper()
	rec := env.do(http.MethodPost, "/oauth/token", "application/x-www-form-urlencoded", form.Encode())
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		env.t.Fatalf("Cache-Control = %q", cc)
	}
	return rec, decodeJSON(env.t, rec)
}

func codeForm(clientID, code string) url.Values {
	return url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {exRedirect},
		"client_id": {clientID}, "code_verifier": {exVerifier}, "resource": {exResource},
	}
}

func refreshForm(clientID, refresh string) url.Values {
	return url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {clientID}}
}

// connect runs the whole flow and returns the token response.
func (env *oauthEnv) connect(scopes ...string) (clientID string, tok map[string]any) {
	env.t.Helper()
	clientID = env.registerClient(exRedirect)
	code := env.approveCode(clientID, scopes...)
	rec, body := env.token(codeForm(clientID, code))
	if rec.Code != http.StatusOK {
		env.t.Fatalf("token = %d %s", rec.Code, rec.Body)
	}
	return clientID, body
}

func wantOAuthError(t *testing.T, rec *httptest.ResponseRecorder, body map[string]any, status int, code string) {
	t.Helper()
	if rec.Code != status || body["error"] != code {
		t.Fatalf("got %d %v; want %d %s", rec.Code, body, status, code)
	}
}

func (env *oauthEnv) verify(access string) error {
	_, err := Verify(context.Background(), env.repo, access, env.now, exResource)
	return err
}

// ── Tests ─────────────────────────────────────────────────────────────────────

func TestMetadataEndpoints(t *testing.T) {
	env := newOAuthEnv(t)
	for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		rec := env.do(http.MethodGet, path, "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d", path, rec.Code)
		}
		m := decodeJSON(t, rec)
		if m["resource"] != exResource || m["resource_name"] != "Ex Site" {
			t.Fatalf("%s = %v", path, m)
		}
		if as := m["authorization_servers"].([]any); len(as) != 1 || as[0] != exIssuer {
			t.Fatalf("authorization_servers = %v", as)
		}
		if sc := m["scopes_supported"].([]any); len(sc) != 6 || sc[0] != "content" || sc[5] != "booking" {
			t.Fatalf("scopes = %v", sc)
		}
		if bm := m["bearer_methods_supported"].([]any); len(bm) != 1 || bm[0] != "header" {
			t.Fatalf("bearer methods = %v", bm)
		}
	}

	rec := env.do(http.MethodGet, "/.well-known/oauth-authorization-server", "", "")
	m := decodeJSON(t, rec)
	want := map[string]any{
		"issuer":                 exIssuer,
		"authorization_endpoint": exIssuer + "/oauth/authorize",
		"token_endpoint":         exIssuer + "/oauth/token",
		"registration_endpoint":  exIssuer + "/oauth/register",
		"authorization_response_iss_parameter_supported": true,
	}
	for k, v := range want {
		if m[k] != v {
			t.Errorf("%s = %v; want %v", k, m[k], v)
		}
	}
	lists := map[string]string{
		"response_types_supported":              "code",
		"grant_types_supported":                 "authorization_code refresh_token",
		"token_endpoint_auth_methods_supported": "none",
		"code_challenge_methods_supported":      "S256",
		"scopes_supported":                      "content design settings code catalog booking",
	}
	for k, v := range lists {
		var got []string
		for _, x := range m[k].([]any) {
			got = append(got, x.(string))
		}
		if strings.Join(got, " ") != v {
			t.Errorf("%s = %v; want %s", k, got, v)
		}
	}
	// An empty jwks_uri is not a URL; strict clients reject it.
	if _, ok := m["jwks_uri"]; ok {
		t.Errorf("jwks_uri present: %v", m["jwks_uri"])
	}
}

func TestMetadataPlaceholder503(t *testing.T) {
	env := newOAuthEnv(t)
	t.Setenv("SITE_URL", "")
	for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp", "/.well-known/oauth-authorization-server"} {
		for _, stored := range []string{"", "https://YourBlog.com/"} {
			env.repo.SetSetting(context.Background(), "site", `{"url":"`+stored+`"}`)
			rec := env.do(http.MethodGet, path, "", "")
			m := decodeJSON(t, rec)
			if rec.Code != http.StatusServiceUnavailable || m["error"] != "site_url_not_configured" ||
				m["error_description"] != "Set SITE_URL or the site URL in Settings → General" {
				t.Fatalf("%s (stored %q) = %d %v", path, stored, rec.Code, m)
			}
		}
	}
	// The stored URL is used when SITE_URL is unset.
	env.repo.SetSetting(context.Background(), "site", `{"url":"https://stored.example/"}`)
	m := decodeJSON(t, env.do(http.MethodGet, "/.well-known/oauth-authorization-server", "", ""))
	if m["issuer"] != "https://stored.example" {
		t.Fatalf("issuer = %v", m["issuer"])
	}
}

func TestDCRRedirectValidation(t *testing.T) {
	env := newOAuthEnv(t)
	cases := []struct {
		uri string
		ok  bool
	}{
		{"https://claude.ai/api/mcp/auth_callback", true},
		{"http://127.0.0.1:3333/cb", true},
		{"http://localhost:9/cb", true},
		{"https://a.example/cb?x=1", true},
		{"http://example.com/cb", false},
		{"javascript:x", false},
		{"http://localhost/cb", false},
		{"http://127.0.0.1:0/cb", false},
		{"http://127.0.0.1:99999/cb", false},
		{"http://localhost.evil.com:80/cb", false},
		{"https://a.example/cb#frag", false},
		{"https://user@a.example/cb", false},
		{"https:///cb", false},
		{"/relative/cb", false},
		{"ftp://a.example/cb", false},
		{"", false},
	}
	for _, tc := range cases {
		b, _ := json.Marshal(map[string]any{"redirect_uris": []string{tc.uri}})
		rec := env.do(http.MethodPost, "/oauth/register", "application/json", string(b))
		m := decodeJSON(t, rec)
		if tc.ok {
			if rec.Code != http.StatusCreated {
				t.Errorf("%q = %d %v", tc.uri, rec.Code, m)
				continue
			}
			id, _ := m["client_id"].(string)
			if len(id) != 19 || !strings.HasPrefix(id, "fc_") || strings.Trim(id[3:], "0123456789abcdef") != "" {
				t.Errorf("client_id = %q", id)
			}
			if m["token_endpoint_auth_method"] != "none" || m["client_name"] != "Unnamed agent" {
				t.Errorf("response = %v", m)
			}
			if uris := m["redirect_uris"].([]any); len(uris) != 1 || uris[0] != tc.uri {
				t.Errorf("redirect_uris = %v", uris)
			}
			c, _ := env.repo.GetOAuthClient(context.Background(), id)
			if c == nil || c.RedirectURIs[0] != tc.uri {
				t.Errorf("stored = %+v", c)
			}
		} else if rec.Code != http.StatusBadRequest || m["error"] != "invalid_redirect_uri" {
			t.Errorf("%q = %d %v; want 400 invalid_redirect_uri", tc.uri, rec.Code, m)
		}
	}

	eleven := make([]string, 11)
	for i := range eleven {
		eleven[i] = "https://a.example/cb"
	}
	for name, body := range map[string]any{
		"no uris":     map[string]any{"client_name": "x"},
		"empty uris":  map[string]any{"redirect_uris": []string{}},
		"eleven uris": map[string]any{"redirect_uris": eleven},
	} {
		b, _ := json.Marshal(body)
		rec := env.do(http.MethodPost, "/oauth/register", "application/json", string(b))
		if m := decodeJSON(t, rec); rec.Code != http.StatusBadRequest || m["error"] != "invalid_redirect_uri" {
			t.Errorf("%s = %d %v", name, rec.Code, m)
		}
	}
	for name, body := range map[string]string{
		"long name": `{"redirect_uris":["https://a.example/cb"],"client_name":"` + strings.Repeat("é", 201) + `"}`,
		"bad json":  `{"redirect_uris":`,
		"bad type":  `{"redirect_uris":"https://a.example/cb"}`,
	} {
		rec := env.do(http.MethodPost, "/oauth/register", "application/json", body)
		if m := decodeJSON(t, rec); rec.Code != http.StatusBadRequest || m["error"] != "invalid_client_metadata" {
			t.Errorf("%s = %d %v", name, rec.Code, m)
		}
	}
	// 200 characters (not bytes) is fine; public clients only.
	rec := env.do(http.MethodPost, "/oauth/register", "application/json",
		`{"redirect_uris":["https://a.example/cb"],"client_name":"`+strings.Repeat("é", 200)+`","token_endpoint_auth_method":"client_secret_basic"}`)
	if m := decodeJSON(t, rec); rec.Code != http.StatusCreated || m["token_endpoint_auth_method"] != "none" || m["client_secret"] != nil {
		t.Fatalf("200-char name = %d %v", rec.Code, m)
	}
}

func TestDCRCapPurgesThenRefuses(t *testing.T) {
	env := newOAuthEnv(t)
	ctx := context.Background()
	for i := 0; i < 100; i++ {
		env.registerClient(exRedirect)
	}
	// Five old never-authorized clients, and one old authorized one.
	rows, _ := env.conn.Query(`SELECT client_id FROM oauth_clients ORDER BY rowid LIMIT 6`)
	var ids []string
	for rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	old := env.now.Add(-25 * time.Hour).Format("2006-01-02 15:04:05")
	for _, id := range ids {
		env.conn.Exec(`UPDATE oauth_clients SET created_at = ? WHERE client_id = ?`, old, id)
	}
	env.repo.MarkClientAuthorized(ctx, ids[5], env.now)

	// Full: the five purgeable clients make room.
	for i := 0; i < 5; i++ {
		env.registerClient(exRedirect)
	}
	if n, _ := env.repo.CountOAuthClients(ctx); n != 100 {
		t.Fatalf("count = %d", n)
	}
	if c, _ := env.repo.GetOAuthClient(ctx, ids[0]); c != nil {
		t.Fatal("old unauthorized client not purged")
	}
	if c, _ := env.repo.GetOAuthClient(ctx, ids[5]); c == nil {
		t.Fatal("authorized client purged")
	}
	rec := env.do(http.MethodPost, "/oauth/register", "application/json", `{"redirect_uris":["https://a.example/cb"]}`)
	if m := decodeJSON(t, rec); rec.Code != http.StatusServiceUnavailable || m["error"] != "temporarily_unavailable" {
		t.Fatalf("over cap = %d %v", rec.Code, m)
	}
}

func TestAuthorizeUnknownRedirectNoRedirect(t *testing.T) {
	env := newOAuthEnv(t)
	id := env.registerClient(exRedirect)
	for name, q := range map[string]url.Values{
		"unknown client":     authQuery("fc_0000000000000000", nil),
		"missing client":     authQuery(id, func(q url.Values) { q.Del("client_id") }),
		"other redirect":     authQuery(id, func(q url.Values) { q.Set("redirect_uri", "https://evil.example/cb") }),
		"prefix redirect":    authQuery(id, func(q url.Values) { q.Set("redirect_uri", exRedirect+"/x") }),
		"missing redirect":   authQuery(id, func(q url.Values) { q.Del("redirect_uri") }),
		"duplicate redirect": authQuery(id, func(q url.Values) { q.Add("redirect_uri", "https://evil.example/cb") }),
		// A bad request from an invalid client must not redirect either.
		"unknown client, bad scope": authQuery("nope", func(q url.Values) { q.Set("scope", "root") }),
	} {
		rec := env.do(http.MethodGet, "/oauth/authorize?"+q.Encode(), "", "")
		if rec.Code != http.StatusBadRequest || rec.Header().Get("Location") != "" {
			t.Errorf("%s = %d Location=%q", name, rec.Code, rec.Header().Get("Location"))
		}
		if ct := rec.Header().Get(echo.HeaderContentType); !strings.HasPrefix(ct, "text/plain") {
			t.Errorf("%s content type = %q", name, ct)
		}
		// The admin API refuses the same request with JSON and no redirect_to.
		rec = env.do(http.MethodGet, "/api/v1/admin/oauth/authorize-info?"+q.Encode(), "", "")
		if m := decodeJSON(t, rec); rec.Code != http.StatusBadRequest || m["redirect_to"] != nil || m["error"] == nil {
			t.Errorf("%s info = %d %v", name, rec.Code, m)
		}
	}
	rec := env.decide(id, false, nil, func(b map[string]any) { b["redirect_uri"] = "https://evil.example/cb" })
	if m := decodeJSON(t, rec); rec.Code != http.StatusBadRequest || m["redirect_to"] != nil {
		t.Fatalf("deny with bad redirect = %d %v", rec.Code, m)
	}
}

func errorRedirect(t *testing.T, rec *httptest.ResponseRecorder) url.Values {
	t.Helper()
	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d %s", rec.Code, rec.Body)
	}
	u, err := url.Parse(rec.Header().Get("Location"))
	if err != nil || u.Scheme+"://"+u.Host+u.Path != exRedirect {
		t.Fatalf("Location = %q", rec.Header().Get("Location"))
	}
	q := u.Query()
	if q.Get("state") != "st4te" || q.Get("iss") != exIssuer || q.Get("code") != "" {
		t.Fatalf("redirect query = %v", q)
	}
	return q
}

func TestAuthorizeRequiresS256(t *testing.T) {
	env := newOAuthEnv(t)
	id := env.registerClient(exRedirect)
	for name, tc := range map[string]struct {
		mod  func(url.Values)
		want string
	}{
		"plain method":      {func(q url.Values) { q.Set("code_challenge_method", "plain") }, "invalid_request"},
		"missing method":    {func(q url.Values) { q.Del("code_challenge_method") }, "invalid_request"},
		"missing challenge": {func(q url.Values) { q.Del("code_challenge") }, "invalid_request"},
		"short challenge":   {func(q url.Values) { q.Set("code_challenge", "abc") }, "invalid_request"},
		"response type":     {func(q url.Values) { q.Set("response_type", "token") }, "unsupported_response_type"},
		"unknown scope":     {func(q url.Values) { q.Set("scope", "content root") }, "invalid_scope"},
		"other resource":    {func(q url.Values) { q.Set("resource", "https://other.test/mcp") }, "invalid_target"},
		"resource slash":    {func(q url.Values) { q.Set("resource", exResource+"/") }, "invalid_target"},
		"duplicate scope":   {func(q url.Values) { q.Add("scope", "code") }, "invalid_request"},
	} {
		rec := env.do(http.MethodGet, "/oauth/authorize?"+authQuery(id, tc.mod).Encode(), "", "")
		if got := errorRedirect(t, rec).Get("error"); got != tc.want {
			t.Errorf("%s: error = %q; want %q", name, got, tc.want)
		}
		rec = env.do(http.MethodGet, "/api/v1/admin/oauth/authorize-info?"+authQuery(id, tc.mod).Encode(), "", "")
		m := decodeJSON(t, rec)
		if rec.Code != http.StatusBadRequest || m["error"] != tc.want || !strings.HasPrefix(m["redirect_to"].(string), exRedirect+"?") {
			t.Errorf("%s info = %d %v", name, rec.Code, m)
		}
	}
}

func TestAuthorizeRedirectsToAdmin(t *testing.T) {
	env := newOAuthEnv(t)
	id := env.registerClient(exRedirect)
	for name, q := range map[string]url.Values{
		"full":        authQuery(id, nil),
		"no resource": authQuery(id, func(q url.Values) { q.Del("resource") }),
		"no state":    authQuery(id, func(q url.Values) { q.Del("state") }),
	} {
		raw := q.Encode()
		rec := env.do(http.MethodGet, "/oauth/authorize?"+raw, "", "")
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/admin/oauth/authorize?"+raw {
			t.Fatalf("%s = %d %q", name, rec.Code, rec.Header().Get("Location"))
		}
	}

	rec := env.do(http.MethodGet, "/api/v1/admin/oauth/authorize-info?"+authQuery(id, nil).Encode(), "", "")
	m := decodeJSON(t, rec)
	if rec.Code != http.StatusOK || m["client_name"] != "Test agent" || m["redirect_host"] != "client.example" {
		t.Fatalf("info = %d %v", rec.Code, m)
	}
	if sc := m["requested_scopes"].([]any); len(sc) != 2 || sc[0] != "content" || sc[1] != "design" {
		t.Fatalf("requested_scopes = %v", sc)
	}
	// No scope requests every scope; offline_access is ignored.
	for _, scope := range []string{"", "offline_access"} {
		q := authQuery(id, func(q url.Values) { q.Set("scope", scope) })
		m = decodeJSON(t, env.do(http.MethodGet, "/api/v1/admin/oauth/authorize-info?"+q.Encode(), "", ""))
		if sc, _ := m["requested_scopes"].([]any); len(sc) != 6 {
			t.Fatalf("scope %q: requested_scopes = %v", scope, m)
		}
	}

	// Deny.
	rec = env.decide(id, false, nil, nil)
	u, _ := url.Parse(decodeJSON(t, rec)["redirect_to"].(string))
	if rec.Code != http.StatusOK || u.Query().Get("error") != "access_denied" || u.Query().Get("state") != "st4te" || u.Query().Get("iss") != exIssuer {
		t.Fatalf("deny = %d %s", rec.Code, u)
	}
	if c, _ := env.repo.GetOAuthClient(context.Background(), id); c.FirstAuthorizedAt != nil {
		t.Fatal("deny marked the client authorized")
	}
	env.approveCode(id, "content")
	if c, _ := env.repo.GetOAuthClient(context.Background(), id); c.FirstAuthorizedAt == nil {
		t.Fatal("approve did not mark the client authorized")
	}
}

func TestApproveNarrowsScopes(t *testing.T) {
	env := newOAuthEnv(t)
	_, tok := env.connect("design")
	if tok["scope"] != "design" || tok["token_type"] != "Bearer" || tok["expires_in"] != float64(3600) {
		t.Fatalf("token = %v", tok)
	}
	access, refresh := tok["access_token"].(string), tok["refresh_token"].(string)
	if !strings.HasPrefix(access, AccessPrefix) || !strings.HasPrefix(refresh, RefreshPrefix) {
		t.Fatalf("token formats: %q %q", access, refresh)
	}
	cred, err := Verify(context.Background(), env.repo, access, env.now, exResource)
	if err != nil || cred.Scopes.String() != "design" || cred.UserID != env.uid || cred.GrantID == 0 {
		t.Fatalf("verify = %+v, %v", cred, err)
	}
	grants, _ := env.repo.ListGrants(context.Background())
	if len(grants) != 1 || grants[0].Scopes != "design" || grants[0].Resource != exResource || grants[0].ClientName != "Test agent" {
		t.Fatalf("grants = %+v", grants)
	}
}

func TestApproveRejectsWiderScopes(t *testing.T) {
	env := newOAuthEnv(t)
	id := env.registerClient(exRedirect)
	for name, scopes := range map[string][]string{
		"wider":   {"content", "code"},
		"all":     {"all"},
		"empty":   {},
		"unknown": {"root"},
	} {
		rec := env.decide(id, true, scopes, nil)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s = %d %s", name, rec.Code, rec.Body)
		}
	}
	if n, _ := countRows(env.conn, "oauth_codes"); n != 0 {
		t.Fatalf("codes stored: %d", n)
	}
}

func countRows(conn *sql.DB, table string) (int, error) {
	var n int
	err := conn.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n)
	return n, err
}

func TestTokenPKCEMismatch(t *testing.T) {
	env := newOAuthEnv(t)
	id := env.registerClient(exRedirect)
	code := env.approveCode(id, "content")
	form := codeForm(id, code)
	form.Set("code_verifier", "wrong-verifier-0123456789-0123456789-0123456789")
	rec, body := env.token(form)
	wantOAuthError(t, rec, body, http.StatusBadRequest, "invalid_grant")
	// The code was spent on the failed attempt.
	rec, body = env.token(codeForm(id, code))
	wantOAuthError(t, rec, body, http.StatusBadRequest, "invalid_grant")

	for _, mod := range map[string]func(url.Values){
		"other client":   func(f url.Values) { f.Set("client_id", env.registerClient(exRedirect)) },
		"other redirect": func(f url.Values) { f.Set("redirect_uri", "https://client.example/other") },
	} {
		f := codeForm(id, env.approveCode(id, "content"))
		mod(f)
		rec, body := env.token(f)
		wantOAuthError(t, rec, body, http.StatusBadRequest, "invalid_grant")
	}
	for _, field := range []string{"code", "redirect_uri", "client_id", "code_verifier"} {
		f := codeForm(id, env.approveCode(id, "content"))
		f.Del(field)
		rec, body := env.token(f)
		wantOAuthError(t, rec, body, http.StatusBadRequest, "invalid_request")
	}
	rec, body = env.token(url.Values{"grant_type": {"password"}})
	wantOAuthError(t, rec, body, http.StatusBadRequest, "unsupported_grant_type")
	if n, _ := countRows(env.conn, "agent_tokens"); n != 0 {
		t.Fatalf("tokens issued: %d", n)
	}
}

func TestCodeSingleUse(t *testing.T) {
	env := newOAuthEnv(t)
	id := env.registerClient(exRedirect)
	code := env.approveCode(id, "content")
	rec, tok := env.token(codeForm(id, code))
	if rec.Code != http.StatusOK {
		t.Fatalf("first = %d %v", rec.Code, tok)
	}
	if err := env.verify(tok["access_token"].(string)); err != nil {
		t.Fatalf("access token: %v", err)
	}
	rec, body := env.token(codeForm(id, code))
	wantOAuthError(t, rec, body, http.StatusBadRequest, "invalid_grant")
	// Reuse revoked everything issued from the code (OAuth 2.1 §4.1.2).
	if err := env.verify(tok["access_token"].(string)); err == nil {
		t.Fatal("access token still valid after code reuse")
	}
	rec, body = env.token(refreshForm(id, tok["refresh_token"].(string)))
	wantOAuthError(t, rec, body, http.StatusBadRequest, "invalid_grant")

	// An expired code.
	code = env.approveCode(id, "content")
	env.now = env.now.Add(5*time.Minute + time.Second)
	rec, body = env.token(codeForm(id, code))
	wantOAuthError(t, rec, body, http.StatusBadRequest, "invalid_grant")
}

func TestTokenResourceMismatch(t *testing.T) {
	env := newOAuthEnv(t)
	id := env.registerClient(exRedirect)
	f := codeForm(id, env.approveCode(id, "content"))
	f.Set("resource", "https://other.test/mcp")
	rec, body := env.token(f)
	wantOAuthError(t, rec, body, http.StatusBadRequest, "invalid_target")
	// Without resource the code's own is used.
	f = codeForm(id, env.approveCode(id, "content"))
	f.Del("resource")
	rec, body = env.token(f)
	if rec.Code != http.StatusOK || env.verify(body["access_token"].(string)) != nil {
		t.Fatalf("no resource = %d %v", rec.Code, body)
	}
	// A refresh for another resource.
	rf := refreshForm(id, body["refresh_token"].(string))
	rf.Set("resource", "https://other.test/mcp")
	rec, body = env.token(rf)
	wantOAuthError(t, rec, body, http.StatusBadRequest, "invalid_target")
}

func TestRefreshRotation(t *testing.T) {
	env := newOAuthEnv(t)
	id, tok := env.connect("content", "design")
	env.now = env.now.Add(2 * time.Hour)
	if err := env.verify(tok["access_token"].(string)); err == nil {
		t.Fatal("access token valid after 2 h")
	}
	rec, next := env.token(refreshForm(id, tok["refresh_token"].(string)))
	if rec.Code != http.StatusOK || next["scope"] != "content design" || next["expires_in"] != float64(3600) || next["token_type"] != "Bearer" {
		t.Fatalf("refresh = %d %v", rec.Code, next)
	}
	if next["refresh_token"] == tok["refresh_token"] || next["access_token"] == tok["access_token"] {
		t.Fatal("tokens not rotated")
	}
	if err := env.verify(next["access_token"].(string)); err != nil {
		t.Fatalf("new access token: %v", err)
	}
	old, _ := env.repo.GetAgentTokenByHash(context.Background(), HashToken(tok["refresh_token"].(string)))
	if old.RotatedAt == nil {
		t.Fatal("old refresh token not marked rotated")
	}
	// Narrowing on refresh applies to the access token only.
	rf := refreshForm(id, next["refresh_token"].(string))
	rf.Set("scope", "design")
	rec, narrowed := env.token(rf)
	if rec.Code != http.StatusOK || narrowed["scope"] != "design" {
		t.Fatalf("narrowed = %d %v", rec.Code, narrowed)
	}
	rf = refreshForm(id, narrowed["refresh_token"].(string))
	rf.Set("scope", "code")
	rec, body := env.token(rf)
	wantOAuthError(t, rec, body, http.StatusBadRequest, "invalid_scope")

	// Another client can't use the refresh token.
	other := env.registerClient(exRedirect)
	rec, body = env.token(refreshForm(other, narrowed["refresh_token"].(string)))
	wantOAuthError(t, rec, body, http.StatusBadRequest, "invalid_grant")
	// Nor is an access token a refresh token.
	rec, body = env.token(refreshForm(id, narrowed["access_token"].(string)))
	wantOAuthError(t, rec, body, http.StatusBadRequest, "invalid_grant")
	rec, body = env.token(refreshForm(id, narrowed["refresh_token"].(string)))
	if rec.Code != http.StatusOK || body["scope"] != "content design" {
		t.Fatalf("still usable by its client = %d %v", rec.Code, body)
	}
	// Expired after 90 days.
	env.now = env.now.Add(90*24*time.Hour + time.Second)
	rec, body = env.token(refreshForm(id, body["refresh_token"].(string)))
	wantOAuthError(t, rec, body, http.StatusBadRequest, "invalid_grant")
}

func TestRefreshReuseRevokesGrant(t *testing.T) {
	env := newOAuthEnv(t)
	id, tok := env.connect("content")
	rec, next := env.token(refreshForm(id, tok["refresh_token"].(string)))
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh = %d %v", rec.Code, next)
	}
	rec, body := env.token(refreshForm(id, tok["refresh_token"].(string)))
	wantOAuthError(t, rec, body, http.StatusBadRequest, "invalid_grant")
	if err := env.verify(next["access_token"].(string)); err == nil {
		t.Fatal("new access token valid after refresh reuse")
	}
	rec, body = env.token(refreshForm(id, next["refresh_token"].(string)))
	wantOAuthError(t, rec, body, http.StatusBadRequest, "invalid_grant")
	if grants, _ := env.repo.ListGrants(context.Background()); len(grants) != 0 {
		t.Fatalf("grant not revoked: %+v", grants)
	}
}

func TestRefreshAfterPasswordChange(t *testing.T) {
	env := newOAuthEnv(t)
	id, tok := env.connect("content")
	if err := env.repo.UpdateAdminPassword(context.Background(), env.uid, "h2", time.Now()); err != nil {
		t.Fatal(err)
	}
	rec, body := env.token(refreshForm(id, tok["refresh_token"].(string)))
	wantOAuthError(t, rec, body, http.StatusBadRequest, "invalid_grant")
	if err := env.verify(tok["access_token"].(string)); err == nil {
		t.Fatal("access token valid after password change")
	}

	// A code approved before the change can't be exchanged after it.
	code := env.approveCode(id, "content")
	env.repo.UpdateAdminPassword(context.Background(), env.uid, "h3", time.Now().Add(time.Second))
	rec, body = env.token(codeForm(id, code))
	wantOAuthError(t, rec, body, http.StatusBadRequest, "invalid_grant")
}

func TestAccessTokenExpiresAfterHour(t *testing.T) {
	env := newOAuthEnv(t)
	_, tok := env.connect("content")
	access := tok["access_token"].(string)
	start := env.now
	env.now = start.Add(59 * time.Minute)
	if err := env.verify(access); err != nil {
		t.Fatalf("at 59 min: %v", err)
	}
	env.now = start.Add(time.Hour)
	if err := env.verify(access); err == nil {
		t.Fatal("valid at 60 min")
	}
	rt, _ := env.repo.GetAgentTokenByHash(context.Background(), HashToken(tok["refresh_token"].(string)))
	if d := rt.ExpiresAt.Sub(start); d < 90*24*time.Hour-time.Second || d > 90*24*time.Hour {
		t.Fatalf("refresh lifetime = %v", d)
	}
}

func TestPurgeUnauthorizedClients(t *testing.T) {
	env := newOAuthEnv(t)
	ctx := context.Background()
	oldID, freshID, authID := env.registerClient(exRedirect), env.registerClient(exRedirect), env.registerClient(exRedirect)
	old := env.now.Add(-24*time.Hour - time.Minute).Format("2006-01-02 15:04:05")
	env.conn.Exec(`UPDATE oauth_clients SET created_at = ? WHERE client_id IN (?, ?)`, old, oldID, authID)
	env.repo.MarkClientAuthorized(ctx, authID, env.now)
	if err := env.srv.PurgeUnauthorizedClients(ctx); err != nil {
		t.Fatal(err)
	}
	if c, _ := env.repo.GetOAuthClient(ctx, oldID); c != nil {
		t.Error("old unauthorized client kept")
	}
	if c, _ := env.repo.GetOAuthClient(ctx, freshID); c == nil {
		t.Error("fresh client purged")
	}
	if c, _ := env.repo.GetOAuthClient(ctx, authID); c == nil {
		t.Error("authorized client purged")
	}
}

func TestOAuthEndpointsNeedSiteURL(t *testing.T) {
	env := newOAuthEnv(t)
	id := env.registerClient(exRedirect)
	t.Setenv("SITE_URL", "")
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"register":  env.do(http.MethodPost, "/oauth/register", "application/json", `{"redirect_uris":["https://a.example/cb"]}`),
		"authorize": env.do(http.MethodGet, "/oauth/authorize?"+authQuery(id, nil).Encode(), "", ""),
		"info":      env.do(http.MethodGet, "/api/v1/admin/oauth/authorize-info?"+authQuery(id, nil).Encode(), "", ""),
		"decide":    env.decide(id, true, []string{"content"}, nil),
		"token":     env.do(http.MethodPost, "/oauth/token", "application/x-www-form-urlencoded", codeForm(id, "x").Encode()),
	} {
		if m := decodeJSON(t, rec); rec.Code != http.StatusServiceUnavailable || m["error"] != "site_url_not_configured" {
			t.Errorf("%s = %d %v", name, rec.Code, m)
		}
	}
}

// I3: /oauth/token is unauthenticated, so it is rate-limited per IP; the
// 429 has the OAuth error shape.
func TestTokenEndpointRateLimited(t *testing.T) {
	env := newOAuthEnv(t)
	form := codeForm("nobody", "junk").Encode()
	for i := 0; i < tokenRequestsPerMinute; i++ {
		rec := env.do(http.MethodPost, "/oauth/token", "application/x-www-form-urlencoded", form)
		if rec.Code != http.StatusBadRequest || decodeJSON(t, rec)["error"] != "invalid_grant" {
			t.Fatalf("request %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	rec := env.do(http.MethodPost, "/oauth/token", "application/x-www-form-urlencoded", form)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("over the limit: %d %v", rec.Code, rec.Header())
	}
	if m := decodeJSON(t, rec); m["error"] != "temporarily_unavailable" || m["error_description"] == "" {
		t.Fatalf("body %v", m)
	}
}
