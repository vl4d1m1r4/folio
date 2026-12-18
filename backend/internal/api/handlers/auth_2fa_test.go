package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v4"
	ptotp "github.com/pquerna/otp/totp"

	"folio/internal/middleware"
	"folio/internal/models"
	"folio/internal/totp"
)

const test2FASecret = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"

// enable2FA turns on 2FA for "admin" with test2FASecret and returns the
// display recovery codes.
func enable2FA(t *testing.T, repo *models.Repository) []string {
	t.Helper()
	ctx := context.Background()
	u, err := repo.GetAdminByUsername(ctx, "admin")
	if err != nil || u == nil {
		t.Fatalf("get admin: %v", err)
	}
	if err := repo.SetAdminTOTPPending(ctx, u.ID, test2FASecret); err != nil {
		t.Fatal(err)
	}
	display, hashes, err := totp.NewRecoveryCodes()
	if err != nil {
		t.Fatal(err)
	}
	// Cutoff long ago, so sessions signed by the tests stay valid.
	if ok, err := repo.EnableAdminTOTP(ctx, u.ID, test2FASecret, 0, hashes, time.Unix(0, 0)); err != nil || !ok {
		t.Fatalf("enable: %v %v", ok, err)
	}
	return display
}

func currentCode(t *testing.T) string {
	t.Helper()
	code, err := ptotp.GenerateCode(test2FASecret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func respCookie(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func withMFACookie(value string) func(*http.Request) {
	return func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: middleware.MFACookie, Value: value})
	}
}

// mfaLogin runs the password step and returns the folio_mfa cookie value.
func mfaLogin(t *testing.T, e *echo.Echo) string {
	t.Helper()
	rec := login(t, e, nil)
	c := respCookie(rec, middleware.MFACookie)
	if rec.Code != http.StatusOK || c == nil || c.Value == "" {
		t.Fatalf("password step: status %d, mfa cookie %+v", rec.Code, c)
	}
	return c.Value
}

func postCode(e *echo.Echo, mfa, code string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]string{"code": code})
	var mod func(*http.Request)
	if mfa != "" {
		mod = withMFACookie(mfa)
	}
	return doReq(e, http.MethodPost, "/api/v1/auth/login/2fa", string(body), mod)
}

func errorBody(rec *httptest.ResponseRecorder) string {
	var body map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return body["error"]
}

func TestLogin_2FAOff_IssuesSession(t *testing.T) {
	e := newAuthTestServer(t)
	rec := login(t, e, nil)
	if rec.Code != http.StatusOK || respSessionCookie(rec) == nil {
		t.Fatalf("status %d, session cookie %v", rec.Code, respSessionCookie(rec))
	}
	if respCookie(rec, middleware.MFACookie) != nil {
		t.Error("no mfa cookie when 2FA is off")
	}
	if !strings.Contains(rec.Body.String(), "expires_at") || strings.Contains(rec.Body.String(), "mfa_required") {
		t.Errorf("body = %s", rec.Body)
	}
}

func TestLogin_2FAOn_RequiresSecondStep(t *testing.T) {
	e, repo := newAuthTestEnv(t)
	enable2FA(t, repo)
	rec := login(t, e, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body["mfa_required"] != true || len(body) != 1 {
		t.Errorf("body = %s, want {\"mfa_required\":true}", rec.Body)
	}
	if respSessionCookie(rec) != nil {
		t.Error("no session cookie before the second factor")
	}
	c := respCookie(rec, middleware.MFACookie)
	if c == nil || c.Value == "" {
		t.Fatal("no mfa cookie")
	}
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/api/v1/auth" || c.MaxAge != 300 || c.Secure {
		t.Errorf("mfa cookie attrs = HttpOnly:%v SameSite:%v Path:%q MaxAge:%d Secure:%v", c.HttpOnly, c.SameSite, c.Path, c.MaxAge, c.Secure)
	}

	// The pending token never works as a session.
	me := doReq(e, http.MethodGet, "/api/v1/auth/me", "", withCookie(c.Value))
	if me.Code != http.StatusUnauthorized {
		t.Errorf("mfa token as session: status = %d, want 401", me.Code)
	}
}

func TestLogin_2FAOn_SecureBehindTLSProxy(t *testing.T) {
	e, repo := newAuthTestEnv(t)
	enable2FA(t, repo)
	rec := login(t, e, func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "https") })
	if c := respCookie(rec, middleware.MFACookie); c == nil || !c.Secure {
		t.Fatalf("mfa cookie should be Secure behind a TLS proxy, got %+v", c)
	}
}

