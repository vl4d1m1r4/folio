package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"

	"folio/internal/config"
	"folio/internal/db"
	"folio/internal/models"
	"folio/internal/services"
)

// optsSender records each message with its options.
type optsSender struct {
	mu   sync.Mutex
	sent []optsEmail
}

type optsEmail struct {
	to, subject, body, replyTo string
}

func (s *optsSender) SendEmail(ctx context.Context, to, subject, body string) error {
	return s.SendEmailWithOptions(ctx, to, subject, body, services.EmailOptions{})
}

func (s *optsSender) SendEmailWithOptions(_ context.Context, to, subject, body string, opts services.EmailOptions) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, optsEmail{to, subject, body, opts.ReplyTo})
	return nil
}

func newContactTestHandler(t *testing.T) (*ContactHandler, *models.Repository, *optsSender) {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	repo := models.NewRepository(database)
	sender := &optsSender{}
	cfg := &config.Config{Languages: []config.Language{{Code: "en", Default: true}}}
	return NewContactHandler(repo, sender, "env@example.com", cfg), repo, sender
}

func contactBody(email, lang string) map[string]any {
	return map[string]any{"first_name": "Ana", "email": email, "message": "Hi <b>there</b>",
		"company": "Acme", "phone": "555", "lang": lang}
}

func TestSubmitContact_ReplyTo(t *testing.T) {
	h, repo, sender := newContactTestHandler(t)
	repo.SetSetting(t.Context(), "site", `{"contactEmail":"owner@example.com"}`)

	rec := call(t, h.SubmitContact, http.MethodPost, "/contact", contactBody("ana@example.com", ""), nil)
	h.background.Wait()
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("sent %+v", sender.sent)
	}
	if m := sender.sent[0]; m.to != "owner@example.com" || m.replyTo != "ana@example.com" {
		t.Fatalf("notification %+v", m)
	}

	// A stored address that isn't a single plain one gets no Reply-To.
	sender.sent = nil
	rec = call(t, h.SubmitContact, http.MethodPost, "/contact", contactBody("Ana <ana@example.com>", ""), nil)
	h.background.Wait()
	if rec.Code != http.StatusCreated || len(sender.sent) != 1 || sender.sent[0].replyTo != "" {
		t.Fatalf("status %d sent %+v", rec.Code, sender.sent)
	}
}

func TestSubmitContact_Confirmation(t *testing.T) {
	h, repo, sender := newContactTestHandler(t)
	ctx := t.Context()
	repo.SetSetting(ctx, "languages", `[{"code":"en","default":true},{"code":"mk"}]`)

	// Off by default: only the owner is emailed.
	call(t, h.SubmitContact, http.MethodPost, "/contact", contactBody("ana@example.com", "mk"), nil)
	h.background.Wait()
	if len(sender.sent) != 1 || sender.sent[0].to != "env@example.com" {
		t.Fatalf("sent %+v", sender.sent)
	}

	repo.SetSetting(ctx, "site", `{"name":"Radost","contactConfirmation":{"enabled":true}}`)
	cases := []struct{ lang, subject string }{
		{"mk", "Ја добивме вашата порака"},
		{"en", "We received your message"},
		{"", "We received your message"},   // default language
		{"de", "We received your message"}, // not a site language
	}
	for _, tc := range cases {
		sender.sent = nil
		rec := call(t, h.SubmitContact, http.MethodPost, "/contact", contactBody("ana@example.com", tc.lang), nil)
		h.background.Wait()
		if rec.Code != http.StatusCreated {
			t.Fatalf("lang %q: status %d", tc.lang, rec.Code)
		}
		if len(sender.sent) != 2 {
			t.Fatalf("lang %q: sent %+v", tc.lang, sender.sent)
		}
		c := sender.sent[1]
		if c.to != "ana@example.com" || c.subject != tc.subject || c.replyTo != "" {
			t.Errorf("lang %q: confirmation %+v", tc.lang, c)
		}
		// Nothing the visitor sent is in the confirmation.
		for _, typed := range []string{"Ana", "there", "Acme", "555"} {
			if strings.Contains(c.body, typed) || strings.Contains(c.subject, typed) {
				t.Errorf("lang %q: confirmation holds visitor text %q:\n%s", tc.lang, typed, c.body)
			}
		}
	}

	// A doubtful address gets no confirmation, but the message is saved.
	sender.sent = nil
	rec := call(t, h.SubmitContact, http.MethodPost, "/contact", contactBody("a@example.com, b@example.com", "en"), nil)
	h.background.Wait()
	if rec.Code != http.StatusCreated || len(sender.sent) != 1 {
		t.Fatalf("status %d sent %+v", rec.Code, sender.sent)
	}
	if _, total, _ := repo.ListContactSubmissions(ctx, 10, 0); total != 6 {
		t.Fatalf("saved %d submissions", total)
	}
}

func TestContactEmailStatus(t *testing.T) {
	h, repo, _ := newContactTestHandler(t)
	get := func() contactEmailStatus {
		rec := call(t, h.EmailStatus, http.MethodGet, "/admin/contacts/email-status", nil, nil)
		var s contactEmailStatus
		if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
		return s
	}
	if s := get(); s.Configured || !s.RecipientSet {
		t.Fatalf("unconfigured: %+v", s)
	}
	h.SetEmailStatus("smtp", true)
	h.contactEmail = ""
	if s := get(); !s.Configured || s.Provider != "smtp" || s.RecipientSet {
		t.Fatalf("no recipient: %+v", s)
	}
	repo.SetSetting(t.Context(), "site", `{"contactEmail":"owner@example.com"}`)
	if s := get(); !s.RecipientSet {
		t.Fatalf("site recipient: %+v", s)
	}
	// The answer holds no addresses or credentials.
	rec := call(t, h.EmailStatus, http.MethodGet, "/admin/contacts/email-status", nil, nil)
	if strings.Contains(rec.Body.String(), "@") {
		t.Fatalf("body leaks an address: %s", rec.Body)
	}
}

func TestDeleteContact(t *testing.T) {
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	repo := models.NewRepository(database)
	h := NewAdminHandler(repo, &config.Config{}, t.TempDir())
	id, err := repo.CreateContactSubmission(t.Context(), models.ContactSubmission{FirstName: "Ana", Email: "a@example.com", Message: "x"})
	if err != nil {
		t.Fatal(err)
	}
	del := func(p string) int {
		return call(t, h.DeleteContact, http.MethodDelete, "/admin/contacts/"+p, nil, map[string]string{"id": p}).Code
	}
	if code := del("abc"); code != http.StatusBadRequest {
		t.Fatalf("bad id: %d", code)
	}
	if code := del(strconv.FormatInt(id, 10)); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	if _, total, _ := repo.ListContactSubmissions(t.Context(), 10, 0); total != 0 {
		t.Fatalf("still %d", total)
	}
	if code := del(strconv.FormatInt(id, 10)); code != http.StatusNotFound {
		t.Fatalf("delete again: %d", code)
	}
}
