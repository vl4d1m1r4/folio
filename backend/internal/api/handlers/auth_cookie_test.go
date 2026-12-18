package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v4"
	"golang.org/x/crypto/bcrypt"

	"folio/internal/db"
	"folio/internal/middleware"
	"folio/internal/models"
)

const testJWTSecret = "test-secret-test-secret-test-secret!"

// newAuthTestServer wires the auth routes the same way main.go does.
func newAuthTestServer(t *testing.T) *echo.Echo {
	t.Helper()
	e, _ := newAuthTestEnv(t)
	return e
}

// newAuthTestEnv is newAuthTestServer plus the repository behind it.
func newAuthTestEnv(t *testing.T) (*echo.Echo, *models.Repository) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	hash, err := bcrypt.GenerateFromPassword([]byte("secret-pass"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO admin_users (username, password_hash) VALUES (?, ?)`, "admin", string(hash)); err != nil {
		t.Fatalf("insert admin: %v", err)
	}
	repo := models.NewRepository(database)
	h := NewAuthHandler(repo, testJWTSecret)
	e := echo.New()
	api := e.Group("/api/v1")
	jwtMW := middleware.JWTMiddleware(testJWTSecret, nil)
	api.POST("/auth/login", h.Login)
	api.POST("/auth/login/2fa", h.LoginTwoFactor)
	api.POST("/auth/refresh", h.Refresh, jwtMW)
	api.GET("/auth/me", h.Me, jwtMW)
	api.POST("/auth/logout", h.Logout)
	return e, repo
}

func doReq(e *echo.Echo, method, path, body string, mod func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	if mod != nil {
		mod(req)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func respSessionCookie(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == middleware.SessionCookie {
			return c
		}
	}
	return nil
}

func login(t *testing.T, e *echo.Echo, mod func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	return doReq(e, http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"secret-pass"}`, mod)
}

func withCookie(value string) func(*http.Request) {
	return func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: middleware.SessionCookie, Value: value})
	}
}

func signedToken(t *testing.T, exp time.Time) string {
	t.Helper()
	claims := middleware.JWTClaims{Username: "admin", RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(exp)}}
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(testJWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestLogin_SetsHttpOnlyCookie(t *testing.T) {
	e := newAuthTestServer(t)
	rec := login(t, e, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	c := respSessionCookie(rec)
	if c == nil || c.Value == "" {
		t.Fatalf("no %s cookie set", middleware.SessionCookie)
	}
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/api" || c.MaxAge != 86400 || c.Secure {
		t.Errorf("cookie attrs = HttpOnly:%v SameSite:%v Path:%q MaxAge:%d Secure:%v", c.HttpOnly, c.SameSite, c.Path, c.MaxAge, c.Secure)
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if _, ok := body["token"]; ok {
		t.Error("response body must not contain the token")
	}
	if _, ok := body["expires_at"]; !ok {
		t.Error("response body must contain expires_at")
	}
}

func TestLogin_SecureBehindTLSProxy(t *testing.T) {
	e := newAuthTestServer(t)
	rec := login(t, e, func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "https") })
	if c := respSessionCookie(rec); c == nil || !c.Secure {
		t.Fatalf("cookie should be Secure behind a TLS proxy, got %+v", c)
	}
}

func TestLogin_BadPassword_NoCookie(t *testing.T) {
	e := newAuthTestServer(t)
	rec := doReq(e, http.MethodPost, "/api/v1/auth/login", `{"username":"admin","password":"nope"}`, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d", rec.Code)
	}
	if respSessionCookie(rec) != nil {
		t.Fatal("no cookie may be set on failed login")
	}
}

func TestMiddleware_AcceptsCookie(t *testing.T) {
	e := newAuthTestServer(t)
	c := respSessionCookie(login(t, e, nil))
	rec := doReq(e, http.MethodGet, "/api/v1/auth/me", "", withCookie(c.Value))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body["username"] != "admin" || body["expires_at"] == nil {
		t.Fatalf("body = %v", body)
	}
}

func TestMiddleware_IgnoresBearerHeader(t *testing.T) {
	e := newAuthTestServer(t)
	tok := signedToken(t, time.Now().Add(time.Hour))
	rec := doReq(e, http.MethodGet, "/api/v1/auth/me", "", func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+tok)
	})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (Bearer must be ignored)", rec.Code)
	}
}

func TestMiddleware_RejectsExpiredOrGarbage(t *testing.T) {
	e := newAuthTestServer(t)
	for name, v := range map[string]string{
		"expired": signedToken(t, time.Now().Add(-time.Minute)),
		"garbage": "garbage",
	} {
		rec := doReq(e, http.MethodGet, "/api/v1/auth/me", "", withCookie(v))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want 401", name, rec.Code)
		}
	}
}

func TestLogout_ClearsCookie(t *testing.T) {
	e := newAuthTestServer(t)
	for name, mod := range map[string]func(*http.Request){
		"with cookie":    withCookie(respSessionCookie(login(t, e, nil)).Value),
		"invalid cookie": withCookie("garbage"),
		"no cookie":      nil,
	} {
		rec := doReq(e, http.MethodPost, "/api/v1/auth/logout", "", mod)
		if rec.Code != http.StatusNoContent {
			t.Errorf("%s: status = %d, want 204", name, rec.Code)
		}
		c := respSessionCookie(rec)
		if c == nil || c.MaxAge >= 0 || c.Value != "" || c.Path != "/api" || !c.HttpOnly {
			t.Errorf("%s: cookie not cleared: %+v", name, c)
		}
	}
}

func TestRefresh_ReissuesCookie(t *testing.T) {
	e := newAuthTestServer(t)
	c := respSessionCookie(login(t, e, nil))
	rec := doReq(e, http.MethodPost, "/api/v1/auth/refresh", "", withCookie(c.Value))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if nc := respSessionCookie(rec); nc == nil || nc.Value == "" {
		t.Fatal("refresh must set a new cookie")
	}
	if strings.Contains(rec.Body.String(), `"token"`) {
		t.Error("refresh body must not contain the token")
	}
}
