package middleware

import (
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strings"

	"github.com/labstack/echo/v4"
)

// TurnstileVerifyURL is Cloudflare Turnstile's server-side verification endpoint.
const TurnstileVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

// TurnstileTokenHeader carries the widget's token; sending it as a header
// keeps the form handlers' JSON bodies unchanged.
const TurnstileTokenHeader = "X-Turnstile-Token"

// Turnstile rejects requests without a valid Cloudflare Turnstile token.
// With an empty secret it does nothing, so Turnstile stays optional. When
// Cloudflare can't be reached it fails closed: a bot shouldn't get through
// just because verification is slow.
func Turnstile(secret, verifyURL string, client *http.Client) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		if secret == "" {
			return next
		}
		return func(c echo.Context) error {
			token := strings.TrimSpace(c.Request().Header.Get(TurnstileTokenHeader))
			if token == "" {
				return verificationFailed(c)
			}
			resp, err := client.PostForm(verifyURL, url.Values{
				"secret":   {secret},
				"response": {token},
				"remoteip": {c.RealIP()},
			})
			if err != nil {
				log.Printf("turnstile: siteverify: %v", err)
				return verificationUnavailable(c)
			}
			defer resp.Body.Close()
			var out struct {
				Success    bool     `json:"success"`
				ErrorCodes []string `json:"error-codes"`
			}
			if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&out) != nil {
				log.Printf("turnstile: siteverify: unexpected response (status %d)", resp.StatusCode)
				return verificationUnavailable(c)
			}
			if !out.Success {
				return verificationFailed(c)
			}
			return next(c)
		}
	}
}

func verificationFailed(c echo.Context) error {
	return c.JSON(http.StatusForbidden, map[string]string{"error": "verification failed"})
}

func verificationUnavailable(c echo.Context) error {
	return c.JSON(http.StatusServiceUnavailable, map[string]string{
		"error": "verification unavailable, please try again",
	})
}

// TurnstileKeys returns the keys to use: both, or neither. A secret without
// a site key would reject every form post, as the site renders no widget.
func TurnstileKeys(siteKey, secret string) (string, string) {
	siteKey, secret = strings.TrimSpace(siteKey), strings.TrimSpace(secret)
	if siteKey == "" || secret == "" {
		return "", ""
	}
	return siteKey, secret
}
