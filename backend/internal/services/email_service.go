package services

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/url"
	"strings"
	"sync"
	"time"
)

// EmailSender is the common interface for all email transport implementations.
type EmailSender interface {
	SendEmail(ctx context.Context, to, subject, htmlBody string) error
}

// EmailOptions are the optional parts of a message.
type EmailOptions struct {
	// ReplyTo is the Reply-To address. Pass it through ReplyToAddress first:
	// a value that isn't a single plain address is dropped.
	ReplyTo string
}

// optionsSender is an EmailSender that also takes EmailOptions; both
// providers are one.
type optionsSender interface {
	SendEmailWithOptions(ctx context.Context, to, subject, htmlBody string, opts EmailOptions) error
}

// SendEmailWithOptions sends through s with opts when s supports them, else
// as a plain SendEmail (test fakes, other senders).
func SendEmailWithOptions(ctx context.Context, s EmailSender, to, subject, htmlBody string, opts EmailOptions) error {
	if o, ok := s.(optionsSender); ok {
		return o.SendEmailWithOptions(ctx, to, subject, htmlBody, opts)
	}
	return s.SendEmail(ctx, to, subject, htmlBody)
}

// ReplyToAddress returns raw as a Reply-To address, or "" on any doubt: it
// must be one plain ASCII addr-spec (no display name, no list), at most 254
// bytes, without control characters, that net/mail parses back to itself. The
// result is safe to put in a mail header.
func ReplyToAddress(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 254 {
		return ""
	}
	// ASCII only: no control characters, no Unicode (NEL, IDN, …).
	for i := 0; i < len(raw); i++ {
		if b := raw[i]; b < 0x20 || b >= 0x7f {
			return ""
		}
	}
	a, err := mail.ParseAddress(raw)
	if err != nil || a.Name != "" || a.Address != raw || strings.ContainsAny(a.Address, "\r\n<>,;\"") {
		return ""
	}
	return a.Address
}

// logSkipped records a send skipped because the provider has no credentials.
// The body is never logged: order emails hold the buyer's address.
func logSkipped(to, subject string) {
	log.Printf("[email skipped] to=%s subject=%s", to, subject)
}

// ── MS Graph ──────────────────────────────────────────────────────────────────

// MSGraphEmailService sends transactional email via Microsoft Graph (client-credentials flow).
// If all credentials are empty the service is a no-op — useful for development.
type MSGraphEmailService struct {
	tenantID     string
	clientID     string
	clientSecret string
	sender       string
	token        string
	tokenExpiry  time.Time
	mu           sync.Mutex
}

func NewMSGraphEmailService(tenantID, clientID, clientSecret, sender string) EmailSender {
	return &MSGraphEmailService{
		tenantID:     tenantID,
		clientID:     clientID,
		clientSecret: clientSecret,
		sender:       sender,
	}
}

func (s *MSGraphEmailService) getToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if time.Until(s.tokenExpiry) > 60*time.Second {
		return s.token, nil
	}

	tokenURL := fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0/token", s.tenantID)
	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	form.Set("client_id", s.clientID)
	form.Set("client_secret", s.clientSecret)
	form.Set("scope", "https://graph.microsoft.com/.default")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("token request failed: %d %s", resp.StatusCode, string(body))
	}

	var result struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("failed to parse token response: %w", err)
	}

	s.token = result.AccessToken
	s.tokenExpiry = time.Now().Add(time.Duration(result.ExpiresIn) * time.Second)
	return s.token, nil
}

// SendEmail sends an HTML email via Microsoft Graph.
// Returns nil immediately if no credentials are configured.
func (s *MSGraphEmailService) SendEmail(ctx context.Context, to, subject, htmlBody string) error {
	return s.SendEmailWithOptions(ctx, to, subject, htmlBody, EmailOptions{})
}

// msGraphPayload is the sendMail request body. An invalid opts.ReplyTo is
// left out.
func msGraphPayload(to, subject, htmlBody string, opts EmailOptions) ([]byte, error) {
	type addr struct{ Address string }
	type recipient struct{ EmailAddress addr }
	type body struct {
		ContentType string
		Content     string
	}
	type message struct {
		Subject      string
		Body         body
		ToRecipients []recipient
		ReplyTo      []recipient `json:"replyTo,omitempty"`
	}
	type payload struct{ Message message }

	p := payload{Message: message{
		Subject:      subject,
		Body:         body{ContentType: "HTML", Content: htmlBody},
		ToRecipients: []recipient{{EmailAddress: addr{Address: to}}},
	}}
	if rt := ReplyToAddress(opts.ReplyTo); rt != "" {
		p.Message.ReplyTo = []recipient{{EmailAddress: addr{Address: rt}}}
	}
	return json.Marshal(p)
}

