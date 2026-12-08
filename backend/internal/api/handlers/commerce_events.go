package handlers

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"regexp"
	"time"
	"unicode/utf8"

	"github.com/labstack/echo/v4"

	"folio/internal/commerce"
	"folio/internal/models"
	"folio/internal/services"
	"folio/internal/shopmail"
)

// emailAddressRe is commerce's checkout email check (commerce/internal/api/checkout.go).
var emailAddressRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

// validEmailAddress validates an address like commerce's checkout does.
func validEmailAddress(s string) bool {
	return emailAddressRe.MatchString(s) && utf8.RuneCountInString(s) <= 200
}

// maxEventBody caps a webhook body; an order with many lines is still far below.
const maxEventBody = 1 << 20

// CommerceEventsHandler receives commerce's signed order events and sends
// the order emails.
type CommerceEventsHandler struct {
	repo   *models.Repository
	email  services.EmailSender
	secret string
	// contactEmail is the startup (env / config.yaml) contact address, the
	// last fallback for the owner's new-order email.
	contactEmail string
	now          func() time.Time
}

func NewCommerceEventsHandler(repo *models.Repository, email services.EmailSender, secret, contactEmail string) *CommerceEventsHandler {
	return &CommerceEventsHandler{repo: repo, email: email, secret: secret, contactEmail: contactEmail, now: time.Now}
}

// RegisterCommerceEventRoutes mounts the webhook receiver. It is server to
// server and authenticated by its signature only, so it sits outside the
// admin group (no JWT) and outside SameOrigin. Register it only when
// commerce is enabled.
func RegisterCommerceEventRoutes(api *echo.Group, h *CommerceEventsHandler) {
	api.POST("/internal/commerce/events", h.Receive)
}

type outgoingEmail struct{ kind, to string }

// Receive — POST /api/v1/internal/commerce/events
//
// Delivery is at least once, so events are deduplicated by id: a known id is
// acknowledged with {"duplicate":true} and sends nothing. The id is stored
// before sending and removed again when a send fails (502, so commerce
// retries). Emails that did go out before the failure are remembered per
// event, so the retry sends only the rest.
func (h *CommerceEventsHandler) Receive(c echo.Context) error {
	body, err := io.ReadAll(io.LimitReader(c.Request().Body, maxEventBody+1))
	if err != nil {
		return respondError(c, http.StatusBadRequest, "could not read body")
	}
	if len(body) > maxEventBody {
		return respondError(c, http.StatusRequestEntityTooLarge, "event too large")
	}
	hdr := c.Request().Header
	if err := commerce.Verify(h.secret, hdr.Get("X-Folio-Timestamp"), hdr.Get("X-Folio-Signature"), body, h.now()); err != nil {
		return respondError(c, http.StatusUnauthorized, "unauthorized")
	}

	var ev commerce.Event
	if err := json.Unmarshal(body, &ev); err != nil || ev.ID == "" || ev.Type == "" {
		return respondError(c, http.StatusBadRequest, "invalid event")
	}

	// The response must not depend on the caller staying connected: a half
	// handled event would otherwise stay claimed without its emails.
	ctx := context.WithoutCancel(c.Request().Context())
	inserted, err := h.repo.ClaimCommerceEvent(ctx, ev.ID, ev.Type, h.now())
	if err != nil {
		log.Printf("[commerce] event %s: store id: %v", ev.ID, err)
		return respondError(c, http.StatusInternalServerError, "could not record event")
	}
	if !inserted {
		return c.JSON(http.StatusOK, map[string]bool{"duplicate": true})
	}

	emails := h.emailsFor(ctx, ev)
	if len(emails) > 0 {
		strs := shopmail.Strings(ev.Order.Lang, h.uiStrings(ctx))
		for _, m := range emails {
			if sent, err := h.repo.CommerceEventEmailSent(ctx, ev.ID, m.kind); err == nil && sent {
				continue
			}
			subject, html := shopmail.Render(m.kind, ev.Order, strs)
			if err := h.email.SendEmail(ctx, m.to, subject, html); err != nil {
				log.Printf("[commerce] event %s (%s): %s email failed: %v", ev.ID, ev.Type, m.kind, err)
				if err := h.repo.ReleaseCommerceEvent(ctx, ev.ID); err != nil {
					log.Printf("[commerce] event %s: release id: %v", ev.ID, err)
				}
				return respondError(c, http.StatusBadGateway, "could not send email")
			}
			if err := h.repo.MarkCommerceEventEmailSent(ctx, ev.ID, m.kind); err != nil {
				log.Printf("[commerce] event %s: record %s email: %v", ev.ID, m.kind, err)
			}
		}
		if err := h.repo.ClearCommerceEventEmails(ctx, ev.ID); err != nil {
			log.Printf("[commerce] event %s: clear email records: %v", ev.ID, err)
		}
	}
	return c.JSON(http.StatusOK, map[string]bool{"ok": true})
}

