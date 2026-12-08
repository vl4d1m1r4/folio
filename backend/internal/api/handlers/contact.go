package handlers

import (
	"log"
	"net/http"
	"strings"

	"folio/internal/config"
	"folio/internal/emails"
	"folio/internal/models"
	"folio/internal/services"

	"github.com/labstack/echo/v4"
)

type ContactHandler struct {
	repo         *models.Repository
	emailSvc     services.EmailSender
	contactEmail string
	cfg          *config.Config
}

func NewContactHandler(repo *models.Repository, emailSvc services.EmailSender, contactEmail string, cfg *config.Config) *ContactHandler {
	return &ContactHandler{repo: repo, emailSvc: emailSvc, contactEmail: contactEmail, cfg: cfg}
}

type contactRequest struct {
	FirstName      string `json:"first_name"`
	LastName       string `json:"last_name"`
	Email          string `json:"email"`
	Company        string `json:"company"`
	Phone          string `json:"phone"`
	Message        string `json:"message"`
	PrivacyConsent string `json:"privacy_consent"`
}

// SubmitContact — POST /api/v1/contact
func (h *ContactHandler) SubmitContact(c echo.Context) error {
	var req contactRequest
	if err := c.Bind(&req); err != nil {
		return respondError(c, http.StatusBadRequest, "invalid request body")
	}

	req.FirstName = strings.TrimSpace(req.FirstName)
	req.LastName = strings.TrimSpace(req.LastName)
	req.Email = strings.TrimSpace(req.Email)
	req.Message = strings.TrimSpace(req.Message)

	if req.FirstName == "" {
		return respondError(c, http.StatusBadRequest, "first name is required")
	}
	if req.Email == "" || !strings.Contains(req.Email, "@") {
		return respondError(c, http.StatusBadRequest, "valid email is required")
	}
	if req.Message == "" {
		return respondError(c, http.StatusBadRequest, "message is required")
	}

	cs := models.ContactSubmission{
		FirstName:     req.FirstName,
		LastName:      req.LastName,
		Company:       req.Company,
		Email:         req.Email,
		Phone:         req.Phone,
		Message:       req.Message,
		PrivacyAgreed: true,
	}

	id, err := h.repo.CreateContactSubmission(c.Request().Context(), cs)
	if err != nil {
		return respondError(c, http.StatusInternalServerError, "failed to save submission")
	}
	cs.ID = id

	// Resolve the contact recipient from the DB site settings (updated via admin UI),
	// falling back to the value set at startup via env / config.yaml.
	ctx := c.Request().Context()
	contactEmail := h.contactEmail
	if site := siteSetting(ctx, h.repo); site.ContactEmail != "" {
		contactEmail = site.ContactEmail
	}

	subject, htmlBody, err := emails.RenderContact(emails.Contact{
		Name:    strings.TrimSpace(req.FirstName + " " + req.LastName),
		Email:   req.Email,
		Company: req.Company,
		Phone:   req.Phone,
		Message: req.Message,
	}, ownerEmailStrings(ctx, h.repo, h.cfg))
	if err != nil {
		log.Printf("[contact] email notification: %v", err)
	} else if err := h.emailSvc.SendEmail(ctx, contactEmail, subject, htmlBody); err != nil {
		log.Printf("[contact] email notification failed: %v", err)
	}

	return c.JSON(http.StatusCreated, cs)
}
