package handlers

import (
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/labstack/echo/v4"

	"folio/internal/actor"
	"folio/internal/agentauth"
	"folio/internal/middleware"
	"folio/internal/models"
	"folio/internal/services"
	"folio/internal/siteurl"
)

// AgentsHandler serves Settings → Agents: the connection details, personal
// API tokens and OAuth grants. Its routes sit in the cookie-authenticated,
// SameOrigin-protected admin group.
type AgentsHandler struct {
	repo *models.Repository
	core *services.Core
}

func NewAgentsHandler(repo *models.Repository) *AgentsHandler {
	return &AgentsHandler{repo: repo}
}

type agentConnectionResponse struct {
	MCPURL       string `json:"mcp_url"`
	CanonicalURL string `json:"canonical_url"`
	Source       string `json:"source"`
	OAuthReady   bool   `json:"oauth_ready"`
	SiteURLNote  string `json:"site_url_note"`
}

// Connection — GET /api/v1/admin/agents/connection
func (h *AgentsHandler) Connection(c echo.Context) error {
	u, source, ok := siteurl.Resolve(c.Request().Context(), h.repo)
	resp := agentConnectionResponse{Source: source, OAuthReady: ok}
	switch {
	case !ok:
		resp.SiteURLNote = "Set the site URL in Settings (or the SITE_URL environment variable) before connecting an agent."
	case source == "env":
		resp.CanonicalURL, resp.MCPURL = u, u+"/mcp"
		resp.SiteURLNote = "Pinned by the SITE_URL environment variable."
	default:
		resp.CanonicalURL, resp.MCPURL = u, u+"/mcp"
		resp.SiteURLNote = "From the site URL setting. Changing it disconnects OAuth apps unless SITE_URL pins it."
	}
	return c.JSON(http.StatusOK, resp)
}

type patResponse struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Scopes     []string   `json:"scopes"`
	Owner      string     `json:"owner"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  *time.Time `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

type createdPATResponse struct {
	Token string `json:"token"`
	patResponse
}

func scopeList(s string) []string {
	out := strings.Fields(s)
	if out == nil {
		out = []string{}
	}
	return out
}

func toPATResponse(t models.AgentToken) patResponse {
	return patResponse{ID: t.ID, Name: t.Name, Scopes: scopeList(t.Scopes), Owner: t.Username, CreatedAt: t.CreatedAt,
		ExpiresAt: t.ExpiresAt, LastUsedAt: t.LastUsedAt}
}

// ListTokens — GET /api/v1/admin/agents/tokens. Never returns a token.
func (h *AgentsHandler) ListTokens(c echo.Context) error {
	pats, err := h.repo.ListPATs(c.Request().Context())
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	out := make([]patResponse, 0, len(pats))
	for _, t := range pats {
		out = append(out, toPATResponse(t))
	}
	return c.JSON(http.StatusOK, out)
}

type createPATRequest struct {
	Name          string   `json:"name"`
	Scopes        []string `json:"scopes"`
	ExpiresInDays *int     `json:"expires_in_days"`
}

// MaxTokenNameLen is the longest token name, in characters.
const MaxTokenNameLen = 100

// CreateToken — POST /api/v1/admin/agents/tokens. The response carries the
// plaintext token; it is never shown again.
func (h *AgentsHandler) CreateToken(c echo.Context) error {
	var req createPATRequest
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request body")
	}
	name := strings.TrimSpace(req.Name)
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxTokenNameLen {
		return respondError(c, http.StatusUnprocessableEntity, "name must be 1–100 characters")
	}
	if len(req.Scopes) == 0 {
		return respondError(c, http.StatusUnprocessableEntity, "choose at least one scope")
	}
	var scopes actor.ScopeSet
	for _, s := range req.Scopes {
		one, err := actor.ParseScopes(s)
		if err != nil || one == 0 || s == "all" || strings.ContainsAny(s, " ,") {
			return respondError(c, http.StatusUnprocessableEntity, "unknown scope: "+s)
		}
		scopes |= one
	}
	var expiresAt *time.Time
	if d := req.ExpiresInDays; d != nil {
		if *d != 30 && *d != 90 && *d != 365 {
			return respondError(c, http.StatusUnprocessableEntity, "expires_in_days must be 30, 90, 365 or null")
		}
		t := time.Now().UTC().Add(time.Duration(*d) * 24 * time.Hour).Truncate(time.Second)
		expiresAt = &t
	}

	user, err := h.currentUser(c)
	if user == nil {
		return err
	}
	ctx := c.Request().Context()
	plain, _, err := agentauth.IssuePAT(ctx, h.repo, user.ID, name, scopes, expiresAt)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	stored, err := h.repo.GetAgentTokenByHash(ctx, agentauth.HashToken(plain))
	if err != nil || stored == nil {
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	stored.Username = user.Username
	return c.JSON(http.StatusCreated, createdPATResponse{Token: plain, patResponse: toPATResponse(*stored)})
}

// RevokeToken — DELETE /api/v1/admin/agents/tokens/:id
func (h *AgentsHandler) RevokeToken(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return respondError(c, http.StatusBadRequest, "invalid id")
	}
	ok, err := h.repo.RevokeAgentToken(c.Request().Context(), id)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	if !ok {
		return respondError(c, http.StatusNotFound, "token not found")
	}
	return c.NoContent(http.StatusNoContent)
}

type grantResponse struct {
	ID         int64      `json:"id"`
	ClientID   string     `json:"client_id"`
	ClientName string     `json:"client_name"`
	Scopes     []string   `json:"scopes"`
	Owner      string     `json:"owner"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

// ListGrants — GET /api/v1/admin/agents/grants
func (h *AgentsHandler) ListGrants(c echo.Context) error {
	grants, err := h.repo.ListGrants(c.Request().Context())
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	out := make([]grantResponse, 0, len(grants))
	for _, g := range grants {
		out = append(out, grantResponse{ID: g.ID, ClientID: g.ClientID, ClientName: g.ClientName,
			Scopes: scopeList(g.Scopes), Owner: g.Username, CreatedAt: g.CreatedAt, LastUsedAt: g.LastUsedAt})
	}
	return c.JSON(http.StatusOK, out)
}

// RevokeGrant — DELETE /api/v1/admin/agents/grants/:id. Revokes the grant
// and every token issued on it.
func (h *AgentsHandler) RevokeGrant(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return respondError(c, http.StatusBadRequest, "invalid id")
	}
	ok, err := h.repo.RevokeGrant(c.Request().Context(), id)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	if !ok {
		return respondError(c, http.StatusNotFound, "grant not found")
	}
	return c.NoContent(http.StatusNoContent)
}

// currentUser returns the signed-in admin, or nil after writing an error.
func (h *AgentsHandler) currentUser(c echo.Context) (*models.AdminUser, error) {
	claims, ok := c.Get("user").(*middleware.JWTClaims)
	if !ok || claims == nil {
		return nil, respondError(c, http.StatusUnauthorized, "unauthorized")
	}
	u, err := h.repo.GetAdminByUsername(c.Request().Context(), claims.Username)
	if err != nil {
		return nil, respondError(c, http.StatusInternalServerError, "internal error")
	}
	if u == nil {
		return nil, respondError(c, http.StatusUnauthorized, "unauthorized")
	}
	return u, nil
}
