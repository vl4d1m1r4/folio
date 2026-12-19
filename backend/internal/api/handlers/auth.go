package handlers

import (
	"context"
	"log"
	"net/http"
	"time"

	"folio/internal/middleware"
	"folio/internal/models"
	"folio/internal/totp"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v4"
	"golang.org/x/crypto/bcrypt"
)

type AuthHandler struct {
	repo      *models.Repository
	jwtSecret string
	tokenTTL  time.Duration
	// mfaFails counts wrong second-factor codes per username, at login and
	// on the account endpoints: one budget per secret, whichever endpoint
	// guesses it. Only a verified code resets it.
	mfaFails *middleware.FailureLimiter
	// pwFails counts wrong current passwords on the account endpoints per
	// username (same limits). Kept apart from mfaFails so that a password
	// change, which resets it, can't reset the code count.
	pwFails *middleware.FailureLimiter
}

// mfaTTL bounds the gap between the password step and the second factor.
const mfaTTL = 5 * time.Minute

const msgLoginExpired = "login expired, sign in again"

// At most mfaMaxFails wrong codes (and, on the account endpoints, wrong
// passwords) per username within mfaFailWindow; the IP rate limit alone
// would let a botnet guess on.
const (
	mfaMaxFails   = 10
	mfaFailWindow = 15 * time.Minute
)

func NewAuthHandler(repo *models.Repository, jwtSecret string) *AuthHandler {
	return &AuthHandler{
		repo:      repo,
		jwtSecret: jwtSecret,
		tokenTTL:  24 * time.Hour,
		mfaFails:  middleware.NewFailureLimiter(mfaMaxFails, mfaFailWindow),
		pwFails:   middleware.NewFailureLimiter(mfaMaxFails, mfaFailWindow),
	}
}

func (h *AuthHandler) generateToken(username string) (string, time.Time, error) {
	return h.signToken(username, "", h.tokenTTL)
}

func (h *AuthHandler) signToken(username, purpose string, ttl time.Duration) (string, time.Time, error) {
	expiresAt := time.Now().UTC().Add(ttl)
	claims := middleware.JWTClaims{
		Username: username,
		Purpose:  purpose,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			IssuedAt:  jwt.NewNumericDate(time.Now().UTC()),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString([]byte(h.jwtSecret))
	return signed, expiresAt, err
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// loginResponse deliberately omits the token: it travels only in the
// HttpOnly session cookie.
type loginResponse struct {
	ExpiresAt time.Time `json:"expires_at"`
}

type meResponse struct {
	Username  string    `json:"username"`
	ExpiresAt time.Time `json:"expires_at"`
}

// sessionCookie builds the folio_session cookie. Secure follows the request
// scheme (Echo honours X-Forwarded-Proto from Caddy / Kamal Proxy), so plain
// HTTP dev and proxy-less deploys keep working.
func sessionCookie(c echo.Context, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     middleware.SessionCookie,
		Value:    value,
		Path:     "/api",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   c.Scheme() == "https",
		SameSite: http.SameSiteStrictMode,
	}
}

// mfaCookie builds the folio_mfa cookie: same attributes as folio_session but
// scoped to /api/v1/auth, so it only reaches the login endpoints.
func mfaCookie(c echo.Context, value string, maxAge int) *http.Cookie {
	ck := sessionCookie(c, value, maxAge)
	ck.Name = middleware.MFACookie
	ck.Path = "/api/v1/auth"
	return ck
}

func (h *AuthHandler) issueSession(c echo.Context, username string) error {
	signed, expiresAt, err := h.generateToken(username)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "could not generate token")
	}
	c.SetCookie(sessionCookie(c, signed, int(h.tokenTTL.Seconds())))
	return c.JSON(http.StatusOK, loginResponse{ExpiresAt: expiresAt})
}

// Login — POST /api/v1/auth/login
func (h *AuthHandler) Login(c echo.Context) error {
	var req loginRequest
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request")
	}

	user, err := h.repo.GetAdminByUsername(c.Request().Context(), req.Username)

	// Always run bcrypt to prevent timing-based username enumeration.
	var hashToCompare []byte
	if err != nil || user == nil {
		hashToCompare = []byte("$2a$12$invalidhashplaceholderXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX")
	} else {
		hashToCompare = []byte(user.PasswordHash)
	}
	compareErr := bcrypt.CompareHashAndPassword(hashToCompare, []byte(req.Password))

	if err != nil || user == nil || compareErr != nil {
		return respondError(c, http.StatusUnauthorized, "invalid credentials")
	}

	if user.TOTPEnabled {
		signed, _, err := h.signToken(user.Username, middleware.PurposeMFA, mfaTTL)
		if err != nil {
			return respondError(c, http.StatusInternalServerError, "could not generate token")
		}
		c.SetCookie(mfaCookie(c, signed, int(mfaTTL.Seconds())))
		return c.JSON(http.StatusOK, map[string]bool{"mfa_required": true})
	}

	return h.issueSession(c, user.Username)
}

