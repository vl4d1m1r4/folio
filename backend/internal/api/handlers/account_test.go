package handlers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v4"
	ptotp "github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"

	"folio/internal/db"
	"folio/internal/middleware"
	"folio/internal/models"
)

// newAccountTestEnv is newAuthTestEnv plus the /admin/account routes behind
// the cutoff-aware JWT middleware.
func newAccountTestEnv(t *testing.T) (*echo.Echo, *models.Repository) {
	t.Helper()
	e, repo := newAuthTestEnv(t)
	h := NewAuthHandler(repo, testJWTSecret)
	admin := e.Group("/api/v1/admin", middleware.JWTMiddleware(testJWTSecret, repo.AdminSessionCutoff))
	admin.GET("/account", h.GetAccount)
	admin.PUT("/account/password", h.ChangePassword)
	admin.POST("/account/2fa/setup", h.SetupTwoFactor)
	admin.POST("/account/2fa/enable", h.EnableTwoFactor)
	admin.POST("/account/2fa/recovery-codes", h.RegenerateRecoveryCodes)
	admin.POST("/account/2fa/disable", h.DisableTwoFactor)
	return e, repo
}

// oldSession signs a session token issued a minute ago, i.e. before any
// cutoff the endpoints under test store.
func oldSession(t *testing.T) string {
	t.Helper()
	claims := middleware.JWTClaims{Username: "admin", RegisteredClaims: jwt.RegisteredClaims{
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		IssuedAt:  jwt.NewNumericDate(time.Now().Add(-time.Minute)),
	}}
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(testJWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func account(e *echo.Echo, session string) (*httptest.ResponseRecorder, map[string]any) {
	rec := doReq(e, http.MethodGet, "/api/v1/admin/account", "", withCookie(session))
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec, body
}

func jsonBody(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func changePassword(e *echo.Echo, session, current, next string) *httptest.ResponseRecorder {
	return doReq(e, http.MethodPut, "/api/v1/admin/account/password",
		jsonBody(map[string]string{"current_password": current, "new_password": next}), withCookie(session))
}

func loginWith(e *echo.Echo, password string) *httptest.ResponseRecorder {
	return doReq(e, http.MethodPost, "/api/v1/auth/login",
		jsonBody(map[string]string{"username": "admin", "password": password}), nil)
}

func TestAccount_Get(t *testing.T) {
	e, _ := newAccountTestEnv(t)
	rec, body := account(e, oldSession(t))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body)
	}
	if body["username"] != "admin" || body["totp_enabled"] != false || body["recovery_codes_left"] != float64(0) {
		t.Errorf("body = %s", rec.Body)
	}
}

func TestAccount_ChangePasswordRejects(t *testing.T) {
	e, _ := newAccountTestEnv(t)
	s := oldSession(t)
	for _, tc := range []struct{ current, next, msg string }{
		{"wrong-pass", "brand-new-pass", "current password is incorrect"},
		{"secret-pass", "123456789", "new password must be at least 10 characters"},
		{"secret-pass", strings.Repeat("x", 73), "new password is too long"},
		{"secret-pass", "secret-pass", "new password must differ from the current one"},
	} {
		rec := changePassword(e, s, tc.current, tc.next)
		if rec.Code != http.StatusBadRequest || errorBody(rec) != tc.msg {
			t.Errorf("%q -> %q: status %d, body %s", tc.current, tc.next, rec.Code, rec.Body)
		}
		if respSessionCookie(rec) != nil {
			t.Errorf("%q -> %q: no session on failure", tc.current, tc.next)
		}
	}
	if rec := loginWith(e, "secret-pass"); rec.Code != http.StatusOK {
		t.Errorf("old password must still work, status %d", rec.Code)
	}
}

func TestAccount_ChangePasswordSuccess(t *testing.T) {
	e, _ := newAccountTestEnv(t)
	old := oldSession(t)
	rec := changePassword(e, old, "secret-pass", "brand-new-pass")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body)
	}
	fresh := respSessionCookie(rec)
	if fresh == nil || fresh.Value == "" || fresh.Path != "/api" || !fresh.HttpOnly {
		t.Fatalf("new session cookie = %+v", fresh)
	}
	if r, _ := account(e, old); r.Code != http.StatusUnauthorized {
		t.Errorf("old session: status %d, want 401", r.Code)
	}
	if r, _ := account(e, fresh.Value); r.Code != http.StatusOK {
		t.Errorf("new session: status %d, want 200", r.Code)
	}
	if r := loginWith(e, "brand-new-pass"); r.Code != http.StatusOK {
		t.Errorf("login with new password: status %d", r.Code)
	}
	if r := loginWith(e, "secret-pass"); r.Code != http.StatusUnauthorized {
		t.Errorf("login with old password: status %d", r.Code)
	}
}

