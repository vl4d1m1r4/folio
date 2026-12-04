package handlers

import (
	"net/http"
	"time"

	"folio/internal/middleware"
	"folio/internal/models"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v4"
	"golang.org/x/crypto/bcrypt"
)

type AuthHandler struct {
	repo      *models.Repository
	jwtSecret string
	tokenTTL  time.Duration
}

func NewAuthHandler(repo *models.Repository, jwtSecret string) *AuthHandler {
	return &AuthHandler{repo: repo, jwtSecret: jwtSecret, tokenTTL: 24 * time.Hour}
}

func (h *AuthHandler) generateToken(username string) (string, time.Time, error) {
	expiresAt := time.Now().UTC().Add(h.tokenTTL)
	claims := middleware.JWTClaims{
		Username: username,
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

	return h.issueSession(c, user.Username)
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