// pendingMFAUser validates the folio_mfa cookie and returns its 2FA-enabled
// user, or nil when the pending login is missing, invalid or stale.
func (h *AuthHandler) pendingMFAUser(c echo.Context) (*models.AdminUser, error) {
	cookie, err := c.Cookie(middleware.MFACookie)
	if err != nil || cookie.Value == "" {
		return nil, nil
	}
	claims := new(middleware.JWTClaims)
	token, err := jwt.ParseWithClaims(cookie.Value, claims, func(t *jwt.Token) (interface{}, error) {
		return []byte(h.jwtSecret), nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil || !token.Valid || claims.Purpose != middleware.PurposeMFA {
		return nil, nil
	}
	u, err := h.repo.GetAdminByUsername(c.Request().Context(), claims.Username)
	if err != nil {
		log.Printf("login 2fa: look up %q: %v", claims.Username, err)
		return nil, err
	}
	if u == nil {
		return nil, nil
	}
	if !u.TOTPEnabled {
		return nil, nil
	}
	// A password change or 2FA reset after the password step voids it.
	if u.SessionsValidAfter != nil && (claims.IssuedAt == nil || claims.IssuedAt.Time.Before(*u.SessionsValidAfter)) {
		return nil, nil
	}
	return u, nil
}

// checkSecondFactor accepts a current TOTP code (each time step once) or an
// unused recovery code, consuming it.
func (h *AuthHandler) checkSecondFactor(ctx context.Context, u *models.AdminUser, code string) (bool, error) {
	if totp.LooksLikeTOTP(code) {
		step, ok := totp.Verify(u.TOTPSecret, code, time.Now())
		if !ok {
			return false, nil
		}
		return h.repo.AdvanceTOTPStep(ctx, u.ID, step)
	}
	return h.repo.UseRecoveryCode(ctx, u.ID, totp.HashRecoveryCode(code))
}

type twoFactorRequest struct {
	Code string `json:"code"`
}

// LoginTwoFactor — POST /api/v1/auth/login/2fa
// Second login step: trades the folio_mfa cookie plus a TOTP or recovery code
// for a session. A wrong code leaves the pending cookie valid until it expires.
func (h *AuthHandler) LoginTwoFactor(c echo.Context) error {
	u, err := h.pendingMFAUser(c)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	if u == nil {
		return respondError(c, http.StatusUnauthorized, msgLoginExpired)
	}
	// Counted before the code is checked (atomically, so a concurrent burst
	// can't all pass), and a blocked guess can't burn a valid code.
	if !h.mfaFails.Begin(u.Username) {
		return respondError(c, http.StatusTooManyRequests, msgTooManyAttempts)
	}
	var req twoFactorRequest
	if err := c.Bind(&req); err != nil {
		h.mfaFails.Forgive(u.Username)
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	ok, err := h.checkSecondFactor(c.Request().Context(), u, req.Code)
	if err != nil {
		h.mfaFails.Forgive(u.Username)
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	if !ok {
		return respondError(c, http.StatusUnauthorized, "invalid code")
	}
	h.mfaFails.Reset(u.Username)
	c.SetCookie(mfaCookie(c, "", -1))
	return h.issueSession(c, u.Username)
}

// Refresh — POST /api/v1/auth/refresh
func (h *AuthHandler) Refresh(c echo.Context) error {
	claims, ok := c.Get("user").(*middleware.JWTClaims)
	if !ok || claims == nil {
		return respondError(c, http.StatusUnauthorized, "unauthorized")
	}
	return h.issueSession(c, claims.Username)
}

// Me — GET /api/v1/auth/me
// Lets the admin learn whether its session cookie is valid (JS can't read it).
func (h *AuthHandler) Me(c echo.Context) error {
	claims, ok := c.Get("user").(*middleware.JWTClaims)
	if !ok || claims == nil {
		return respondError(c, http.StatusUnauthorized, "unauthorized")
	}
	var exp time.Time
	if claims.ExpiresAt != nil {
		exp = claims.ExpiresAt.Time
	}
	return c.JSON(http.StatusOK, meResponse{Username: claims.Username, ExpiresAt: exp})
}

// Logout — POST /api/v1/auth/logout
// Clears the session cookie. Needs no valid session, so a stale cookie can
// always be removed.
func (h *AuthHandler) Logout(c echo.Context) error {
	c.SetCookie(sessionCookie(c, "", -1))
	return c.NoContent(http.StatusNoContent)
}