type enabled struct {
	secret  string
	code    string // the code that confirmed the setup
	codes   []string
	session string // the re-issued session cookie
}

// setupAndEnable runs setup + enable with the right password and code.
func setupAndEnable(t *testing.T, e *echo.Echo, session string) enabled {
	t.Helper()
	rec := doReq(e, http.MethodPost, "/api/v1/admin/account/2fa/setup", "", withCookie(session))
	if rec.Code != http.StatusOK {
		t.Fatalf("setup: status %d, body %s", rec.Code, rec.Body)
	}
	var setup struct {
		Secret      string `json:"secret"`
		OtpauthURL  string `json:"otpauth_url"`
		QRPNGBase64 string `json:"qr_png_base64"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &setup)
	if setup.Secret == "" || !strings.HasPrefix(setup.OtpauthURL, "otpauth://totp/") {
		t.Fatalf("setup body = %s", rec.Body)
	}
	if png, err := base64.StdEncoding.DecodeString(setup.QRPNGBase64); err != nil || !strings.HasPrefix(string(png), "\x89PNG") {
		t.Fatalf("qr_png_base64 is not a PNG: %v", err)
	}

	code, _ := ptotp.GenerateCode(setup.Secret, time.Now())
	wrong := "000000"
	if wrong == code {
		wrong = "111111"
	}
	bad := enableReq(e, session, "secret-pass", wrong)
	if bad.Code != http.StatusBadRequest || errorBody(bad) != "invalid code" {
		t.Fatalf("enable with wrong code: status %d, body %s", bad.Code, bad.Body)
	}

	rec = enableReq(e, session, "secret-pass", code)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable: status %d, body %s", rec.Code, rec.Body)
	}
	var out struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.RecoveryCodes) != 10 {
		t.Fatalf("recovery codes = %v", out.RecoveryCodes)
	}
	fresh := respSessionCookie(rec)
	if fresh == nil || fresh.Value == "" || fresh.Path != "/api" || !fresh.HttpOnly {
		t.Fatalf("enable must re-issue the session, got %+v", fresh)
	}
	return enabled{secret: setup.Secret, code: code, codes: out.RecoveryCodes, session: fresh.Value}
}

func enableReq(e *echo.Echo, session, password, code string) *httptest.ResponseRecorder {
	return doReq(e, http.MethodPost, "/api/v1/admin/account/2fa/enable",
		jsonBody(map[string]string{"current_password": password, "code": code}), withCookie(session))
}

func TestAccount_SetupAndEnable(t *testing.T) {
	e, repo := newAccountTestEnv(t)
	if err := repo.SetSetting(context.Background(), "site", `{"name":"My Blog"}`); err != nil {
		t.Fatal(err)
	}
	old := oldSession(t)
	en := setupAndEnable(t, e, old)

	// Enabling signs out every other session; the acting browser keeps its new one.
	if r, _ := account(e, old); r.Code != http.StatusUnauthorized {
		t.Errorf("old session after enable: status %d, want 401", r.Code)
	}
	s := en.session
	rec, body := account(e, s)
	if rec.Code != http.StatusOK || body["totp_enabled"] != true || body["recovery_codes_left"] != float64(10) {
		t.Fatalf("account after enable: status %d, body %s", rec.Code, rec.Body)
	}

	// The code used to enable can't be replayed at login.
	if r := postCode(e, mfaLogin(t, e), en.code); r.Code != http.StatusUnauthorized {
		t.Errorf("setup code replayed at login: status %d", r.Code)
	}

	// Setup while enabled is refused, and enable has nothing pending.
	if r := doReq(e, http.MethodPost, "/api/v1/admin/account/2fa/setup", "", withCookie(s)); r.Code != http.StatusConflict || errorBody(r) != "2fa is already on" {
		t.Errorf("setup while on: status %d, body %s", r.Code, r.Body)
	}
	if r := enableReq(e, s, "secret-pass", en.code); r.Code != http.StatusConflict {
		t.Errorf("enable while on: status %d, body %s", r.Code, r.Body)
	}
}

func TestAccount_EnableNeedsPassword(t *testing.T) {
	e, repo := newAccountTestEnv(t)
	s := oldSession(t)
	if r := doReq(e, http.MethodPost, "/api/v1/admin/account/2fa/setup", "", withCookie(s)); r.Code != http.StatusOK {
		t.Fatalf("setup: status %d", r.Code)
	}
	u, _ := repo.GetAdminByUsername(context.Background(), "admin")
	code, _ := ptotp.GenerateCode(u.TOTPSecret, time.Now())
	for _, pw := range []string{"", "wrong-pass"} {
		r := enableReq(e, s, pw, code)
		if r.Code != http.StatusBadRequest || errorBody(r) != "current password is incorrect" {
			t.Errorf("password %q: status %d, body %s", pw, r.Code, r.Body)
		}
		if respSessionCookie(r) != nil {
			t.Errorf("password %q: no session on failure", pw)
		}
	}
	if u, _ := repo.GetAdminByUsername(context.Background(), "admin"); u.TOTPEnabled {
		t.Fatal("2fa turned on without the password")
	}
	// The code was not burnt by the refused attempts.
	if r := enableReq(e, s, "secret-pass", code); r.Code != http.StatusOK {
		t.Fatalf("enable with password: status %d, body %s", r.Code, r.Body)
	}
}

func TestAccount_ChangePasswordWith2FAOn(t *testing.T) {
	e, repo := newAccountTestEnv(t)
	enable2FA(t, repo)
	rec := changePassword(e, oldSession(t), "secret-pass", "brand-new-pass")
	if rec.Code != http.StatusNoContent || respSessionCookie(rec) == nil {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body)
	}
	if u, _ := repo.GetAdminByUsername(context.Background(), "admin"); !u.TOTPEnabled {
		t.Fatal("password change turned 2fa off")
	}
	if r := loginWith(e, "brand-new-pass"); r.Code != http.StatusOK || respCookie(r, middleware.MFACookie) == nil {
		t.Errorf("login with the new password should still ask for a code: status %d, body %s", r.Code, r.Body)
	}
}

func TestAccount_SetupUsesSiteName(t *testing.T) {
	for name, tc := range map[string]struct{ setting, want string }{
		"site name": {`{"name":"My Blog"}`, "issuer=My%20Blog"},
		"fallback":  {"", "issuer=Folio"},
	} {
		e, repo := newAccountTestEnv(t)
		if tc.setting != "" {
			if err := repo.SetSetting(context.Background(), "site", tc.setting); err != nil {
				t.Fatal(err)
			}
		}
		rec := doReq(e, http.MethodPost, "/api/v1/admin/account/2fa/setup", "", withCookie(oldSession(t)))
		var body map[string]string
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != http.StatusOK || !strings.Contains(body["otpauth_url"], tc.want) || !strings.Contains(body["otpauth_url"], "admin") {
			t.Errorf("%s: status %d, otpauth_url %q", name, rec.Code, body["otpauth_url"])
		}
	}
}

func TestAccount_EnableWithoutSetup(t *testing.T) {
	e, _ := newAccountTestEnv(t)
	rec := enableReq(e, oldSession(t), "secret-pass", "123456")
	if rec.Code != http.StatusConflict {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body)
	}
}

func TestAccount_Disable(t *testing.T) {
	e, repo := newAccountTestEnv(t)
	codes := enable2FA(t, repo)
	old := oldSession(t)
	url := "/api/v1/admin/account/2fa/disable"

	wrongPw := doReq(e, http.MethodPost, url, jsonBody(map[string]string{"password": "wrong-pass", "code": codes[0]}), withCookie(old))
	if wrongPw.Code != http.StatusBadRequest || errorBody(wrongPw) != "current password is incorrect" {
		t.Fatalf("wrong password: status %d, body %s", wrongPw.Code, wrongPw.Body)
	}
	wrongCode := doReq(e, http.MethodPost, url, jsonBody(map[string]string{"password": "secret-pass", "code": "NOPE-NOPE1"}), withCookie(old))
	if wrongCode.Code != http.StatusBadRequest || errorBody(wrongCode) != "invalid code" {
		t.Fatalf("wrong code: status %d, body %s", wrongCode.Code, wrongCode.Body)
	}

	rec := doReq(e, http.MethodPost, url, jsonBody(map[string]string{"password": "secret-pass", "code": codes[0]}), withCookie(old))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("disable: status %d, body %s", rec.Code, rec.Body)
	}
	fresh := respSessionCookie(rec)
	if fresh == nil || fresh.Value == "" {
		t.Fatal("no new session cookie")
	}
	if r, _ := account(e, old); r.Code != http.StatusUnauthorized {
		t.Errorf("old session: status %d, want 401", r.Code)
	}
	r, body := account(e, fresh.Value)
	if r.Code != http.StatusOK || body["totp_enabled"] != false || body["recovery_codes_left"] != float64(0) {
		t.Errorf("after disable: status %d, body %s", r.Code, r.Body)
	}
	// Login is one step again.
	if l := login(t, e, nil); respSessionCookie(l) == nil {
		t.Errorf("login after disable should issue a session: %s", l.Body)
	}
	// Disabling again is refused.
	again := doReq(e, http.MethodPost, url, jsonBody(map[string]string{"password": "secret-pass", "code": codes[1]}), withCookie(fresh.Value))
	if again.Code != http.StatusConflict {
		t.Errorf("disable while off: status %d, body %s", again.Code, again.Body)
	}
}

func TestAccount_RegenerateRecoveryCodes(t *testing.T) {
	e, repo := newAccountTestEnv(t)
	oldCodes := enable2FA(t, repo)
	s := oldSession(t)
	url := "/api/v1/admin/account/2fa/recovery-codes"

	bad := doReq(e, http.MethodPost, url, jsonBody(map[string]string{"password": "secret-pass", "code": "NOPE-NOPE1"}), withCookie(s))
	if bad.Code != http.StatusBadRequest || errorBody(bad) != "invalid code" {
		t.Fatalf("wrong code: status %d, body %s", bad.Code, bad.Body)
	}

	rec := doReq(e, http.MethodPost, url, jsonBody(map[string]string{"password": "secret-pass", "code": currentCode(t)}), withCookie(s))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body)
	}
	var out struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.RecoveryCodes) != 10 || out.RecoveryCodes[0] == oldCodes[0] {
		t.Fatalf("recovery codes = %v", out.RecoveryCodes)
	}
	if r, body := account(e, s); r.Code != http.StatusOK || body["recovery_codes_left"] != float64(10) {
		t.Errorf("account: status %d, body %s", r.Code, r.Body)
	}

	if r := postCode(e, mfaLogin(t, e), oldCodes[1]); r.Code != http.StatusUnauthorized {
		t.Errorf("old recovery code still works: status %d", r.Code)
	}
	if r := postCode(e, mfaLogin(t, e), out.RecoveryCodes[0]); r.Code != http.StatusOK {
		t.Errorf("new recovery code: status %d, body %s", r.Code, r.Body)
	}
}

// accountLimitEnv mounts the login and account routes on one AuthHandler,
// as main.go does, so the failure limiters are shared.
func accountLimitEnv(t *testing.T) (*echo.Echo, *models.Repository, *AuthHandler) {
	t.Helper()
	// A file database: concurrent requests use several connections, and
	// each connection to ":memory:" would be a separate, empty database.
	database, err := db.Open(filepath.Join(t.TempDir(), "auth.db"))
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
	e.POST("/api/v1/auth/login", h.Login)
	e.POST("/api/v1/auth/login/2fa", h.LoginTwoFactor)
	admin := e.Group("/api/v1/admin", middleware.JWTMiddleware(testJWTSecret, repo.AdminSessionCutoff))
	admin.PUT("/account/password", h.ChangePassword)
	admin.POST("/account/2fa/enable", h.EnableTwoFactor)
	admin.POST("/account/2fa/recovery-codes", h.RegenerateRecoveryCodes)
	admin.POST("/account/2fa/disable", h.DisableTwoFactor)
	return e, repo, h
}

func confirmReq(e *echo.Echo, session, path, password, code string) *httptest.ResponseRecorder {
	return doReq(e, http.MethodPost, "/api/v1/admin/account/2fa/"+path,
		jsonBody(map[string]string{"password": password, "code": code}), withCookie(session))
}

const msgTooMany = "too many attempts, try again later"

// Wrong codes on the account endpoints count against the per-username
// second-factor limit shared with login: after mfaMaxFails, even the right
// code gets 429, and login's second step is blocked too.
func TestAccount_WrongCodesAreLimited(t *testing.T) {
	e, repo, h := accountLimitEnv(t)
	codes := enable2FA(t, repo)
	s := oldSession(t)
	for i := 0; i < mfaMaxFails; i++ {
		if rec := confirmReq(e, s, "disable", "secret-pass", "NOPE-NOPE1"); rec.Code != http.StatusBadRequest {
			t.Fatalf("wrong code %d: status %d, body %s", i+1, rec.Code, rec.Body)
		}
	}
	rec := confirmReq(e, s, "disable", "secret-pass", codes[0])
	if rec.Code != http.StatusTooManyRequests || errorBody(rec) != msgTooMany {
		t.Fatalf("after %d wrong codes: status %d, body %s", mfaMaxFails, rec.Code, rec.Body)
	}
	if !h.mfaFails.Blocked("admin") {
		t.Fatal("login's second step should be blocked as well")
	}
	// The blocked attempt did not consume the recovery code or turn 2FA off.
	if u, _ := repo.GetAdminByUsername(context.Background(), "admin"); !u.TOTPEnabled {
		t.Fatal("2fa was turned off while blocked")
	}
	if n, _ := repo.CountRecoveryCodes(context.Background(), 1); n != len(codes) {
		t.Fatalf("recovery codes left = %d, want %d", n, len(codes))
	}
}

// Wrong current passwords count against a per-username limit: after
// mfaMaxFails, even the right password gets 429.
func TestAccount_WrongPasswordsAreLimited(t *testing.T) {
	e, repo, _ := accountLimitEnv(t)
	enable2FA(t, repo)
	s := oldSession(t)
	for i := 0; i < mfaMaxFails; i++ {
		if rec := changePassword(e, s, "wrong-pass", "brand-new-pass"); rec.Code != http.StatusBadRequest {
			t.Fatalf("wrong password %d: status %d, body %s", i+1, rec.Code, rec.Body)
		}
	}
	rec := changePassword(e, s, "secret-pass", "brand-new-pass")
	if rec.Code != http.StatusTooManyRequests || errorBody(rec) != msgTooMany {
		t.Fatalf("after %d wrong passwords: status %d, body %s", mfaMaxFails, rec.Code, rec.Body)
	}
	// Wrong passwords on the 2FA endpoints count too.
	if rec := confirmReq(e, s, "disable", "secret-pass", "NOPE-NOPE1"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("disable while password-blocked: status %d, body %s", rec.Code, rec.Body)
	}
}

// A success resets the failures it proved: a verified code resets the code
// count, a verified password the password count. A password change does not
// reset the code count, or a session holding the password could keep
// guessing codes by changing it in between.
func TestAccount_SuccessResetsLimit(t *testing.T) {
	e, repo, _ := accountLimitEnv(t)
	codes := enable2FA(t, repo)
	s := oldSession(t)
	for i := 0; i < mfaMaxFails-1; i++ {
		confirmReq(e, s, "recovery-codes", "secret-pass", "NOPE-NOPE1")
		changePassword(e, s, "wrong-pass", "brand-new-pass")
	}
	rec := confirmReq(e, s, "recovery-codes", "secret-pass", codes[0])
	if rec.Code != http.StatusOK {
		t.Fatalf("regenerate: status %d, body %s", rec.Code, rec.Body)
	}
	for i := 0; i < mfaMaxFails-1; i++ {
		if rec := confirmReq(e, s, "recovery-codes", "secret-pass", "NOPE-NOPE1"); rec.Code != http.StatusBadRequest {
			t.Fatalf("after reset, wrong code %d: status %d", i+1, rec.Code)
		}
		if rec := changePassword(e, s, "wrong-pass", "brand-new-pass"); rec.Code != http.StatusBadRequest {
			t.Fatalf("after reset, wrong password %d: status %d", i+1, rec.Code)
		}
	}
	// A password change resets the password count only.
	rec = changePassword(e, s, "secret-pass", "brand-new-pass")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("change password: status %d, body %s", rec.Code, rec.Body)
	}
	s = respSessionCookie(rec).Value
	if rec := changePassword(e, s, "wrong-pass", "another-new-pass"); rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong password after change: status %d", rec.Code)
	}
	if rec := confirmReq(e, s, "disable", "brand-new-pass", "NOPE-NOPE1"); rec.Code != http.StatusBadRequest {
		t.Fatalf("10th wrong code: status %d", rec.Code)
	}
	if rec := confirmReq(e, s, "disable", "brand-new-pass", "NOPE-NOPE1"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("11th code attempt: status %d, want 429", rec.Code)
	}
}

// admitted sends n requests at once and counts the answers that were not
// 429, i.e. the attempts that were actually checked (answered wrongStatus).
// Any other answer than 429, 500 or wrongStatus fails the test.
func admitted(t *testing.T, n, wrongStatus int, send func() *httptest.ResponseRecorder) int {
	t.Helper()
	var wg sync.WaitGroup
	var mu sync.Mutex
	got := 0
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			rec := send()
			mu.Lock()
			defer mu.Unlock()
			switch rec.Code {
			// 500: the recovery-code lookup can hit SQLITE_BUSY under this
			// burst (Folio's DB has no busy_timeout); nothing was checked
			// and the attempt is taken back.
			case http.StatusTooManyRequests, http.StatusInternalServerError:
			case wrongStatus:
				got++
			default:
				t.Errorf("status %d, body %s", rec.Code, rec.Body)
			}
		}()
	}
	close(start)
	wg.Wait()
	return got
}

// A burst of concurrent wrong guesses can't get past the per-username limit:
// every attempt is counted before it is checked.
func TestAccount_ConcurrentGuessesAreLimited(t *testing.T) {
	t.Run("codes", func(t *testing.T) {
		e, repo, _ := accountLimitEnv(t)
		enable2FA(t, repo)
		s := oldSession(t)
		if n := admitted(t, 50, http.StatusBadRequest, func() *httptest.ResponseRecorder {
			return confirmReq(e, s, "disable", "secret-pass", "NOPE-NOPE1")
		}); n > mfaMaxFails {
			t.Fatalf("%d wrong codes were checked, want at most %d", n, mfaMaxFails)
		}
	})
	t.Run("passwords", func(t *testing.T) {
		e, _, _ := accountLimitEnv(t)
		s := oldSession(t)
		if n := admitted(t, 50, http.StatusBadRequest, func() *httptest.ResponseRecorder {
			return changePassword(e, s, "wrong-pass", "brand-new-pass")
		}); n > mfaMaxFails {
			t.Fatalf("%d wrong passwords were checked, want at most %d", n, mfaMaxFails)
		}
	})
	t.Run("login", func(t *testing.T) {
		e, repo, _ := accountLimitEnv(t)
		enable2FA(t, repo)
		mfa := mfaLogin(t, e)
		if n := admitted(t, 50, http.StatusUnauthorized, func() *httptest.ResponseRecorder {
			return postCode(e, mfa, "NOPE-NOPE1")
		}); n > mfaMaxFails {
			t.Fatalf("%d wrong login codes were checked, want at most %d", n, mfaMaxFails)
		}
	})
}
