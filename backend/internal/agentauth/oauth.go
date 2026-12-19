package agentauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/labstack/echo/v4"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"folio/internal/actor"
	"folio/internal/middleware"
	"folio/internal/models"
	"folio/internal/siteurl"
)

// OAuth lifetimes and limits (plan Global Constraints).
const (
	accessTokenTTL  = time.Hour
	refreshTokenTTL = 90 * 24 * time.Hour
	codeTTL         = 5 * time.Minute

	maxOAuthClients       = 100
	unauthorizedClientTTL = 24 * time.Hour
	maxRedirectURIs       = 10
	maxRedirectURILen     = 2000
	maxClientNameLen      = 200
	defaultClientName     = "Unnamed agent"
	maxRegistrationBody   = 64 << 10
)

// OAuthServer is Folio's OAuth 2.1 authorization server for agents (spec
// §2): metadata, dynamic client registration, the authorization endpoint
// (which hands the consent screen to the admin SPA), the consent decision
// API and the token endpoint. Public clients only, PKCE S256 only.
//
// Every URL it hands out derives from the canonical site URL
// (siteurl.Resolve), never from the request's Host; while that is not
// configured every endpoint answers 503 site_url_not_configured.
type OAuthServer struct {
	Repo *models.Repository
	// Now defaults to time.Now.
	Now func() time.Time
	// SiteName is the protected resource's display name; nil gives "Folio".
	SiteName func(ctx context.Context) string
}

func (s *OAuthServer) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// tokenRequestsPerMinute limits /oauth/token per client IP: the endpoint is
// unauthenticated and a code exchange takes the database write lock.
const tokenRequestsPerMinute = 60

// Register mounts the OAuth routes. The public ones go on e; authorize-info
// and the consent decision go on admin, the cookie-authenticated, SameOrigin
// /api/v1/admin group. dcrLimit rate-limits client registration; the token
// endpoint has its own per-IP limit.
func (s *OAuthServer) Register(e *echo.Echo, admin *echo.Group, dcrLimit echo.MiddlewareFunc) {
	e.GET("/.well-known/oauth-protected-resource", s.protectedResourceMetadata)
	e.GET("/.well-known/oauth-protected-resource/mcp", s.protectedResourceMetadata)
	e.GET("/.well-known/oauth-authorization-server", s.authServerMetadata)
	var dcrMW []echo.MiddlewareFunc
	if dcrLimit != nil {
		dcrMW = append(dcrMW, dcrLimit)
	}
	e.POST("/oauth/register", s.registerClient, dcrMW...)
	e.GET("/oauth/authorize", s.authorize)
	e.POST("/oauth/token", s.token, middleware.RateLimitWith(tokenRequestsPerMinute, func(c echo.Context) error {
		c.Response().Header().Set("Cache-Control", "no-store")
		return oauthJSONError(c, http.StatusTooManyRequests, "temporarily_unavailable",
			"Too many token requests from this address; try again in a minute.")
	}))
	admin.GET("/oauth/authorize-info", s.authorizeInfo)
	admin.POST("/oauth/authorize", s.decide)
}

// PurgeUnauthorizedClients deletes clients registered more than 24 h ago
// that were never authorized. It is a scheduler hook.
func (s *OAuthServer) PurgeUnauthorizedClients(ctx context.Context) error {
	n, err := s.Repo.PurgeUnauthorizedClients(ctx, s.now().Add(-unauthorizedClientTTL))
	if err != nil {
		return fmt.Errorf("purge oauth clients: %w", err)
	}
	if n > 0 {
		log.Printf("[oauth] purged %d never-authorized clients", n)
	}
	return nil
}

// ── Helpers ───────────────────────────────────────────────────────────────────

// issuer returns the canonical URL, or writes the 503 and returns ok=false.
func (s *OAuthServer) issuer(c echo.Context) (string, bool) {
	u, _, ok := siteurl.Resolve(c.Request().Context(), s.Repo)
	if !ok {
		_ = c.JSON(http.StatusServiceUnavailable, map[string]string{
			"error":             "site_url_not_configured",
			"error_description": "Set SITE_URL or the site URL in Settings → General",
		})
		return "", false
	}
	return u, true
}

