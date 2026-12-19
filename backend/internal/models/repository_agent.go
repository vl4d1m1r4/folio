package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Agent credential kinds (agent_tokens.kind).
const (
	TokenPAT          = "pat"
	TokenOAuthAccess  = "oauth_access"
	TokenOAuthRefresh = "oauth_refresh"
)

// AgentToken is one agent credential. Only the hex SHA-256 of the token is
// stored. GrantID is 0 for a PAT. Scopes is a space-separated scope list.
type AgentToken struct {
	ID                            int64
	Kind, Name, TokenHash, Scopes string
	// Username is the owning admin's username (ListPATs only).
	Username                         string
	UserID, GrantID                  int64
	CreatedAt                        time.Time
	ExpiresAt, LastUsedAt, RevokedAt *time.Time
	RotatedAt                        *time.Time

	// Filled by GetAgentTokenByHash only: the token's grant (nil for a PAT)
	// and its user's session cutoff.
	Grant              *AgentGrant
	SessionsValidAfter *time.Time
}

// AgentGrant is an OAuth client's authorization by one admin user.
type AgentGrant struct {
	ID                                     int64
	ClientID, ClientName, Scopes, Resource string
	UserID                                 int64
	// Username is the owning admin's username (ListGrants only).
	Username              string
	CreatedAt             time.Time
	LastUsedAt, RevokedAt *time.Time
}

// OAuthClient is a dynamically registered public OAuth client.
type OAuthClient struct {
	ClientID, ClientName string
	RedirectURIs         []string
	CreatedAt            time.Time
	FirstAuthorizedAt    *time.Time
}

// OAuthCode is an authorization code, stored by its hash.
type OAuthCode struct {
	CodeHash, ClientID                           string
	UserID                                       int64
	RedirectURI, CodeChallenge, Scopes, Resource string
	ExpiresAt                                    time.Time
	UsedAt                                       *time.Time
}

// RotateRefresh errors.
var (
	// ErrRefreshInvalid: unknown, expired, revoked or not a refresh token,
	// its grant is revoked, or it was created at or before the user's session
	// cutoff.
	ErrRefreshInvalid = errors.New("invalid refresh token")
	// ErrRefreshReused: an already rotated refresh token was presented; the
	// whole grant has been revoked.
	ErrRefreshReused = errors.New("refresh token reused; grant revoked")
)

func dbTime(t time.Time) string { return t.UTC().Format(sqliteDatetimeLayout) }

func nullInt(n int64) any {
	if n == 0 {
		return nil
	}
	return n
}

// ── Tokens ────────────────────────────────────────────────────────────────────

