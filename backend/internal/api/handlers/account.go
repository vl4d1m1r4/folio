package handlers

import (
	"encoding/base64"
	"net/http"
	"time"
	"unicode/utf8"

	"folio/internal/middleware"
	"folio/internal/models"
	"folio/internal/totp"

	"github.com/labstack/echo/v4"
	"golang.org/x/crypto/bcrypt"
)

// Account endpoints for the signed-in admin. A wrong password or code is a
// 400, never a 401: the admin client treats 401 as "session gone" and
// redirects to the login page.

const (
	msgWrongPassword   = "current password is incorrect"
	msgInvalidCode     = "invalid code"
	msgTooManyAttempts = "too many attempts, try again later"
	msg2FAAlreadyOn    = "2fa is already on"
	msg2FAOff          = "2fa is off"
	msgNo2FAPending    = "no 2fa setup in progress"
	msg2FASetupChanged = "2fa setup changed, start again"
	minPasswordLength  = 10
	maxPasswordBytes   = 72 // bcrypt rejects longer input
)

// currentAdmin loads the admin named in the session claims. On a nil user the
// error response is already written: return the second value as is.
func (h *AuthHandler) currentAdmin(c echo.Context) (*models.AdminUser, error) {
	claims, ok := c.Get("user").(*middleware.JWTClaims)
	if !ok || claims == nil {
		return nil, respondError(c, http.StatusUnauthorized, "unauthorized")
	}
	u, err := h.repo.GetAdminByUsername(c.Request().Context(), claims.Username)
	if err != nil {
		return nil, respondError(c, http.StatusInternalServerError, "internal error")
	}
	if u == nil {
		return nil, respondError(c, http.StatusUnauthorized, "unauthorized")
	}
	return u, nil
}

// setFreshSession sets a new folio_session (iat >= the cutoff just stored),
// so the acting browser stays signed in.
func (h *AuthHandler) setFreshSession(c echo.Context, username string) error {
	signed, _, err := h.generateToken(username)
	if err != nil {
		return err
	}
	c.SetCookie(sessionCookie(c, signed, int(h.tokenTTL.Seconds())))
	return nil
}

// reissueSession sets a fresh session and answers 204.
func (h *AuthHandler) reissueSession(c echo.Context, username string) error {
	if err := h.setFreshSession(c, username); err != nil {
		return respondError(c, http.StatusInternalServerError, "could not generate token")
	}
	return c.NoContent(http.StatusNoContent)
}

func passwordMatches(u *models.AdminUser, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) == nil
}

// beginAttempt counts this request against u's password failures and, with
// codes, its second-factor failures (shared with login) before anything is
// verified, so concurrent guesses can't all slip past the limit and a
// blocked guess can't burn a valid code. It returns false, counting nothing,
// when either is used up. A verified password or code then resets its own
// count (pwFails.Reset / mfaFails.Reset); one that was never checked is
// taken back with Forgive.
func (h *AuthHandler) beginAttempt(u *models.AdminUser, codes bool) bool {
	if !h.pwFails.Begin(u.Username) {
		return false
	}
	if codes && !h.mfaFails.Begin(u.Username) {
		h.pwFails.Forgive(u.Username)
		return false
	}
	return true
}

// forgiveAttempt takes back what beginAttempt counted, for a request that
// was refused before anything was checked.
func (h *AuthHandler) forgiveAttempt(u *models.AdminUser, codes bool) {
	h.pwFails.Forgive(u.Username)
	if codes {
		h.mfaFails.Forgive(u.Username)
	}
}

type accountResponse struct {
	Username          string `json:"username"`
	TOTPEnabled       bool   `json:"totp_enabled"`
	RecoveryCodesLeft int    `json:"recovery_codes_left"`
}

