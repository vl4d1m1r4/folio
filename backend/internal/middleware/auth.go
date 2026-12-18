package middleware

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v4"
)

// JWTClaims holds the JWT payload stored in the Echo context under key "user".
type JWTClaims struct {
	Username string `json:"username"`
	// Purpose is empty for session tokens. A non-empty value (PurposeMFA)
	// marks a limited-use token that must never authenticate a session.
	Purpose string `json:"purpose,omitempty"`
	jwt.RegisteredClaims
}

// SessionCookie is the HttpOnly cookie that carries the admin JWT.
const SessionCookie = "folio_session"

// MFACookie carries the short-lived PurposeMFA token between the password
// step and the second factor. Scoped to /api/v1/auth.
const MFACookie = "folio_mfa"

// PurposeMFA marks the short-lived token issued between password and TOTP steps.
const PurposeMFA = "mfa"

// SessionLookup reports whether an admin exists and the earliest valid token
// issue time (nil = no cutoff).
type SessionLookup func(ctx context.Context, username string) (exists bool, cutoff *time.Time, err error)

// JWTMiddleware validates the HS256 JWT in the SessionCookie cookie. The
// Authorization header is deliberately ignored: the token never reaches JS.
// On success, the parsed *JWTClaims are stored under the context key "user".
func JWTMiddleware(secret string, lookup SessionLookup) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			cookie, err := c.Cookie(SessionCookie)
			if err != nil || cookie.Value == "" {
				return c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			}

			tokenStr := cookie.Value
			claims := new(JWTClaims)
			token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (interface{}, error) {
				if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
					return nil, jwt.ErrSignatureInvalid
				}
				return []byte(secret), nil
			}, jwt.WithValidMethods([]string{"HS256"}))

			if err != nil || !token.Valid {
				return c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			}

			if claims.Purpose != "" {
				return c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			}

			if lookup != nil {
				exists, cutoff, err := lookup(c.Request().Context(), claims.Username)
				if err != nil {
					log.Printf("session lookup for %q: %v", claims.Username, err)
					return c.JSON(http.StatusInternalServerError, map[string]string{"error": "internal error"})
				}
				if !exists {
					return c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
				}
				if cutoff != nil && (claims.IssuedAt == nil || claims.IssuedAt.Time.Before(*cutoff)) {
					return c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
				}
			}

			c.Set("user", claims)
			return next(c)
		}
	}
}