func TestLoginTwoFactor_ValidTOTP(t *testing.T) {
	e, repo := newAuthTestEnv(t)
	enable2FA(t, repo)
	code := currentCode(t)

	rec := postCode(e, mfaLogin(t, e), code)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	s := respSessionCookie(rec)
	if s == nil || s.Value == "" || s.Path != "/api" {
		t.Fatalf("session cookie = %+v", s)
	}
	if !strings.Contains(rec.Body.String(), "expires_at") {
		t.Errorf("body = %s", rec.Body)
	}
	if m := respCookie(rec, middleware.MFACookie); m == nil || m.MaxAge >= 0 || m.Path != "/api/v1/auth" {
		t.Errorf("mfa cookie not cleared: %+v", m)
	}
	if me := doReq(e, http.MethodGet, "/api/v1/auth/me", "", withCookie(s.Value)); me.Code != http.StatusOK {
		t.Errorf("session from 2FA login: /me status = %d", me.Code)
	}

	// Replaying the same code with a fresh pending login fails.
	again := postCode(e, mfaLogin(t, e), code)
	if again.Code != http.StatusUnauthorized || errorBody(again) != "invalid code" {
		t.Fatalf("replay: status %d, body %s", again.Code, again.Body)
	}
	if respSessionCookie(again) != nil {
		t.Error("replay must not set a session")
	}
}

func TestLoginTwoFactor_RecoveryCode(t *testing.T) {
	e, repo := newAuthTestEnv(t)
	codes := enable2FA(t, repo)
	typed := strings.ToLower(strings.ReplaceAll(codes[0], "-", ""))

	rec := postCode(e, mfaLogin(t, e), typed)
	if rec.Code != http.StatusOK || respSessionCookie(rec) == nil {
		t.Fatalf("recovery code: status %d, body %s", rec.Code, rec.Body)
	}

	again := postCode(e, mfaLogin(t, e), codes[0])
	if again.Code != http.StatusUnauthorized || errorBody(again) != "invalid code" {
		t.Fatalf("reused recovery code: status %d, body %s", again.Code, again.Body)
	}
}

func TestLoginTwoFactor_WrongCodeKeepsPending(t *testing.T) {
	e, repo := newAuthTestEnv(t)
	enable2FA(t, repo)
	mfa := mfaLogin(t, e)

	wrong := "000000"
	if wrong == currentCode(t) {
		wrong = "111111"
	}
	for _, code := range []string{wrong, "NOPE-NOPE1", ""} {
		rec := postCode(e, mfa, code)
		if rec.Code != http.StatusUnauthorized || errorBody(rec) != "invalid code" {
			t.Errorf("code %q: status %d, body %s", code, rec.Code, rec.Body)
		}
		if respCookie(rec, middleware.MFACookie) != nil || respSessionCookie(rec) != nil {
			t.Errorf("code %q: cookies must not change on a wrong code", code)
		}
	}

	// The same pending cookie still works with the right code.
	if rec := postCode(e, mfa, currentCode(t)); rec.Code != http.StatusOK {
		t.Fatalf("right code after wrong ones: status %d, body %s", rec.Code, rec.Body)
	}
}

