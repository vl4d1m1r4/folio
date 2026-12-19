package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v4"
)

const testSecret = "test-secret"

func signToken(t *testing.T, purpose string, iat time.Time) string {
	t.Helper()
	claims := &JWTClaims{
		Username: "admin",
		Purpose:  purpose,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(iat),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(testSecret))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func runJWT(t *testing.T, token string, lookup SessionLookup) *httptest.ResponseRecorder {
	t.Helper()
	e := echo.New()
	e.GET("/x", func(c echo.Context) error { return c.String(http.StatusOK, "ok") }, JWTMiddleware(testSecret, lookup))
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookie, Value: token})
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func okLookup(cutoff *time.Time) SessionLookup {
	return func(ctx context.Context, username string) (bool, *time.Time, error) {
		return true, cutoff, nil
	}
}

func TestJWTMiddlewareNilLookupAllows(t *testing.T) {
	if rec := runJWT(t, signToken(t, "", time.Now()), nil); rec.Code != 200 {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestJWTMiddlewareRejectsMFAPurpose(t *testing.T) {
	if rec := runJWT(t, signToken(t, PurposeMFA, time.Now()), okLookup(nil)); rec.Code != 401 {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestJWTMiddlewareRejectsUnknownUser(t *testing.T) {
	lookup := func(ctx context.Context, u string) (bool, *time.Time, error) { return false, nil, nil }
	if rec := runJWT(t, signToken(t, "", time.Now()), lookup); rec.Code != 401 {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestJWTMiddlewareCutoff(t *testing.T) {
	cutoff := time.Now().UTC().Truncate(time.Second)
	if rec := runJWT(t, signToken(t, "", cutoff.Add(-time.Second)), okLookup(&cutoff)); rec.Code != 401 {
		t.Fatalf("before cutoff: got %d", rec.Code)
	}
	if rec := runJWT(t, signToken(t, "", cutoff), okLookup(&cutoff)); rec.Code != 200 {
		t.Fatalf("at cutoff: got %d", rec.Code)
	}
}

func TestJWTMiddlewareLookupError(t *testing.T) {
	lookup := func(ctx context.Context, u string) (bool, *time.Time, error) {
		return false, nil, errors.New("db down")
	}
	rec := runJWT(t, signToken(t, "", time.Now()), lookup)
	if rec.Code != 500 {
		t.Fatalf("got %d", rec.Code)
	}
	if got := rec.Body.String(); got != "{\"error\":\"internal error\"}\n" {
		t.Fatalf("body %q", got)
	}
}
