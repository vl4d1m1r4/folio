package handlers

import (
	"context"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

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
	// emailProvider and emailConfigured describe the email provider for
	// the admin's status endpoint (SetEmailStatus).
	emailProvider   string
	emailConfigured bool
	// background tracks the visitor confirmations being sent after the
	// response; tests wait on it.
	background sync.WaitGroup
}

func NewContactHandler(repo *models.Repository, emailSvc services.EmailSender, contactEmail string, cfg *config.Config) *ContactHandler {
	return &ContactHandler{repo: repo, emailSvc: emailSvc, contactEmail: contactEmail, cfg: cfg}
}

// SetEmailStatus records the email provider's name and whether it has
// credentials, for EmailStatus.
func (h *ContactHandler) SetEmailStatus(provider string, configured bool) {
	h.emailProvider, h.emailConfigured = provider, configured
}

// recipient is the address contact form notifications go to: the site
// setting's contactEmail, else the startup value (env / config.yaml).
func (h *ContactHandler) recipient(ctx context.Context) string {
	if site := siteSetting(ctx, h.repo); strings.TrimSpace(site.ContactEmail) != "" {
		return strings.TrimSpace(site.ContactEmail)
	}
	return strings.TrimSpace(h.contactEmail)
}

// contactEmailStatus is what EmailStatus answers. It holds no secrets.
type contactEmailStatus struct {
	// Provider is the configured provider's name ("msgraph", "smtp").
	Provider string `json:"provider"`
	// Configured: the provider has credentials, so email is really sent.
	Configured bool `json:"configured"`
	// RecipientSet: there is an address to send notifications to.
	RecipientSet bool `json:"recipient_set"`
}

// EmailStatus — GET /api/v1/admin/contacts/email-status
// Whether contact form notifications can be sent.
func (h *ContactHandler) EmailStatus(c echo.Context) error {
	return c.JSON(http.StatusOK, contactEmailStatus{
		Provider:     h.emailProvider,
		Configured:   h.emailConfigured,
		RecipientSet: strings.Contains(h.recipient(c.Request().Context()), "@"),
	})
}

type contactRequest struct {
	FirstName      string `json:"first_name"`
	LastName       string `json:"last_name"`
	Email          string `json:"email"`
	Company        string `json:"company"`
	Phone          string `json:"phone"`
	Message        string `json:"message"`
	PrivacyConsent string `json:"privacy_consent"`
	// Lang is the language of the page the form was sent from, for the
	// visitor's confirmation; unknown or empty means the default language.
	Lang string `json:"lang"`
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

	ctx := c.Request().Context()
	msg := emails.Contact{
		Name:    strings.TrimSpace(req.FirstName + " " + req.LastName),
		Email:   req.Email,
		Company: req.Company,
		Phone:   req.Phone,
		Message: req.Message,
	}
	h.notifyOwner(ctx, msg)
	h.confirmToVisitor(ctx, msg, req.Lang)

	return c.JSON(http.StatusCreated, cs)
}

// notifyOwner emails the owner about a saved message, with the visitor's
// address as Reply-To. A failure is only logged.
func (h *ContactHandler) notifyOwner(ctx context.Context, msg emails.Contact) {
	subject, htmlBody, err := emails.RenderContact(msg, ownerEmailStrings(ctx, h.repo, h.cfg))
	if err != nil {
		log.Printf("[contact] email notification: %v", err)
		return
	}
	opts := services.EmailOptions{ReplyTo: services.ReplyToAddress(msg.Email)}
	if err := services.SendEmailWithOptions(ctx, h.emailSvc, h.recipient(ctx), subject, htmlBody, opts); err != nil {
		log.Printf("[contact] email notification failed: %v", err)
	}
}

// confirmToVisitor sends the visitor the owner's confirmation text in lang
// when the owner turned confirmations on. It carries nothing the visitor
// sent (only the address it goes to), so the form can't relay their words.
// Only a single valid address gets one. It is sent in the background; a
// failure is only logged.
func (h *ContactHandler) confirmToVisitor(ctx context.Context, msg emails.Contact, lang string) {
	site := siteSetting(ctx, h.repo)
	if !site.ContactConfirmation.Enabled {
		return
	}
	to := services.ReplyToAddress(msg.Email)
	if to == "" {
		log.Printf("[contact] confirmation skipped: not a single plain address")
		return
	}
	lang = visitorLang(ctx, h.repo, h.cfg, strings.TrimSpace(lang))
	strs := emails.Strings(lang, siteDefaultLang(ctx, h.repo, h.cfg), storedUIStrings(ctx, h.repo))
	name := site.Name
	if name == "" {
		name = "Folio"
	}
	subject, htmlBody, err := emails.RenderContactConfirmation(name, strs)
	if err != nil {
		log.Printf("[contact] confirmation: %v", err)
		return
	}
	// The form's answer doesn't wait for the send, and the send outlives
	// the request.
	sendCtx := context.WithoutCancel(ctx)
	h.background.Add(1)
	go func() {
		defer h.background.Done()
		ctx, cancel := context.WithTimeout(sendCtx, confirmationTimeout)
		defer cancel()
		if err := h.emailSvc.SendEmail(ctx, to, subject, htmlBody); err != nil {
			log.Printf("[contact] confirmation failed: %v", err)
		}
	}()
}

// confirmationTimeout bounds one background visitor confirmation send.
const confirmationTimeout = time.Minute