func resourceOf(issuer string) string { return issuer + "/mcp" }

func scopeNames() []string {
	out := make([]string, len(actor.AllScopes))
	for i, sc := range actor.AllScopes {
		out[i] = string(sc)
	}
	return out
}

func scopeList(set actor.ScopeSet) []string {
	out := []string{}
	for _, sc := range set.List() {
		out = append(out, string(sc))
	}
	return out
}

func oauthJSONError(c echo.Context, status int, code, desc string) error {
	return c.JSON(status, map[string]string{"error": code, "error_description": desc})
}

// randomBytes returns n bytes from crypto/rand.
func randomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("agentauth: crypto/rand: " + err.Error())
	}
	return b
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (s *OAuthServer) protectedResourceMetadata(c echo.Context) error {
	iss, ok := s.issuer(c)
	if !ok {
		return nil
	}
	name := "Folio"
	if s.SiteName != nil {
		if n := s.SiteName(c.Request().Context()); n != "" {
			name = n
		}
	}
	return c.JSON(http.StatusOK, oauthex.ProtectedResourceMetadata{
		Resource:               resourceOf(iss),
		AuthorizationServers:   []string{iss},
		ScopesSupported:        scopeNames(),
		BearerMethodsSupported: []string{"header"},
		ResourceName:           name,
	})
}

func (s *OAuthServer) authServerMetadata(c echo.Context) error {
	iss, ok := s.issuer(c)
	if !ok {
		return nil
	}
	meta := oauthex.AuthServerMeta{
		Issuer:                                     iss,
		AuthorizationEndpoint:                      iss + "/oauth/authorize",
		TokenEndpoint:                              iss + "/oauth/token",
		RegistrationEndpoint:                       iss + "/oauth/register",
		ResponseTypesSupported:                     []string{"code"},
		GrantTypesSupported:                        []string{"authorization_code", "refresh_token"},
		TokenEndpointAuthMethodsSupported:          []string{"none"},
		CodeChallengeMethodsSupported:              []string{"S256"},
		ScopesSupported:                            scopeNames(),
		AuthorizationResponseIssParameterSupported: true,
	}
	// AuthServerMeta always encodes jwks_uri; there is no JWKS here, and an
	// empty string is not a URL, which strict client validators reject.
	b, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	if m["jwks_uri"] == "" {
		delete(m, "jwks_uri")
	}
	return c.JSON(http.StatusOK, m)
}

// ── Dynamic client registration (RFC 7591) ────────────────────────────────────