func signedMFAToken(t *testing.T, purpose string, exp time.Time) string {
	t.Helper()
	claims := middleware.JWTClaims{Username: "admin", Purpose: purpose, RegisteredClaims: jwt.RegisteredClaims{
		ExpiresAt: jwt.NewNumericDate(exp),
		IssuedAt:  jwt.NewNumericDate(time.Now()),
	}}
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(testJWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestLoginTwoFactor_MissingOrInvalidPending(t *testing.T) {
	e, repo := newAuthTestEnv(t)
	enable2FA(t, repo)
	for name, mfa := range map[string]string{
		"missing":       "",
		"expired":       signedMFAToken(t, middleware.PurposeMFA, time.Now().Add(-time.Minute)),
		"garbage":       "garbage",
		"session token": signedMFAToken(t, "", time.Now().Add(time.Hour)),
	} {
		rec := postCode(e, mfa, currentCode(t))
		if rec.Code != http.StatusUnauthorized || rec.Body.String() != "{\"error\":\"login expired, sign in again\"}\n" {
			t.Errorf("%s: status %d, body %q", name, rec.Code, rec.Body)
		}
		if respSessionCookie(rec) != nil {
			t.Errorf("%s: no session may be issued", name)
		}
	}
}

func TestLoginTwoFactor_PendingVoidedByAccountChange(t *testing.T) {
	ctx := context.Background()
	for name, change := range map[string]func(*models.Repository, int64) error{
		"password changed": func(r *models.Repository, id int64) error {
			return r.UpdateAdminPassword(ctx, id, "x", time.Now().Add(2*time.Second))
		},
		"2fa disabled": func(r *models.Repository, id int64) error {
			return r.DisableAdminTOTP(ctx, id, time.Now().Add(-time.Hour))
		},
	} {
		e, repo := newAuthTestEnv(t)
		enable2FA(t, repo)
		mfa := mfaLogin(t, e)
		u, _ := repo.GetAdminByUsername(ctx, "admin")
		if err := change(repo, u.ID); err != nil {
			t.Fatal(err)
		}
		rec := postCode(e, mfa, currentCode(t))
		if rec.Code != http.StatusUnauthorized || errorBody(rec) != "login expired, sign in again" {
			t.Errorf("%s: status %d, body %s", name, rec.Code, rec.Body)
		}
	}
}

func TestLoginTwoFactor_SpacedCode(t *testing.T) {
	e, repo := newAuthTestEnv(t)
	enable2FA(t, repo)
	code := currentCode(t)
	rec := postCode(e, mfaLogin(t, e), " "+code[:3]+" "+code[3:]+" ")
	if rec.Code != http.StatusOK || respSessionCookie(rec) == nil {
		t.Fatalf("spaced code: status %d, body %s", rec.Code, rec.Body)
	}
}

func TestLogin_PendingSetupStaysSingleStep(t *testing.T) {
	e, repo := newAuthTestEnv(t)
	u, _ := repo.GetAdminByUsername(context.Background(), "admin")
	if err := repo.SetAdminTOTPPending(context.Background(), u.ID, test2FASecret); err != nil {
		t.Fatal(err)
	}
	rec := login(t, e, nil)
	if rec.Code != http.StatusOK || respSessionCookie(rec) == nil || respCookie(rec, middleware.MFACookie) != nil {
		t.Fatalf("status %d, body %s: want a session and no mfa cookie", rec.Code, rec.Body)
	}
}

func TestLoginTwoFactor_AttemptLimit(t *testing.T) {
	e, repo := newAuthTestEnv(t)
	enable2FA(t, repo)
	wrong := "000000"
	if wrong == currentCode(t) {
		wrong = "111111"
	}
	// Fresh pending logins don't reset the count: it is kept per username.
	for i := 0; i < 10; i++ {
		rec := postCode(e, mfaLogin(t, e), wrong)
		if rec.Code != http.StatusUnauthorized || errorBody(rec) != "invalid code" {
			t.Fatalf("attempt %d: status %d, body %s", i+1, rec.Code, rec.Body)
		}
	}
	// The 11th attempt is refused before the code is checked, right or not.
	rec := postCode(e, mfaLogin(t, e), currentCode(t))
	if rec.Code != http.StatusTooManyRequests || rec.Body.String() != "{\"error\":\"too many attempts, try again later\"}\n" {
		t.Fatalf("over the limit: status %d, body %q", rec.Code, rec.Body)
	}
	if respSessionCookie(rec) != nil {
		t.Fatal("no session over the limit")
	}
	// The right code was not consumed by the refused attempt.
	u, _ := repo.GetAdminByUsername(context.Background(), "admin")
	if u.TOTPLastStep != 0 {
		t.Fatalf("code checked while limited: last step %d", u.TOTPLastStep)
	}
}

func TestLoginTwoFactor_SuccessResetsAttempts(t *testing.T) {
	e, repo := newAuthTestEnv(t)
	codes := enable2FA(t, repo)
	for i := 0; i < 9; i++ {
		postCode(e, mfaLogin(t, e), "NOPE-NOPE1")
	}
	if rec := postCode(e, mfaLogin(t, e), codes[0]); rec.Code != http.StatusOK {
		t.Fatalf("recovery code: status %d, body %s", rec.Code, rec.Body)
	}
	for i := 0; i < 9; i++ {
		postCode(e, mfaLogin(t, e), "NOPE-NOPE1")
	}
	if rec := postCode(e, mfaLogin(t, e), codes[1]); rec.Code != http.StatusOK {
		t.Fatalf("after reset: status %d, body %s", rec.Code, rec.Body)
	}
}
