// Package agentauth issues and verifies agent credentials: personal API
// tokens (PATs) and OAuth access tokens (spec §1). Only the hex SHA-256 of a
// token is stored; the plaintext is shown once.
package agentauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"

	"folio/internal/actor"
	"folio/internal/models"
)

// Token prefixes, so a leaked token is recognisable in secret scans.
const (
	PATPrefix     = "folio_pat_"
	AccessPrefix  = "folio_at_"
	RefreshPrefix = "folio_rt_"
)

// NewToken returns a new token (prefix + 43 base64url characters of 32
// random bytes) and its hash.
func NewToken(prefix string) (plain, hash string) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand never fails on supported platforms; a token from a
		// broken source must not be issued.
		panic("agentauth: crypto/rand: " + err.Error())
	}
	plain = prefix + base64.RawURLEncoding.EncodeToString(b)
	return plain, HashToken(plain)
}

// HashToken returns the hex SHA-256 of a token, the form stored in the
// database.
func HashToken(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

// IssuePAT creates a personal token for the user and returns its plaintext
// (to show once) and id. expiresAt nil means it never expires.
func IssuePAT(ctx context.Context, repo *models.Repository, userID int64, name string, scopes actor.ScopeSet, expiresAt *time.Time) (string, int64, error) {
	if scopes == 0 {
		return "", 0, errors.New("a token needs at least one scope")
	}
	plain, hash := NewToken(PATPrefix)
	id, err := repo.CreateAgentToken(ctx, models.AgentToken{
		Kind: models.TokenPAT, Name: name, TokenHash: hash, Scopes: scopes.String(),
		UserID: userID, ExpiresAt: expiresAt,
	})
	if err != nil {
		return "", 0, err
	}
	return plain, id, nil
}