// CreateAgentToken inserts t and returns its id. created_at takes the column
// default.
func (r *Repository) CreateAgentToken(ctx context.Context, t AgentToken) (int64, error) {
	res, err := r.q.ExecContext(ctx,
		`INSERT INTO agent_tokens (kind, name, token_hash, scopes, user_id, grant_id, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		t.Kind, t.Name, t.TokenHash, t.Scopes, t.UserID, nullInt(t.GrantID), timePtrToStr(t.ExpiresAt))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// GetAgentTokenByHash returns the token with that hash together with its
// grant and its user's session cutoff, or nil when there is none.
func (r *Repository) GetAgentTokenByHash(ctx context.Context, hash string) (*AgentToken, error) {
	var t AgentToken
	var grantID sql.NullInt64
	var created string
	var expires, lastUsed, revoked, rotated, validAfter sql.NullString
	var gClient, gScopes, gResource, gCreated, gLastUsed, gRevoked, gClientName sql.NullString
	err := r.q.QueryRowContext(ctx,
		`SELECT t.id, t.kind, t.name, t.token_hash, t.scopes, t.user_id, t.grant_id, t.created_at,
		        t.expires_at, t.last_used_at, t.revoked_at, t.rotated_at, u.sessions_valid_after,
		        g.client_id, g.scopes, g.resource, g.created_at, g.last_used_at, g.revoked_at, c.client_name
		   FROM agent_tokens t
		   JOIN admin_users u ON u.id = t.user_id
		   LEFT JOIN agent_grants g ON g.id = t.grant_id
		   LEFT JOIN oauth_clients c ON c.client_id = g.client_id
		  WHERE t.token_hash = ?`, hash,
	).Scan(&t.ID, &t.Kind, &t.Name, &t.TokenHash, &t.Scopes, &t.UserID, &grantID, &created,
		&expires, &lastUsed, &revoked, &rotated, &validAfter,
		&gClient, &gScopes, &gResource, &gCreated, &gLastUsed, &gRevoked, &gClientName)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t.GrantID = grantID.Int64
	t.CreatedAt = parseDateTime(created)
	t.ExpiresAt = parseDateTimePtr(expires)
	t.LastUsedAt = parseDateTimePtr(lastUsed)
	t.RevokedAt = parseDateTimePtr(revoked)
	t.RotatedAt = parseDateTimePtr(rotated)
	t.SessionsValidAfter = parseDateTimePtr(validAfter)
	if grantID.Valid && gClient.Valid {
		t.Grant = &AgentGrant{
			ID: grantID.Int64, ClientID: gClient.String, ClientName: gClientName.String,
			Scopes: gScopes.String, Resource: gResource.String, UserID: t.UserID,
			CreatedAt: parseDateTime(gCreated.String), LastUsedAt: parseDateTimePtr(gLastUsed),
			RevokedAt: parseDateTimePtr(gRevoked),
		}
	}
	return &t, nil
}

// ListPATs returns every admin's personal tokens that are not revoked,
// newest first, with the owner's username. TokenHash is left empty. Admins
// are peers, so tokens are managed site-wide.
func (r *Repository) ListPATs(ctx context.Context) ([]AgentToken, error) {
	rows, err := r.q.QueryContext(ctx,
		`SELECT t.id, t.name, t.scopes, t.user_id, u.username, t.created_at, t.expires_at, t.last_used_at
		   FROM agent_tokens t JOIN admin_users u ON u.id = t.user_id
		  WHERE t.kind = 'pat' AND t.revoked_at IS NULL ORDER BY t.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentToken{}
	for rows.Next() {
		t := AgentToken{Kind: TokenPAT}
		var created string
		var expires, lastUsed sql.NullString
		if err := rows.Scan(&t.ID, &t.Name, &t.Scopes, &t.UserID, &t.Username, &created, &expires, &lastUsed); err != nil {
			return nil, err
		}
		t.CreatedAt = parseDateTime(created)
		t.ExpiresAt = parseDateTimePtr(expires)
		t.LastUsedAt = parseDateTimePtr(lastUsed)
		out = append(out, t)
	}
	return out, rows.Err()
}

// RevokeAgentToken revokes a personal token. It reports false when there is
// no unrevoked PAT with that id (OAuth tokens are revoked through their
// grant).
func (r *Repository) RevokeAgentToken(ctx context.Context, id int64) (bool, error) {
	res, err := r.q.ExecContext(ctx,
		`UPDATE agent_tokens SET revoked_at = CURRENT_TIMESTAMP WHERE id = ? AND kind = 'pat' AND revoked_at IS NULL`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// TouchAgentToken stamps last_used_at = now on the token and, when grantID
// is not 0, its grant, each only if it was not stamped in the last 60 s.
func (r *Repository) TouchAgentToken(ctx context.Context, tokenID, grantID int64, now time.Time) error {
	at, before := dbTime(now), dbTime(now.Add(-time.Minute))
	if _, err := r.q.ExecContext(ctx,
		`UPDATE agent_tokens SET last_used_at = ? WHERE id = ? AND (last_used_at IS NULL OR last_used_at <= ?)`,
		at, tokenID, before); err != nil {
		return err
	}
	if grantID == 0 {
		return nil
	}
	_, err := r.q.ExecContext(ctx,
		`UPDATE agent_grants SET last_used_at = ? WHERE id = ? AND (last_used_at IS NULL OR last_used_at <= ?)`,
		at, grantID, before)
	return err
}

// ── Grants ────────────────────────────────────────────────────────────────────

// CreateGrant inserts g and returns its id.
func (r *Repository) CreateGrant(ctx context.Context, g AgentGrant) (int64, error) {
	res, err := r.q.ExecContext(ctx,
		`INSERT INTO agent_grants (client_id, user_id, scopes, resource) VALUES (?, ?, ?, ?)`,
		g.ClientID, g.UserID, g.Scopes, g.Resource)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListGrants returns every admin's grants that are not revoked, with their
// client's name and the owner's username, newest first.
func (r *Repository) ListGrants(ctx context.Context) ([]AgentGrant, error) {
	rows, err := r.q.QueryContext(ctx,
		`SELECT g.id, g.client_id, c.client_name, g.scopes, g.resource, g.user_id, u.username, g.created_at, g.last_used_at
		   FROM agent_grants g JOIN oauth_clients c ON c.client_id = g.client_id
		   JOIN admin_users u ON u.id = g.user_id
		  WHERE g.revoked_at IS NULL ORDER BY g.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentGrant{}
	for rows.Next() {
		var g AgentGrant
		var created string
		var lastUsed sql.NullString
		if err := rows.Scan(&g.ID, &g.ClientID, &g.ClientName, &g.Scopes, &g.Resource, &g.UserID, &g.Username, &created, &lastUsed); err != nil {
			return nil, err
		}
		g.CreatedAt = parseDateTime(created)
		g.LastUsedAt = parseDateTimePtr(lastUsed)
		out = append(out, g)
	}
	return out, rows.Err()
}

// RevokeGrant revokes the grant and every token issued on it. It reports
// false when there is no unrevoked grant with that id.
func (r *Repository) RevokeGrant(ctx context.Context, id int64) (bool, error) {
	var found bool
	err := r.InTx(ctx, func(tx *Repository) error {
		var err error
		found, err = tx.revokeGrant(ctx, id)
		return err
	})
	return found, err
}

func (r *Repository) revokeGrant(ctx context.Context, id int64) (bool, error) {
	res, err := r.q.ExecContext(ctx,
		`UPDATE agent_grants SET revoked_at = CURRENT_TIMESTAMP WHERE id = ? AND revoked_at IS NULL`, id)
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return false, err
	}
	_, err = r.q.ExecContext(ctx,
		`UPDATE agent_tokens SET revoked_at = CURRENT_TIMESTAMP WHERE grant_id = ? AND revoked_at IS NULL`, id)
	return err == nil, err
}

// RotateRefresh exchanges the refresh token with hash oldHash for a new
// access and refresh token on the same grant, in one transaction. The
// caller sets TokenHash and ExpiresAt on access and refresh; kind, user and
// grant are filled in, and an empty Scopes takes the old token's scopes.
// Presenting a refresh token that was already rotated revokes the whole
// grant and returns ErrRefreshReused.
func (r *Repository) RotateRefresh(ctx context.Context, oldHash string, now time.Time, access, refresh AgentToken) (*AgentGrant, error) {
	var grant *AgentGrant
	var reused bool
	err := r.InTx(ctx, func(tx *Repository) error {
		old, err := tx.GetAgentTokenByHash(ctx, oldHash)
		if err != nil {
			return err
		}
		if old == nil || old.Kind != TokenOAuthRefresh || old.Grant == nil || old.Grant.RevokedAt != nil || old.RevokedAt != nil {
			return ErrRefreshInvalid
		}
		if old.RotatedAt != nil {
			if _, err := tx.revokeGrant(ctx, old.GrantID); err != nil {
				return err
			}
			reused = true
			return nil
		}
		if (old.ExpiresAt != nil && !now.Before(*old.ExpiresAt)) ||
			(old.SessionsValidAfter != nil && !old.CreatedAt.After(*old.SessionsValidAfter)) {
			return ErrRefreshInvalid
		}
		res, err := tx.q.ExecContext(ctx,
			`UPDATE agent_tokens SET rotated_at = ? WHERE id = ? AND rotated_at IS NULL`, dbTime(now), old.ID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			if err == nil {
				err = ErrRefreshInvalid
			}
			return err
		}
		for _, t := range []struct {
			tok  AgentToken
			kind string
		}{{access, TokenOAuthAccess}, {refresh, TokenOAuthRefresh}} {
			t.tok.Kind, t.tok.UserID, t.tok.GrantID = t.kind, old.UserID, old.GrantID
			if t.tok.Scopes == "" {
				t.tok.Scopes = old.Scopes
			}
			if _, err := tx.CreateAgentToken(ctx, t.tok); err != nil {
				return err
			}
		}
		grant = old.Grant
		return nil
	})
	if err != nil {
		return nil, err
	}
	if reused {
		return nil, ErrRefreshReused
	}
	return grant, nil
}

// ── OAuth clients and codes ───────────────────────────────────────────────────

// CreateOAuthClient registers c.
func (r *Repository) CreateOAuthClient(ctx context.Context, c OAuthClient) error {
	uris, err := json.Marshal(c.RedirectURIs)
	if err != nil {
		return err
	}
	_, err = r.q.ExecContext(ctx,
		`INSERT INTO oauth_clients (client_id, client_name, redirect_uris) VALUES (?, ?, ?)`,
		c.ClientID, c.ClientName, string(uris))
	return err
}

// GetOAuthClient returns the client, or nil when it is not registered.
func (r *Repository) GetOAuthClient(ctx context.Context, clientID string) (*OAuthClient, error) {
	var c OAuthClient
	var uris, created string
	var authorized sql.NullString
	err := r.q.QueryRowContext(ctx,
		`SELECT client_id, client_name, redirect_uris, created_at, first_authorized_at FROM oauth_clients WHERE client_id = ?`,
		clientID).Scan(&c.ClientID, &c.ClientName, &uris, &created, &authorized)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(uris), &c.RedirectURIs); err != nil {
		return nil, err
	}
	c.CreatedAt = parseDateTime(created)
	c.FirstAuthorizedAt = parseDateTimePtr(authorized)
	return &c, nil
}

// CountOAuthClients returns the number of registered clients.
func (r *Repository) CountOAuthClients(ctx context.Context) (int, error) {
	var n int
	err := r.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM oauth_clients`).Scan(&n)
	return n, err
}

// PurgeUnauthorizedClients deletes the clients registered before before that
// were never authorized, and returns how many it deleted.
func (r *Repository) PurgeUnauthorizedClients(ctx context.Context, before time.Time) (int64, error) {
	res, err := r.q.ExecContext(ctx,
		`DELETE FROM oauth_clients WHERE first_authorized_at IS NULL AND created_at < ?`, dbTime(before))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// MarkClientAuthorized records the client's first authorization (a later
// call keeps the first time).
func (r *Repository) MarkClientAuthorized(ctx context.Context, clientID string, at time.Time) error {
	_, err := r.q.ExecContext(ctx,
		`UPDATE oauth_clients SET first_authorized_at = ? WHERE client_id = ? AND first_authorized_at IS NULL`,
		dbTime(at), clientID)
	return err
}

// CreateOAuthCode stores an authorization code by its hash.
func (r *Repository) CreateOAuthCode(ctx context.Context, c OAuthCode) error {
	_, err := r.q.ExecContext(ctx,
		`INSERT INTO oauth_codes (code_hash, client_id, user_id, redirect_uri, code_challenge, scopes, resource, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		c.CodeHash, c.ClientID, c.UserID, c.RedirectURI, c.CodeChallenge, c.Scopes, c.Resource, dbTime(c.ExpiresAt))
	return err
}

// UseOAuthCode marks the code used and returns it, or returns nil when it
// is unknown, already used or expired at now. Single use is atomic.
func (r *Repository) UseOAuthCode(ctx context.Context, codeHash string, now time.Time) (*OAuthCode, error) {
	var c OAuthCode
	var expires, used string
	err := r.q.QueryRowContext(ctx,
		`UPDATE oauth_codes SET used_at = ? WHERE code_hash = ? AND used_at IS NULL AND expires_at > ?
		 RETURNING code_hash, client_id, user_id, redirect_uri, code_challenge, scopes, resource, expires_at, used_at`,
		dbTime(now), codeHash, dbTime(now),
	).Scan(&c.CodeHash, &c.ClientID, &c.UserID, &c.RedirectURI, &c.CodeChallenge, &c.Scopes, &c.Resource, &expires, &used)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.ExpiresAt = parseDateTime(expires)
	usedAt := parseDateTime(used)
	c.UsedAt = &usedAt
	return &c, nil
}
