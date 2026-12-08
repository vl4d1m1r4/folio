package services

import (
	"bytes"
	"log"
	"strings"
	"testing"
)

func TestSendEmail_UnconfiguredLogsRecipientAndSubject(t *testing.T) {
	senders := map[string]EmailSender{
		"smtp":    NewSMTPEmailService("", "", "", "", "shop@example.com"),
		"msgraph": NewMSGraphEmailService("", "", "", "shop@example.com"),
	}
	for name, s := range senders {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			prevOut, prevFlags := log.Writer(), log.Flags()
			log.SetOutput(&buf)
			log.SetFlags(0)
			t.Cleanup(func() { log.SetOutput(prevOut); log.SetFlags(prevFlags) })

			err := s.SendEmail(t.Context(), "buyer@example.com", "Order #1002 confirmed", "<p>secret body 12 Main St</p>")
			if err != nil {
				t.Fatalf("SendEmail: %v", err)
			}
			got := strings.TrimSpace(buf.String())
			want := "[email skipped] to=buyer@example.com subject=Order #1002 confirmed"
			if got != want {
				t.Fatalf("log = %q, want %q", got, want)
			}
		})
	}
}
