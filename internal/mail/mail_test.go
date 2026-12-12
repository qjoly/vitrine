package mail

import (
	"bufio"
	"log/slog"
	"net"
	"net/mail"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/qjoly/vitrine/internal/config"
)

func TestBuildKeepsHeadersClean(t *testing.T) {
	from, _ := mail.ParseAddress("Vitrine <vitrine@example.com>")
	to, _ := mail.ParseAddress("bob@example.com")
	msg, err := Build(from, to, Message{Subject: "Alice commented on Plan\r\nBcc: eve@example.com", Body: "Café\nline"})
	if err != nil {
		t.Fatal(err)
	}
	head, body, _ := strings.Cut(string(msg), "\r\n\r\n")
	if strings.Contains(head, "\r\nBcc:") {
		t.Fatalf("subject injected a header:\n%s", head)
	}
	if !strings.Contains(body, "Caf=C3=A9\r\nline") {
		t.Fatalf("body is not quoted-printable UTF-8: %q", body)
	}
}

// fakeSMTP accepts one message without TLS or auth and returns it.
func fakeSMTP(t *testing.T) (string, <-chan string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	got := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		r := bufio.NewReader(c)
		say := func(s string) { _, _ = c.Write([]byte(s + "\r\n")) }
		say("220 fake")
		var data strings.Builder
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			switch cmd := strings.ToUpper(strings.TrimSpace(line)); {
			case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
				say("250 fake")
			case cmd == "DATA":
				say("354 go")
				for {
					l, err := r.ReadString('\n')
					if err != nil || l == ".\r\n" {
						break
					}
					data.WriteString(l)
				}
				got <- data.String()
				say("250 ok")
			case cmd == "QUIT":
				say("221 bye")
				return
			default:
				say("250 ok")
			}
		}
	}()
	return ln.Addr().String(), got
}

func TestDeliver(t *testing.T) {
	addr, got := fakeSMTP(t)
	s, err := New(config.SMTP{URL: &url.URL{Scheme: "smtp", Host: addr}, From: "Vitrine <vitrine@example.com>"}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	s.Send(Message{To: "bob@example.com", Subject: "Hello", Body: "Open: https://example.com/a/x"})
	select {
	case m := <-got:
		if !strings.Contains(m, "Subject: Hello") || !strings.Contains(m, "https://example.com/a/x") {
			t.Fatalf("message: %s", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no message delivered")
	}
}
