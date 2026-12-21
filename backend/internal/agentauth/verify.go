package agentauth

import (
	"context"
	"crypto/subtle"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"

	"folio/internal/actor"
	"folio/internal/models"
	"folio/internal/siteurl"
)

// ErrInvalidToken is returned for every credential that is not accepted, so
// the MCP transport answers 401 without saying why.
var ErrInvalidToken = auth.ErrInvalidToken

// Credential is a verified agent credential.
type Credential struct {
	TokenID, UserID int64
	GrantID         int64 // 0 = PAT
	Kind            string
	Scopes          actor.ScopeSet
	// Owner is "pat:<token id>" or "grant:<grant id>": stable across access
	// token rotation, so it keys rate limits and change sets.
	Owner     string
	ExpiresAt *time.Time
}

// touchInterval bounds how often last_used_at is written.
const touchInterval = time.Minute

// Verify checks a bearer token at now. resource is this instance's current
// MCP resource (<canonical>/mcp), or "" when the canonical URL is not
// configured; an OAuth access token is accepted only for the resource its
// grant was issued for. Only PATs and OAuth access tokens are accepted.
// A token is rejected when it is unknown, revoked, expired, created at or
// before its user's session cutoff (both are whole seconds, so a token made
// in the cutoff's second is revoked too), or its grant is revoked. All rejections are
// ErrInvalidToken; the token itself is never logged.
func Verify(ctx context.Context, repo *models.Repository, token string, now time.Time, resource string) (*Credential, error) {
	var prefix string
	switch {
	case strings.HasPrefix(token, PATPrefix):
		prefix = PATPrefix
	case strings.HasPrefix(token, AccessPrefix):
		prefix = AccessPrefix
	default:
		return nil, ErrInvalidToken
	}
	hash := HashToken(token)
	t, err := repo.GetAgentTokenByHash(ctx, hash)
	if err != nil {
		return nil, fmt.Errorf("look up agent token: %w", err)
	}
	if t == nil || subtle.ConstantTimeCompare([]byte(t.TokenHash), []byte(hash)) != 1 {
		return nil, ErrInvalidToken
	}
	if t.RevokedAt != nil ||
		(t.ExpiresAt != nil && !now.Before(*t.ExpiresAt)) ||
		(t.SessionsValidAfter != nil && !t.CreatedAt.After(*t.SessionsValidAfter)) {
		return nil, ErrInvalidToken
	}

	cred := &Credential{TokenID: t.ID, UserID: t.UserID, Kind: t.Kind, ExpiresAt: t.ExpiresAt}
	switch {
	case t.Kind == models.TokenPAT && prefix == PATPrefix && t.GrantID == 0:
		cred.Owner = "pat:" + strconv.FormatInt(t.ID, 10)
	case t.Kind == models.TokenOAuthAccess && prefix == AccessPrefix && t.Grant != nil:
		if t.Grant.RevokedAt != nil || resource == "" ||
			subtle.ConstantTimeCompare([]byte(t.Grant.Resource), []byte(resource)) != 1 {
			return nil, ErrInvalidToken
		}
		cred.GrantID = t.GrantID
		cred.Owner = "grant:" + strconv.FormatInt(t.GrantID, 10)
	default:
		// Refresh tokens, and any prefix/kind mismatch.
		return nil, ErrInvalidToken
	}

	scopes, err := actor.ParseScopes(t.Scopes)
	if err != nil {
		log.Printf("[agent auth] token %d has bad scopes %q: %v", t.ID, t.Scopes, err)
		return nil, ErrInvalidToken
	}
	cred.Scopes = scopes

	if needsTouch(t.LastUsedAt, now) || (t.Grant != nil && needsTouch(t.Grant.LastUsedAt, now)) {
		if err := repo.TouchAgentToken(ctx, t.ID, cred.GrantID, now); err != nil {
			log.Printf("[agent auth] touch token %d: %v", t.ID, err)
		}
	}
	return cred, nil
}

func needsTouch(last *time.Time, now time.Time) bool {
	return last == nil || !now.Before(last.Add(touchInterval))
}

// patInfoTTL is the Expiration reported for a PAT without one: the MCP
// bearer middleware rejects a zero Expiration.
const patInfoTTL = 24 * time.Hour

// Verifier adapts Verify to the MCP SDK's bearer-token middleware. The
// resource is resolved from the canonical URL on each call, so a URL change
// takes effect at once (OAuth clients then reconnect).
func Verifier(repo *models.Repository) auth.TokenVerifier {
	return func(ctx context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
		resource := ""
		if u, _, ok := siteurl.Resolve(ctx, repo); ok {
			resource = u + "/mcp"
		}
		now := time.Now()
		cred, err := Verify(ctx, repo, token, now, resource)
		if err != nil {
			return nil, err
		}
		scopes := []string{}
		for _, s := range cred.Scopes.List() {
			scopes = append(scopes, string(s))
		}
		exp := now.Add(patInfoTTL)
		if cred.ExpiresAt != nil {
			exp = *cred.ExpiresAt
		}
		return &auth.TokenInfo{
			UserID:     strconv.FormatInt(cred.UserID, 10),
			Scopes:     scopes,
			Expiration: exp,
			Extra:      map[string]any{"owner": cred.Owner, "token_id": cred.TokenID},
		}, nil
	}
}

// StillLive reports whether the credential behind token tokenID, verified
// at since, may still act at now. It is for work a credential authorized
// earlier and that runs later without the bearer token (one-time upload
// links). A PAT must be unrevoked and unexpired; an OAuth access token's
// grant must be unrevoked, but the access token itself may have expired or
// rotated meanwhile. Either way the user's session cutoff must be before
// since (and, as in Verify, before the token was created).
func StillLive(ctx context.Context, repo *models.Repository, tokenID int64, since, now time.Time) (bool, error) {
	t, err := repo.GetAgentTokenByID(ctx, tokenID)
	if err != nil {
		return false, fmt.Errorf("look up agent token: %w", err)
	}
	if t == nil {
		return false, nil
	}
	if cut := t.SessionsValidAfter; cut != nil &&
		(!t.CreatedAt.After(*cut) || !since.Truncate(time.Second).After(*cut)) {
		return false, nil
	}
	switch t.Kind {
	case models.TokenPAT:
		return t.GrantID == 0 && t.RevokedAt == nil && (t.ExpiresAt == nil || now.Before(*t.ExpiresAt)), nil
	case models.TokenOAuthAccess:
		return t.Grant != nil && t.Grant.RevokedAt == nil, nil
	}
	return false, nil
}