// validRedirectURI allows https URLs with a host, and http only on loopback
// (127.0.0.1 or localhost) with an explicit port. No fragment, no userinfo.
func validRedirectURI(raw string) bool {
	if raw == "" || len(raw) > maxRedirectURILen || strings.ContainsAny(raw, "# \t\r\n") {
		return false
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || u.Fragment != "" {
		return false
	}
	switch u.Scheme {
	case "https":
		return u.Hostname() != ""
	case "http":
		if h := u.Hostname(); h != "127.0.0.1" && h != "localhost" {
			return false
		}
		port, err := strconv.Atoi(u.Port())
		return err == nil && port >= 1 && port <= 65535
	}
	return false
}

func (s *OAuthServer) registerClient(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	if _, ok := s.issuer(c); !ok {
		return nil
	}
	var meta oauthex.ClientRegistrationMetadata
	body, err := io.ReadAll(io.LimitReader(c.Request().Body, maxRegistrationBody+1))
	if err != nil || len(body) > maxRegistrationBody || json.Unmarshal(body, &meta) != nil {
		return oauthJSONError(c, http.StatusBadRequest, "invalid_client_metadata", "The body must be client metadata JSON (RFC 7591).")
	}
	if n := len(meta.RedirectURIs); n < 1 || n > maxRedirectURIs {
		return oauthJSONError(c, http.StatusBadRequest, "invalid_redirect_uri",
			fmt.Sprintf("Register 1 to %d redirect_uris.", maxRedirectURIs))
	}
	for _, u := range meta.RedirectURIs {
		if !validRedirectURI(u) {
			return oauthJSONError(c, http.StatusBadRequest, "invalid_redirect_uri",
				"Redirect URIs must be https, or http on 127.0.0.1 or localhost with a port, without a fragment.")
		}
	}
	name := strings.TrimSpace(meta.ClientName)
	if name == "" {
		name = defaultClientName
	}
	if utf8.RuneCountInString(name) > maxClientNameLen {
		return oauthJSONError(c, http.StatusBadRequest, "invalid_client_metadata",
			fmt.Sprintf("client_name is longer than %d characters.", maxClientNameLen))
	}

	ctx := c.Request().Context()
	client := models.OAuthClient{
		ClientID:     "fc_" + hex.EncodeToString(randomBytes(8)),
		ClientName:   name,
		RedirectURIs: meta.RedirectURIs,
	}
	created, err := s.Repo.CreateOAuthClientCapped(ctx, client, maxOAuthClients)
	if err == nil && !created {
		// Full: make room by purging stale never-authorized clients first.
		if err = s.PurgeUnauthorizedClients(ctx); err == nil {
			created, err = s.Repo.CreateOAuthClientCapped(ctx, client, maxOAuthClients)
		}
	}
	if err != nil {
		log.Printf("[oauth] register client: %v", err)
		return oauthJSONError(c, http.StatusInternalServerError, "server_error", "Could not register the client.")
	}
	if !created {
		return oauthJSONError(c, http.StatusServiceUnavailable, "temporarily_unavailable",
			"Too many registered clients. Try again later.")
	}
	// Folio decides the client's auth method and grants (RFC 7591 §3.2.1
	// lets the server replace requested values): public, code + refresh.
	return c.JSON(http.StatusCreated, &oauthex.ClientRegistrationResponse{
		ClientRegistrationMetadata: oauthex.ClientRegistrationMetadata{
			RedirectURIs:            client.RedirectURIs,
			TokenEndpointAuthMethod: "none",
			GrantTypes:              []string{"authorization_code", "refresh_token"},
			ResponseTypes:           []string{"code"},
			ClientName:              client.ClientName,
		},
		ClientID:         client.ClientID,
		ClientIDIssuedAt: s.now(),
	})
}

// ── Authorization request ─────────────────────────────────────────────────────

// authRequest is an authorization request, from the /oauth/authorize query
// or the consent decision body.
type authRequest struct {
	ClientID            string `json:"client_id"`
	RedirectURI         string `json:"redirect_uri"`
	ResponseType        string `json:"-"`
	State               string `json:"state"`
	CodeChallenge       string `json:"code_challenge"`
	CodeChallengeMethod string `json:"code_challenge_method"`
	Scope               string `json:"scope"`
	Resource            string `json:"resource"`
	// duplicate names a parameter sent more than once (query only).
	duplicate string
}

var authParams = []string{"client_id", "redirect_uri", "response_type", "state", "code_challenge", "code_challenge_method", "scope", "resource"}

func authRequestFromQuery(q url.Values) authRequest {
	r := authRequest{
		ClientID: q.Get("client_id"), RedirectURI: q.Get("redirect_uri"), ResponseType: q.Get("response_type"),
		State: q.Get("state"), CodeChallenge: q.Get("code_challenge"), CodeChallengeMethod: q.Get("code_challenge_method"),
		Scope: q.Get("scope"), Resource: q.Get("resource"),
	}
	for _, p := range authParams {
		if len(q[p]) > 1 {
			r.duplicate = p
			break
		}
	}
	return r
}

// authError is a rejected authorization request. When redirect is false the
// client or its redirect URI is not trusted, and the user must never be sent
// to it.
type authError struct {
	code, desc string
	redirect   bool
}

// challengeLen is the length of a base64url SHA-256 (RFC 7636 S256).
const challengeLen = 43

func isBase64URL(s string) bool {
	for _, r := range s {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// validate checks r against its registered client. It returns the client
// and the requested scopes, or an authError. An absent scope requests every
// scope; "offline_access" (a refresh token, which every grant gets) is
// ignored.
func (s *OAuthServer) validate(ctx context.Context, issuer string, r authRequest) (*models.OAuthClient, actor.ScopeSet, *authError, error) {
	if r.duplicate == "client_id" || r.duplicate == "redirect_uri" {
		return nil, 0, &authError{"invalid_request", r.duplicate + " was sent more than once.", false}, nil
	}
	var client *models.OAuthClient
	if r.ClientID != "" {
		var err error
		if client, err = s.Repo.GetOAuthClient(ctx, r.ClientID); err != nil {
			return nil, 0, nil, err
		}
	}
	if client == nil {
		return nil, 0, &authError{"invalid_client", "Unknown client_id.", false}, nil
	}
	registered := false
	for _, u := range client.RedirectURIs {
		if u == r.RedirectURI {
			registered = true
			break
		}
	}
	if !registered {
		return nil, 0, &authError{"invalid_redirect_uri", "redirect_uri is not registered for this client.", false}, nil
	}
	if r.duplicate != "" {
		return client, 0, &authError{"invalid_request", r.duplicate + " was sent more than once.", true}, nil
	}
	if r.ResponseType != "code" {
		return client, 0, &authError{"unsupported_response_type", "Only response_type=code is supported.", true}, nil
	}
	if r.CodeChallengeMethod != "S256" {
		return client, 0, &authError{"invalid_request", "PKCE with code_challenge_method=S256 is required.", true}, nil
	}
	if len(r.CodeChallenge) != challengeLen || !isBase64URL(r.CodeChallenge) {
		return client, 0, &authError{"invalid_request", "code_challenge must be a base64url SHA-256 (43 characters).", true}, nil
	}
	scopes := actor.ScopeSet(1<<len(actor.AllScopes) - 1)
	if requested := strings.Fields(r.Scope); len(requested) > 0 {
		var kept []string
		for _, sc := range requested {
			if sc != "offline_access" {
				kept = append(kept, sc)
			}
		}
		if len(kept) > 0 {
			set, err := actor.ParseScopes(strings.Join(kept, " "))
			if err != nil || strings.Contains(r.Scope, ",") {
				return client, 0, &authError{"invalid_scope", "Unknown scope. Scopes: " + strings.Join(scopeNames(), " ") + ".", true}, nil
			}
			scopes = set
		}
	}
	if r.Resource != "" && r.Resource != resourceOf(issuer) {
		return client, 0, &authError{"invalid_target", "resource must be " + resourceOf(issuer) + ".", true}, nil
	}
	return client, scopes, nil, nil
}

// clientRedirect returns redirectURI with params added to its query, plus
// state (when the request had one) and iss (RFC 9207).
func clientRedirect(redirectURI, state, issuer string, params map[string]string) string {
	u, err := url.Parse(redirectURI)
	if err != nil {
		// Registered URIs were parsed at registration.
		return redirectURI
	}
	q := u.Query()
	for k, v := range params {
		q.Set(k, v)
	}
	if state != "" {
		q.Set("state", state)
	}
	q.Set("iss", issuer)
	u.RawQuery = q.Encode()
	return u.String()
}

func (e *authError) redirectTo(r authRequest, issuer string) string {
	return clientRedirect(r.RedirectURI, r.State, issuer, map[string]string{"error": e.code, "error_description": e.desc})
}

// authorize is GET /oauth/authorize. A valid request goes to the admin
// SPA's consent page with the same query; an invalid one goes back to the
// client with an error, unless the client or redirect URI is not trusted.
func (s *OAuthServer) authorize(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	iss, ok := s.issuer(c)
	if !ok {
		return nil
	}
	r := authRequestFromQuery(c.QueryParams())
	_, _, aerr, err := s.validate(c.Request().Context(), iss, r)
	if err != nil {
		log.Printf("[oauth] authorize: %v", err)
		return c.String(http.StatusInternalServerError, "Internal error")
	}
	if aerr != nil {
		if !aerr.redirect {
			return c.String(http.StatusBadRequest, "Invalid authorization request: "+aerr.desc)
		}
		return c.Redirect(http.StatusFound, aerr.redirectTo(r, iss))
	}
	return c.Redirect(http.StatusFound, "/admin/oauth/authorize?"+c.Request().URL.RawQuery)
}

// writeAuthError answers the admin API with 400 {error, error_description}
// plus redirect_to when the client may be sent back.
func writeAuthError(c echo.Context, aerr *authError, r authRequest, issuer string) error {
	body := map[string]string{"error": aerr.code, "error_description": aerr.desc}
	if aerr.redirect {
		body["redirect_to"] = aerr.redirectTo(r, issuer)
	}
	return c.JSON(http.StatusBadRequest, body)
}

// authorizeInfo is GET /api/v1/admin/oauth/authorize-info: what the consent
// page shows.
func (s *OAuthServer) authorizeInfo(c echo.Context) error {
	iss, ok := s.issuer(c)
	if !ok {
		return nil
	}
	r := authRequestFromQuery(c.QueryParams())
	client, scopes, aerr, err := s.validate(c.Request().Context(), iss, r)
	if err != nil {
		log.Printf("[oauth] authorize-info: %v", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
	if aerr != nil {
		return writeAuthError(c, aerr, r, iss)
	}
	host := ""
	if u, err := url.Parse(r.RedirectURI); err == nil {
		host = u.Host
	}
	return c.JSON(http.StatusOK, map[string]any{
		"client_name":      client.ClientName,
		"redirect_host":    host,
		"requested_scopes": scopeList(scopes),
	})
}

type decision struct {
	authRequest
	Approve bool     `json:"approve"`
	Scopes  []string `json:"scopes"`
}

// decide is POST /api/v1/admin/oauth/authorize, the consent decision.
func (s *OAuthServer) decide(c echo.Context) error {
	iss, ok := s.issuer(c)
	if !ok {
		return nil
	}
	ctx := c.Request().Context()
	claims, _ := c.Get("user").(*middleware.JWTClaims)
	if claims == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
	}
	user, err := s.Repo.GetAdminByUsername(ctx, claims.Username)
	if err != nil {
		log.Printf("[oauth] decide: %v", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
	if user == nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
	}
	var d decision
	if err := json.NewDecoder(io.LimitReader(c.Request().Body, maxRegistrationBody)).Decode(&d); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
	}
	r := d.authRequest
	r.ResponseType = "code"
	_, requested, aerr, err := s.validate(ctx, iss, r)
	if err != nil {
		log.Printf("[oauth] decide: %v", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
	if aerr != nil {
		return writeAuthError(c, aerr, r, iss)
	}
	if !d.Approve {
		return c.JSON(http.StatusOK, map[string]string{"redirect_to": clientRedirect(r.RedirectURI, r.State, iss,
			map[string]string{"error": "access_denied", "error_description": "The request was denied."})})
	}

	var chosen actor.ScopeSet
	for _, name := range d.Scopes {
		set, err := actor.ParseScopes(name)
		if err != nil || name == "all" || set == 0 {
			chosen = 0
			break
		}
		chosen |= set
	}
	if chosen == 0 || len(d.Scopes) == 0 || chosen&^requested != 0 {
		return c.JSON(http.StatusUnprocessableEntity, map[string]string{
			"error": "scopes must be a non-empty subset of the requested scopes"})
	}

	now := s.now()
	code := base64.RawURLEncoding.EncodeToString(randomBytes(32))
	if err := s.Repo.CreateOAuthCode(ctx, models.OAuthCode{
		CodeHash: HashToken(code), ClientID: r.ClientID, UserID: user.ID, RedirectURI: r.RedirectURI,
		CodeChallenge: r.CodeChallenge, Scopes: chosen.String(), Resource: resourceOf(iss),
		ExpiresAt: now.Add(codeTTL),
	}); err != nil {
		log.Printf("[oauth] store code: %v", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
	if err := s.Repo.MarkClientAuthorized(ctx, r.ClientID, now); err != nil {
		log.Printf("[oauth] mark client authorized: %v", err)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
	return c.JSON(http.StatusOK, map[string]string{
		"redirect_to": clientRedirect(r.RedirectURI, r.State, iss, map[string]string{"code": code}),
	})
}

// ── Token endpoint ────────────────────────────────────────────────────────────

// tokenError is an RFC 6749 §5.2 error from the token endpoint.
type tokenError struct{ code, desc string }

func (e *tokenError) Error() string { return e.code + ": " + e.desc }

func invalidGrant(desc string) *tokenError { return &tokenError{"invalid_grant", desc} }

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

// isCodeVerifier reports whether v is an RFC 7636 code verifier.
func isCodeVerifier(v string) bool {
	if len(v) < 43 || len(v) > 128 {
		return false
	}
	for _, r := range v {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("-._~", r)) {
			return false
		}
	}
	return true
}

// token is POST /oauth/token (form-encoded, public clients).
func (s *OAuthServer) token(c echo.Context) error {
	h := c.Response().Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Pragma", "no-cache")
	iss, ok := s.issuer(c)
	if !ok {
		return nil
	}
	req := c.Request()
	req.Body = http.MaxBytesReader(c.Response(), req.Body, maxRegistrationBody)
	if err := req.ParseForm(); err != nil {
		return oauthJSONError(c, http.StatusBadRequest, "invalid_request", "The body must be form-encoded.")
	}
	form := req.PostForm
	for k, v := range form {
		if len(v) > 1 {
			return oauthJSONError(c, http.StatusBadRequest, "invalid_request", k+" was sent more than once.")
		}
	}
	var resp *tokenResponse
	var err error
	switch form.Get("grant_type") {
	case "authorization_code":
		resp, err = s.exchangeCode(req.Context(), iss, form)
	case "refresh_token":
		resp, err = s.refresh(req.Context(), iss, form)
	case "":
		err = &tokenError{"invalid_request", "grant_type is required."}
	default:
		err = &tokenError{"unsupported_grant_type", "Supported grant types: authorization_code, refresh_token."}
	}
	var te *tokenError
	switch {
	case errors.As(err, &te):
		return oauthJSONError(c, http.StatusBadRequest, te.code, te.desc)
	case err != nil:
		log.Printf("[oauth] token: %v", err)
		return oauthJSONError(c, http.StatusInternalServerError, "server_error", "Internal error.")
	}
	return c.JSON(http.StatusOK, resp)
}

func requireForm(form url.Values, names ...string) error {
	for _, n := range names {
		if form.Get(n) == "" {
			return &tokenError{"invalid_request", n + " is required."}
		}
	}
	return nil
}

// newTokenPair returns an access and a refresh token (plaintext) and their
// rows, with hashes and expiries set.
func newTokenPair(now time.Time) (access, refresh string, accessRow, refreshRow models.AgentToken) {
	access, ah := NewToken(AccessPrefix)
	refresh, rh := NewToken(RefreshPrefix)
	aexp, rexp := now.Add(accessTokenTTL), now.Add(refreshTokenTTL)
	return access, refresh, models.AgentToken{TokenHash: ah, ExpiresAt: &aexp}, models.AgentToken{TokenHash: rh, ExpiresAt: &rexp}
}

func (s *OAuthServer) exchangeCode(ctx context.Context, issuer string, form url.Values) (*tokenResponse, error) {
	if err := requireForm(form, "code", "redirect_uri", "client_id", "code_verifier"); err != nil {
		return nil, err
	}
	verifier := form.Get("code_verifier")
	if !isCodeVerifier(verifier) {
		return nil, &tokenError{"invalid_request", "code_verifier must be 43-128 characters of A-Z a-z 0-9 - . _ ~."}
	}
	resource := form.Get("resource")
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	check := func(code models.OAuthCode) error {
		if code.ClientID != form.Get("client_id") {
			return invalidGrant("The code was issued to another client.")
		}
		if code.RedirectURI != form.Get("redirect_uri") {
			return invalidGrant("redirect_uri does not match the authorization request.")
		}
		if subtle.ConstantTimeCompare([]byte(challenge), []byte(code.CodeChallenge)) != 1 {
			return invalidGrant("code_verifier does not match the code_challenge.")
		}
		if resource != "" && resource != code.Resource {
			return &tokenError{"invalid_target", "resource does not match the authorization request."}
		}
		if code.Resource != resourceOf(issuer) {
			return invalidGrant("The site URL changed since the code was issued.")
		}
		// Like a token: a code approved at or before a password or 2FA
		// change is void.
		if cut := code.SessionsValidAfter; cut != nil && !code.ExpiresAt.Add(-codeTTL).After(*cut) {
			return invalidGrant("The code was revoked.")
		}
		return nil
	}
	now := s.now()
	access, refresh, accessRow, refreshRow := newTokenPair(now)
	code, _, err := s.Repo.ExchangeOAuthCode(ctx, HashToken(form.Get("code")), now, check, accessRow, refreshRow)
	switch {
	case errors.Is(err, models.ErrCodeInvalid):
		return nil, invalidGrant("The code is invalid or expired.")
	case errors.Is(err, models.ErrCodeReused):
		return nil, invalidGrant("The code was already used.")
	case err != nil:
		return nil, err
	}
	return &tokenResponse{AccessToken: access, TokenType: "Bearer", ExpiresIn: int(accessTokenTTL / time.Second),
		RefreshToken: refresh, Scope: code.Scopes}, nil
}

func (s *OAuthServer) refresh(ctx context.Context, issuer string, form url.Values) (*tokenResponse, error) {
	if err := requireForm(form, "refresh_token", "client_id"); err != nil {
		return nil, err
	}
	if r := form.Get("resource"); r != "" && r != resourceOf(issuer) {
		return nil, &tokenError{"invalid_target", "resource must be " + resourceOf(issuer) + "."}
	}
	var narrowed actor.ScopeSet
	if sc := form.Get("scope"); sc != "" {
		set, err := actor.ParseScopes(sc)
		if err != nil || set == 0 {
			return nil, &tokenError{"invalid_scope", "Unknown scope."}
		}
		narrowed = set
	}
	plain := form.Get("refresh_token")
	if !strings.HasPrefix(plain, RefreshPrefix) {
		return nil, invalidGrant("Not a refresh token.")
	}
	hash := HashToken(plain)
	old, err := s.Repo.GetAgentTokenByHash(ctx, hash)
	if err != nil {
		return nil, err
	}
	if old == nil || old.Kind != models.TokenOAuthRefresh || old.Grant == nil ||
		old.Grant.ClientID != form.Get("client_id") {
		return nil, invalidGrant("The refresh token is invalid.")
	}
	if old.Grant.Resource != resourceOf(issuer) {
		return nil, invalidGrant("The site URL changed; reconnect.")
	}
	granted, err := actor.ParseScopes(old.Scopes)
	if err != nil {
		return nil, err
	}
	scope := old.Scopes
	now := s.now()
	access, refresh, accessRow, refreshRow := newTokenPair(now)
	if narrowed != 0 {
		if narrowed&^granted != 0 {
			return nil, &tokenError{"invalid_scope", "scope exceeds the granted scopes."}
		}
		// The access token gets the narrower scopes; the refresh token
		// keeps the grant's.
		scope = narrowed.String()
		accessRow.Scopes = scope
	}
	_, err = s.Repo.RotateRefresh(ctx, hash, now, accessRow, refreshRow)
	switch {
	case errors.Is(err, models.ErrRefreshReused):
		log.Printf("[oauth] refresh token %d reused; grant %d revoked", old.ID, old.GrantID)
		return nil, invalidGrant("The refresh token was already used.")
	case errors.Is(err, models.ErrRefreshInvalid):
		return nil, invalidGrant("The refresh token is invalid or expired.")
	case err != nil:
		return nil, err
	}
	return &tokenResponse{AccessToken: access, TokenType: "Bearer", ExpiresIn: int(accessTokenTTL / time.Second),
		RefreshToken: refresh, Scope: scope}, nil
}
