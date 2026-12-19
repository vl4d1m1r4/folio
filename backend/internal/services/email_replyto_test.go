package services

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestReplyToAddress(t *testing.T) {
	cases := map[string]string{
		"visitor@example.com":                     "visitor@example.com",
		"  visitor@example.com ":                  "visitor@example.com",
		"Visitor <visitor@example.com>":           "",
		"a@example.com, b@example.com":            "",
		"a@example.com;b@example.com":             "",
		"visitor@example.com\r\nBcc: x@evil.com":  "",
		"visitor@example.com\nBcc: x@evil.com":    "",
		"visitor@example.com\rX: y":               "",
		"vis\x00itor@example.com":                 "",
		`"a\r\nb"@example.com`:                    "",
		`"quoted"@example.com`:                    "",
		"not-an-address":                          "",
		"a b@example.com":                         "",
		"a\u0085b@example.com":                    "",
		"ä@example.com":                           "",
		"visitor@exämple.com":                     "",
		"":                                        "",
		strings.Repeat("a", 250) + "@example.com": "",
	}
	for in, want := range cases {
		if got := ReplyToAddress(in); got != want {
			t.Errorf("ReplyToAddress(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildSMTPMessage_ReplyTo(t *testing.T) {
	msg := string(buildSMTPMessage("site@example.com", "owner@example.com", "Hi", "<p>x</p>", "visitor@example.com"))
	if !strings.Contains(msg, "\r\nReply-To: <visitor@example.com>\r\n") {
		t.Fatalf("no Reply-To header in %q", msg)
	}
	for _, bad := range []string{"", "visitor@example.com\r\nBcc: evil@example.com", "x <y@example.com>"} {
		msg := string(buildSMTPMessage("site@example.com", "owner@example.com", "Hi", "<p>x</p>", bad))
		if strings.Contains(msg, "Reply-To") || strings.Contains(msg, "Bcc") {
			t.Errorf("replyTo %q: header leaked into %q", bad, msg)
		}
	}
}

func TestSMTP_SendEmailWithOptionsReplyTo(t *testing.T) {
	host, port, msgs := fakeSMTP(t)
	s := NewSMTPEmailService(host, port, "", "", "site@example.com")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := SendEmailWithOptions(ctx, s, "owner@example.com", "New contact", "<p>hi</p>",
		EmailOptions{ReplyTo: "visitor@example.com"}); err != nil {
		t.Fatalf("send: %v", err)
	}
	if msg := <-msgs; !strings.Contains(msg, "Reply-To: <visitor@example.com>\r\n") {
		t.Fatalf("no Reply-To in %q", msg)
	}
}

func TestMSGraphPayload_ReplyTo(t *testing.T) {
	type addr struct{ Address string }
	type recipient struct{ EmailAddress addr }
	var p struct {
		Message struct {
			ReplyTo []recipient `json:"replyTo"`
		}
	}
	raw, err := msGraphPayload("owner@example.com", "s", "b", EmailOptions{ReplyTo: "visitor@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Message.ReplyTo) != 1 || p.Message.ReplyTo[0].EmailAddress.Address != "visitor@example.com" {
		t.Fatalf("replyTo = %+v in %s", p.Message.ReplyTo, raw)
	}
	for _, bad := range []string{"", "visitor@example.com\r\nX: y", "a@example.com, b@example.com"} {
		raw, err := msGraphPayload("owner@example.com", "s", "b", EmailOptions{ReplyTo: bad})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "replyTo") {
			t.Errorf("replyTo %q kept: %s", bad, raw)
		}
	}
}

// A sender without options support still gets the message.
type plainSender struct{ n int }

func (p *plainSender) SendEmail(context.Context, string, string, string) error { p.n++; return nil }

func TestSendEmailWithOptions_FallsBack(t *testing.T) {
	p := &plainSender{}
	if err := SendEmailWithOptions(t.Context(), p, "a@example.com", "s", "b", EmailOptions{ReplyTo: "v@example.com"}); err != nil || p.n != 1 {
		t.Fatalf("err=%v n=%d", err, p.n)
	}
}