// emailsFor lists the emails an event sends:
//   - order.created (cash on delivery) and order.paid: buyer confirmation and
//     owner notification;
//   - order.status_changed to shipped: buyer "shipped";
//   - order.cancelled: buyer "cancelled" (the order.status_changed to
//     cancelled that comes with it sends nothing);
//   - anything else: nothing.
func (h *CommerceEventsHandler) emailsFor(ctx context.Context, ev commerce.Event) []outgoingEmail {
	buyer := ev.Order.Buyer.Email
	var out []outgoingEmail
	switch {
	case ev.Type == commerce.EventOrderCreated && ev.Order.PaymentMethod == commerce.PaymentCOD,
		ev.Type == commerce.EventOrderPaid:
		out = append(out, outgoingEmail{shopmail.KindConfirmation, buyer})
		if owner := h.ownerEmail(ctx); owner != "" {
			out = append(out, outgoingEmail{shopmail.KindOwner, owner})
		}
	case ev.Type == commerce.EventOrderStatusChanged && ev.Order.Status == commerce.StatusShipped:
		out = append(out, outgoingEmail{shopmail.KindShipped, buyer})
	case ev.Type == commerce.EventOrderCancelled:
		out = append(out, outgoingEmail{shopmail.KindCancelled, buyer})
	}
	// Commerce validates the buyer address at checkout; skip one that is
	// somehow missing rather than retrying forever.
	kept := out[:0]
	for _, m := range out {
		if m.to != "" {
			kept = append(kept, m)
		}
	}
	return kept
}

// ownerEmail is shop.owner_email, else the site's contact email (settings),
// else the startup contact email; "" when none is set.
func (h *CommerceEventsHandler) ownerEmail(ctx context.Context) string {
	if s := loadShopSettings(ctx, h.repo); s.OwnerEmail != "" {
		return s.OwnerEmail
	}
	if raw, err := h.repo.GetSetting(ctx, "site"); err == nil && raw != "" {
		var site struct {
			ContactEmail string `json:"contactEmail"`
		}
		if json.Unmarshal([]byte(raw), &site) == nil && site.ContactEmail != "" {
			return site.ContactEmail
		}
	}
	return h.contactEmail
}

// uiStrings returns the stored ui_strings by language; non-string values
// are ignored and a missing or broken setting gives nil (English defaults).
func (h *CommerceEventsHandler) uiStrings(ctx context.Context) map[string]map[string]string {
	raw, err := h.repo.GetSetting(ctx, "ui_strings")
	if err != nil || raw == "" {
		return nil
	}
	var byLang map[string]map[string]any
	if json.Unmarshal([]byte(raw), &byLang) != nil {
		return nil
	}
	out := make(map[string]map[string]string, len(byLang))
	for lang, kv := range byLang {
		m := make(map[string]string, len(kv))
		for k, v := range kv {
			if s, ok := v.(string); ok {
				m[k] = s
			}
		}
		out[lang] = m
	}
	return out
}