// SendEmailWithOptions is SendEmail with EmailOptions.
func (s *MSGraphEmailService) SendEmailWithOptions(ctx context.Context, to, subject, htmlBody string, opts EmailOptions) error {
	if s.tenantID == "" && s.clientID == "" {
		logSkipped(to, subject)
		return nil
	}

	token, err := s.getToken(ctx)
	if err != nil {
		return fmt.Errorf("email: acquire token: %w", err)
	}

	raw, err := msGraphPayload(to, subject, htmlBody, opts)
	if err != nil {
		return err
	}

	apiURL := fmt.Sprintf("https://graph.microsoft.com/v1.0/users/%s/sendMail", s.sender)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("sendMail failed: %d %s", resp.StatusCode, string(b))
	}
	return nil
}

// ── SMTP ──────────────────────────────────────────────────────────────────────

// SMTPEmailService sends email via a standard SMTP relay using STARTTLS (port 587)
// or implicit TLS (port 465). If host is empty the service is a no-op.
type SMTPEmailService struct {
	host   string
	port   string
	user   string
	pass   string
	sender string
}

// NewSMTPEmailService returns an EmailSender backed by SMTP.
// port defaults to "587" when empty.
func NewSMTPEmailService(host, port, user, pass, sender string) EmailSender {
	if port == "" {
		port = "587"
	}
	return &SMTPEmailService{host: host, port: port, user: user, pass: pass, sender: sender}
}

// smtpDefaultTimeout bounds a send whose context has no deadline.
const smtpDefaultTimeout = 30 * time.Second

// buildSMTPMessage returns the RFC 5322 message. A non-ASCII subject is
// RFC 2047 encoded; an ASCII one is left as is. An invalid replyTo is left
// out.
func buildSMTPMessage(sender, to, subject, htmlBody, replyTo string) []byte {
	// Format addresses as "addr <addr>" as required by Gmail and other strict MTAs.
	fmtAddr := func(a string) string { return a + " <" + a + ">" }
	var msg strings.Builder
	msg.WriteString("From: " + fmtAddr(sender) + "\r\n")
	msg.WriteString("To: " + fmtAddr(to) + "\r\n")
	if rt := ReplyToAddress(replyTo); rt != "" {
		msg.WriteString("Reply-To: <" + rt + ">\r\n")
	}
	msg.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", subject) + "\r\n")
	msg.WriteString("MIME-Version: 1.0\r\n")
	msg.WriteString("Content-Type: text/html; charset=\"UTF-8\"\r\n")
	msg.WriteString("\r\n")
	msg.WriteString(htmlBody)
	return []byte(msg.String())
}

// SendEmail sends an HTML email via SMTP.
// Returns nil immediately if no host is configured. The whole exchange is
// bounded by ctx's deadline (30 s when it has none) and stops when ctx is
// cancelled.
func (s *SMTPEmailService) SendEmail(ctx context.Context, to, subject, htmlBody string) error {
	return s.SendEmailWithOptions(ctx, to, subject, htmlBody, EmailOptions{})
}

// SendEmailWithOptions is SendEmail with EmailOptions.
func (s *SMTPEmailService) SendEmailWithOptions(ctx context.Context, to, subject, htmlBody string, opts EmailOptions) error {
	if s.host == "" {
		logSkipped(to, subject)
		return nil
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, smtpDefaultTimeout)
		defer cancel()
	}
	deadline, _ := ctx.Deadline()
	addr := net.JoinHostPort(s.host, s.port)
	raw := buildSMTPMessage(s.sender, to, subject, htmlBody, opts.ReplyTo)

	implicitTLS := s.port == "465"
	var conn net.Conn
	var err error
	if implicitTLS {
		d := &tls.Dialer{Config: &tls.Config{ServerName: s.host}}
		conn, err = d.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("smtp: dial: %w", err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(deadline); err != nil {
		return fmt.Errorf("smtp: set deadline: %w", err)
	}
	// Cancelling ctx before the deadline also aborts the exchange.
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Now()) })
	defer stop()

	c, err := smtp.NewClient(conn, s.host)
	if err != nil {
		return fmt.Errorf("smtp: new client: %w", err)
	}
	defer c.Close()

	// STARTTLS (port 587) when offered, as smtp.SendMail does.
	if !implicitTLS {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(&tls.Config{ServerName: s.host}); err != nil {
				return fmt.Errorf("smtp: STARTTLS: %w", err)
			}
		}
	}
	if s.user != "" {
		if ok, _ := c.Extension("AUTH"); !ok && !implicitTLS {
			return errors.New("smtp: server doesn't support AUTH")
		}
		if err := c.Auth(smtp.PlainAuth("", s.user, s.pass, s.host)); err != nil {
			return fmt.Errorf("smtp: auth: %w", err)
		}
	}
	if err := c.Mail(s.sender); err != nil {
		return fmt.Errorf("smtp: MAIL FROM: %w", err)
	}
	if err := c.Rcpt(to); err != nil {
		return fmt.Errorf("smtp: RCPT TO: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp: DATA: %w", err)
	}
	if _, err := w.Write(raw); err != nil {
		return fmt.Errorf("smtp: write body: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp: send: %w", err)
	}
	// The message is accepted; a failed QUIT must not cause a resend.
	_ = c.Quit()
	return nil
}
