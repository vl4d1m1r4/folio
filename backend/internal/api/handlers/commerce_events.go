package handlers

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"regexp"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/labstack/echo/v4"

	"folio/internal/commerce"
	"folio/internal/config"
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

// eventSendTimeout bounds the emails of one delivery. It stays below
// commerce's 10 s client timeout so a slow mail provider fails this delivery
// (and commerce retries) instead of overlapping with the retry.
var eventSendTimeout = 8 * time.Second // var so tests can shorten it

// bookkeepingTimeout bounds the writes that record a sent email or a handled
// event. They run on a fresh deadline, so a send that used up
// eventSendTimeout can still be recorded.
const bookkeepingTimeout = 2 * time.Second

// CommerceEventsHandler receives commerce's signed order events and sends
// the order emails.
type CommerceEventsHandler struct {
	repo   *models.Repository
	email  services.EmailSender
	secret string
	// contactEmail is the startup (env / config.yaml) contact address, the
	// last fallback for the owner's new-order email.
	contactEmail string
	// cfg supplies the default language when the "languages" setting has
	// none; nil means "en".
	cfg *config.Config
	now func() time.Time
	// inFlight holds the ids of events being handled, so concurrent
	// deliveries of one id never run side by side.
	inFlight sync.Map
}

func NewCommerceEventsHandler(repo *models.Repository, email services.EmailSender, secret, contactEmail string, cfg *config.Config) *CommerceEventsHandler {
	return &CommerceEventsHandler{repo: repo, email: email, secret: secret, contactEmail: contactEmail, cfg: cfg, now: time.Now}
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
// Delivery is at least once, so events are deduplicated by id:
//   - a recorded id is acknowledged with {"duplicate":true} and sends nothing;
//   - an id another request is still handling gets 409, so commerce retries
//     later;
//   - otherwise the emails are sent (the owner's first), each recorded as it
//     goes out, and the id is recorded only once all of them were sent (or
//     skipped as unconfigured). A failed send doesn't stop the others; it
//     makes the response 502 and leaves the event unrecorded, so the retry
//     sends only the emails that had not gone out yet. A crash mid-send
//     behaves the same way.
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

	if _, busy := h.inFlight.LoadOrStore(ev.ID, struct{}{}); busy {
		return respondError(c, http.StatusConflict, "in progress")
	}
	defer h.inFlight.Delete(ev.ID)

	// Independent of the caller's connection, but bounded: a half-sent event
	// is safe (nothing recorded for it), an endless one would block retries.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request().Context()), eventSendTimeout)
	defer cancel()

	seen, err := h.repo.CommerceEventSeen(ctx, ev.ID)
	if err != nil {
		log.Printf("[commerce] event %s: look up id: %v", ev.ID, err)
		return respondError(c, http.StatusInternalServerError, "could not read events")
	}
	if seen {
		return c.JSON(http.StatusOK, map[string]bool{"duplicate": true})
	}

	// Each email is attempted on its own: one that fails (say, a buyer
	// address the provider rejects) doesn't hold back the others. The event
	// is recorded only when every email was sent; otherwise the response is
	// an error and commerce's retry sends just the ones still missing.
	failStatus, failMsg := 0, ""
	fail := func(code int, msg string) {
		if failStatus == 0 {
			failStatus, failMsg = code, msg
		}
	}
	for _, m := range h.emailsFor(ctx, ev) {
		sent, err := h.repo.CommerceEventEmailSent(ctx, ev.ID, m.kind)
		if err != nil {
			log.Printf("[commerce] event %s: look up %s email: %v", ev.ID, m.kind, err)
			fail(http.StatusInternalServerError, "could not read events")
			continue
		}
		if sent {
			continue
		}
		subject, html := shopmail.Render(m.kind, ev.Order, shopmail.Strings(h.emailLang(ctx, m.kind, ev.Order), h.defaultLang(ctx), h.uiStrings(ctx)))
		if err := h.email.SendEmail(ctx, m.to, subject, html); err != nil {
			log.Printf("[commerce] event %s (%s): %s email failed: %v", ev.ID, ev.Type, m.kind, err)
			fail(http.StatusBadGateway, "could not send email")
			continue
		}
		// Bookkeeping gets its own short deadline: the send budget may be
		// spent by now, and a failed mark would resend this email on retry.
		if err := h.markEmailSent(ctx, ev.ID, m.kind); err != nil {
			// The email went out; a retry would send it again.
			log.Printf("[commerce] event %s: record %s email: %v", ev.ID, m.kind, err)
			fail(http.StatusInternalServerError, "could not record email")
		}
	}
	if failStatus != 0 {
		return respondError(c, failStatus, failMsg)
	}

	if err := h.recordEvent(ctx, ev); err != nil {
		log.Printf("[commerce] event %s: record id: %v", ev.ID, err)
		return respondError(c, http.StatusInternalServerError, "could not record event")
	}
	return c.JSON(http.StatusOK, map[string]bool{"ok": true})
}

func (h *CommerceEventsHandler) markEmailSent(ctx context.Context, id, kind string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bookkeepingTimeout)
	defer cancel()
	return h.repo.MarkCommerceEventEmailSent(ctx, id, kind)
}

func (h *CommerceEventsHandler) recordEvent(ctx context.Context, ev commerce.Event) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bookkeepingTimeout)
	defer cancel()
	return h.repo.RecordCommerceEvent(ctx, ev.ID, ev.Type, h.now())
}

// emailLang is the language of one email: the buyer's order language, or
// the shop's default language for the owner's notification.
func (h *CommerceEventsHandler) emailLang(ctx context.Context, kind string, o commerce.Order) string {
	if kind == shopmail.KindOwner {
		return h.defaultLang(ctx)
	}
	return o.Lang
}

// defaultLang is the default of the "languages" setting, else of config.yaml,
// else "en".
func (h *CommerceEventsHandler) defaultLang(ctx context.Context) string {
	if raw, err := h.repo.GetSetting(ctx, "languages"); err == nil && raw != "" && raw != "null" {
		var stored []config.Language
		if json.Unmarshal([]byte(raw), &stored) == nil && len(stored) > 0 {
			return (&config.Config{Languages: stored}).DefaultLanguage().Code
		}
	}
	if h.cfg != nil {
		return h.cfg.DefaultLanguage().Code
	}
	return "en"
}

// emailsFor lists the emails an event sends:
//   - order.created (cash on delivery) and order.paid: owner notification
//     and buyer confirmation;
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
		// The owner's notification goes first, so it never waits on the
		// buyer's address.
		if owner := h.ownerEmail(ctx); owner != "" {
			out = append(out, outgoingEmail{shopmail.KindOwner, owner})
		}
		out = append(out, outgoingEmail{shopmail.KindConfirmation, buyer})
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
