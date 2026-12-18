package handlers

import (
	"net/http"

	"github.com/labstack/echo/v4"
)

// ErrorResponse is the standard error envelope returned by all handlers.
type ErrorResponse struct {
	Error string `json:"error"`
}

func respondError(c echo.Context, code int, msg string) error {
	return c.JSON(code, ErrorResponse{Error: msg})
}

func msgResponse(c echo.Context, code int, msg string) error {
	return c.JSON(code, map[string]string{"message": msg})
}

// ContactBotOK answers a contact post the honeypot rejected as a bot with
// the same empty 201 as a stored message, so the bot learns nothing.
func ContactBotOK(c echo.Context) error {
	return c.JSON(http.StatusCreated, map[string]any{})
}

// NewsletterBotOK answers a newsletter subscribe the honeypot rejected as a
// bot like a successful subscription.
func NewsletterBotOK(c echo.Context) error {
	return msgResponse(c, http.StatusOK, "subscribed")
}