// GetAccount — GET /api/v1/admin/account
func (h *AuthHandler) GetAccount(c echo.Context) error {
	u, err := h.currentAdmin(c)
	if u == nil {
		return err
	}
	left := 0
	if u.TOTPEnabled {
		if left, err = h.repo.CountRecoveryCodes(c.Request().Context(), u.ID); err != nil {
			return respondError(c, http.StatusInternalServerError, "internal error")
		}
	}
	return c.JSON(http.StatusOK, accountResponse{Username: u.Username, TOTPEnabled: u.TOTPEnabled, RecoveryCodesLeft: left})
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

// ChangePassword — PUT /api/v1/admin/account/password
// Cuts every other session; the acting browser gets a new cookie.
func (h *AuthHandler) ChangePassword(c echo.Context) error {
	u, err := h.currentAdmin(c)
	if u == nil {
		return err
	}
	if !h.beginAttempt(u, false) {
		return respondError(c, http.StatusTooManyRequests, msgTooManyAttempts)
	}
	var req changePasswordRequest
	if err := c.Bind(&req); err != nil {
		h.forgiveAttempt(u, false)
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	if !passwordMatches(u, req.CurrentPassword) {
		return respondError(c, http.StatusBadRequest, msgWrongPassword)
	}
	h.pwFails.Reset(u.Username)
	switch {
	case utf8.RuneCountInString(req.NewPassword) < minPasswordLength:
		return respondError(c, http.StatusBadRequest, "new password must be at least 10 characters")
	case len(req.NewPassword) > maxPasswordBytes:
		return respondError(c, http.StatusBadRequest, "new password is too long")
	case req.NewPassword == req.CurrentPassword:
		return respondError(c, http.StatusBadRequest, "new password must differ from the current one")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	now := time.Now().UTC().Truncate(time.Second)
	if err := h.repo.UpdateAdminPassword(c.Request().Context(), u.ID, string(hash), now); err != nil {
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	return h.reissueSession(c, u.Username)
}

type twoFactorSetupResponse struct {
	Secret      string `json:"secret"`
	OtpauthURL  string `json:"otpauth_url"`
	QRPNGBase64 string `json:"qr_png_base64"`
}

// SetupTwoFactor — POST /api/v1/admin/account/2fa/setup
// Stores a new pending secret (replacing any earlier pending one); 2FA stays
// off until EnableTwoFactor confirms a code.
func (h *AuthHandler) SetupTwoFactor(c echo.Context) error {
	u, err := h.currentAdmin(c)
	if u == nil {
		return err
	}
	if u.TOTPEnabled {
		return respondError(c, http.StatusConflict, msg2FAAlreadyOn)
	}
	ctx := c.Request().Context()
	issuer := siteSetting(ctx, h.repo).Name
	if issuer == "" {
		issuer = "Folio"
	}
	secret, url, png, err := totp.NewSecret(issuer, u.Username)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	if err := h.repo.SetAdminTOTPPending(ctx, u.ID, secret); err != nil {
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	return c.JSON(http.StatusOK, twoFactorSetupResponse{
		Secret:      secret,
		OtpauthURL:  url,
		QRPNGBase64: base64.StdEncoding.EncodeToString(png),
	})
}

type recoveryCodesResponse struct {
	RecoveryCodes []string `json:"recovery_codes"`
}

type enableTwoFactorRequest struct {
	CurrentPassword string `json:"current_password"`
	Code            string `json:"code"`
}

// EnableTwoFactor — POST /api/v1/admin/account/2fa/enable
// Confirms the pending secret with the current password and a current code,
// cuts every other session (the acting browser gets a new cookie) and returns
// the recovery codes, shown once.
func (h *AuthHandler) EnableTwoFactor(c echo.Context) error {
	u, err := h.currentAdmin(c)
	if u == nil {
		return err
	}
	if u.TOTPEnabled {
		return respondError(c, http.StatusConflict, msg2FAAlreadyOn)
	}
	if u.TOTPSecret == "" {
		return respondError(c, http.StatusConflict, msgNo2FAPending)
	}
	if !h.beginAttempt(u, true) {
		return respondError(c, http.StatusTooManyRequests, msgTooManyAttempts)
	}
	var req enableTwoFactorRequest
	if err := c.Bind(&req); err != nil {
		h.forgiveAttempt(u, true)
		return respondError(c, http.StatusBadRequest, "invalid request")
	}
	// A leftover or stolen session must not enroll its own authenticator.
	if !passwordMatches(u, req.CurrentPassword) {
		h.mfaFails.Forgive(u.Username) // the code was not checked
		return respondError(c, http.StatusBadRequest, msgWrongPassword)
	}
	h.pwFails.Reset(u.Username)
	step, ok := totp.Verify(u.TOTPSecret, req.Code, time.Now())
	if !ok {
		return respondError(c, http.StatusBadRequest, msgInvalidCode)
	}
	h.mfaFails.Reset(u.Username)
	display, hashes, err := totp.NewRecoveryCodes()
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	// One transaction: turn on only if the secret just checked is still the
	// pending one, and burn the setup code's step so it can't be replayed.
	now := time.Now().UTC().Truncate(time.Second)
	ok, err = h.repo.EnableAdminTOTP(c.Request().Context(), u.ID, u.TOTPSecret, step, hashes, now)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	if !ok {
		return respondError(c, http.StatusConflict, msg2FASetupChanged)
	}
	if err := h.setFreshSession(c, u.Username); err != nil {
		return respondError(c, http.StatusInternalServerError, "could not generate token")
	}
	return c.JSON(http.StatusOK, recoveryCodesResponse{RecoveryCodes: display})
}

type passwordAndCodeRequest struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

// confirmPasswordAndCode re-authenticates a 2FA-enabled admin with the
// password plus a TOTP or recovery code (consuming it). Wrong ones count
// against the per-username limits; once blocked it answers 429 before
// checking anything. On false the error
// response is already written: return the second value as is.
func (h *AuthHandler) confirmPasswordAndCode(c echo.Context, u *models.AdminUser) (bool, error) {
	if !u.TOTPEnabled {
		return false, respondError(c, http.StatusConflict, msg2FAOff)
	}
	if !h.beginAttempt(u, true) {
		return false, respondError(c, http.StatusTooManyRequests, msgTooManyAttempts)
	}
	var req passwordAndCodeRequest
	if err := c.Bind(&req); err != nil {
		h.forgiveAttempt(u, true)
		return false, respondError(c, http.StatusBadRequest, "invalid request")
	}
	if !passwordMatches(u, req.Password) {
		h.mfaFails.Forgive(u.Username) // the code was not checked
		return false, respondError(c, http.StatusBadRequest, msgWrongPassword)
	}
	h.pwFails.Reset(u.Username)
	ok, err := h.checkSecondFactor(c.Request().Context(), u, req.Code)
	if err != nil {
		h.mfaFails.Forgive(u.Username)
		return false, respondError(c, http.StatusInternalServerError, "internal error")
	}
	if !ok {
		return false, respondError(c, http.StatusBadRequest, msgInvalidCode)
	}
	h.mfaFails.Reset(u.Username)
	return true, nil
}

// RegenerateRecoveryCodes — POST /api/v1/admin/account/2fa/recovery-codes
// Replaces every recovery code with a new set.
func (h *AuthHandler) RegenerateRecoveryCodes(c echo.Context) error {
	u, err := h.currentAdmin(c)
	if u == nil {
		return err
	}
	if ok, err := h.confirmPasswordAndCode(c, u); !ok {
		return err
	}
	display, hashes, err := totp.NewRecoveryCodes()
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	if err := h.repo.ReplaceRecoveryCodes(c.Request().Context(), u.ID, hashes); err != nil {
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	return c.JSON(http.StatusOK, recoveryCodesResponse{RecoveryCodes: display})
}

// DisableTwoFactor — POST /api/v1/admin/account/2fa/disable
// Turns 2FA off and cuts every other session; the acting browser gets a new
// cookie.
func (h *AuthHandler) DisableTwoFactor(c echo.Context) error {
	u, err := h.currentAdmin(c)
	if u == nil {
		return err
	}
	if ok, err := h.confirmPasswordAndCode(c, u); !ok {
		return err
	}
	now := time.Now().UTC().Truncate(time.Second)
	if err := h.repo.DisableAdminTOTP(c.Request().Context(), u.ID, now); err != nil {
		return respondError(c, http.StatusInternalServerError, "internal error")
	}
	return h.reissueSession(c, u.Username)
}
