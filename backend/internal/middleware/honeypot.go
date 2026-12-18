package middleware

import (
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

// HoneypotHeader carries "<elapsed_ms>:<trap>" from the site's form script:
// elapsed_ms is how long the form was open before submit, trap is 1 when the
// hidden field was filled.
const HoneypotHeader = "X-Folio-Form"

// HoneypotStaleMessage answers a post without a valid header. A cached page
// from before the honeypot, or a blocked script, is more likely than a bot,
// so the visitor is told what to do instead of seeing a fake success.
const HoneypotStaleMessage = "This page is out of date. Please reload it and try again."

// Honeypot rejects requests that look like bots. A missing or malformed
// header gets a 400 with HoneypotStaleMessage; a filled trap field or a form
// submitted faster than minElapsed is answered by onBot, so the response can
// look like success.
func Honeypot(minElapsed time.Duration, onBot echo.HandlerFunc) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			reason := honeypotReason(c.Request().Header.Get(HoneypotHeader), minElapsed)
			if reason == "" {
				return next(c)
			}
			log.Printf("honeypot: rejected %s %s reason=%s ip=%s",
				c.Request().Method, c.Request().URL.Path, reason, c.RealIP())
			if reason == "missing" {
				return c.JSON(http.StatusBadRequest, map[string]string{"error": HoneypotStaleMessage})
			}
			return onBot(c)
		}
	}
}

func honeypotReason(h string, minElapsed time.Duration) string {
	ms, trap, ok := strings.Cut(h, ":")
	if !ok || (trap != "0" && trap != "1") {
		return "missing"
	}
	n, err := strconv.ParseInt(ms, 10, 64)
	if err != nil || n < 0 {
		return "missing"
	}
	if trap == "1" {
		return "trap"
	}
	if n < minElapsed.Milliseconds() {
		return "fast"
	}
	return ""
}

// RejectVerification answers with the same 403 as a failed Turnstile check.
func RejectVerification(c echo.Context) error { return verificationFailed(c) }
