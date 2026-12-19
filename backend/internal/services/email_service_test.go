package services

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"log"
	"mime"
	"net"
	"strings"
	"testing"
	"time"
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

// fakeSMTP is a minimal plain SMTP server (no STARTTLS, no AUTH) that
// records the DATA of each message.
func fakeSMTP(t *testing.T) (host, port string, msgs <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	out := make(chan string, 4)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				r := bufio.NewReader(conn)
				fmt.Fprint(conn, "220 fake ESMTP\r\n")
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					cmd := strings.ToUpper(strings.TrimSpace(line))
					switch {
					case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
						fmt.Fprint(conn, "250 fake\r\n")
					case cmd == "DATA":
						fmt.Fprint(conn, "354 go ahead\r\n")
						var data strings.Builder
						for {
							l, err := r.ReadString('\n')
							if err != nil {
								return
							}
							if l == ".\r\n" {
								break
							}
							data.WriteString(l)
						}
						out <- data.String()
						fmt.Fprint(conn, "250 queued\r\n")
					case cmd == "QUIT":
						fmt.Fprint(conn, "221 bye\r\n")
						return
					default:
						fmt.Fprint(conn, "250 ok\r\n")
					}
				}
			}(conn)
		}
	}()
	h, p, _ := net.SplitHostPort(ln.Addr().String())
	return h, p, out
}

func subjectHeader(t *testing.T, msg string) string {
	t.Helper()
	for _, line := range strings.Split(msg, "\r\n") {
		if v, ok := strings.CutPrefix(line, "Subject: "); ok {
			return v
		}
	}
	t.Fatalf("no Subject header in %q", msg)
	return ""
}

func TestSMTP_SubjectEncoding(t *testing.T) {
	host, port, msgs := fakeSMTP(t)
	s := NewSMTPEmailService(host, port, "", "", "shop@example.com")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	const cyr = "Нарачка #1002 е потврдена"
	if err := s.SendEmail(ctx, "buyer@example.com", cyr, "<p>hi</p>"); err != nil {
		t.Fatalf("send: %v", err)
	}
	hdr := subjectHeader(t, <-msgs)
	if !strings.HasPrefix(hdr, "=?utf-8?q?") {
		t.Fatalf("Subject not RFC 2047 encoded: %q", hdr)
	}
	if got, err := new(mime.WordDecoder).DecodeHeader(hdr); err != nil || got != cyr {
		t.Fatalf("decoded subject = %q (%v), want %q", got, err, cyr)
	}

	if err := s.SendEmail(ctx, "buyer@example.com", "Order #1002 confirmed", "<p>hi</p>"); err != nil {
		t.Fatalf("send: %v", err)
	}
	if hdr := subjectHeader(t, <-msgs); hdr != "Order #1002 confirmed" {
		t.Fatalf("ASCII subject changed: %q", hdr)
	}
}

// A server that accepts but never answers must not hold a send past the
// context's deadline.
func TestSMTP_HonoursContextDeadline(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			defer conn.Close() // silent until the test ends
		}
	}()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	s := NewSMTPEmailService(host, port, "", "", "shop@example.com")

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = s.SendEmail(ctx, "buyer@example.com", "x", "y")
	if err == nil {
		t.Fatal("send to a silent server succeeded")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("send took %v despite a 200 ms deadline", d)
	}
}
