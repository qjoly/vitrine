// Package mail sends notification emails over SMTP, off the request path.
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"
	"unicode"

	"github.com/qjoly/vitrine/internal/config"
)

type Message struct {
	To      string
	Subject string
	Body    string   // plain text, always sent
	HTML    string   // optional alternative
	Inline  []Inline // images the HTML references as cid:<ID>
}

type Inline struct {
	ID, Type, Name string
	Data           []byte
}

// Sender queues messages; Send never blocks.
type Sender interface {
	Send(m Message)
}

type SMTP struct {
	cfg   config.SMTP
	from  *mail.Address
	log   *slog.Logger
	queue chan Message
}

// New starts a sender with one worker. Messages are dropped when the queue is full.
func New(cfg config.SMTP, log *slog.Logger) (*SMTP, error) {
	from, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return nil, fmt.Errorf("VITRINE_SMTP_FROM: %w", err)
	}
	s := &SMTP{cfg: cfg, from: from, log: log, queue: make(chan Message, 256)}
	go s.run()
	return s, nil
}

func (s *SMTP) Send(m Message) {
	select {
	case s.queue <- m:
	default:
		s.log.Warn("mail queue full, dropping message", "to", m.To)
	}
}

// Queue is Send for batches: it waits for room instead of dropping m.
func (s *SMTP) Queue(ctx context.Context, m Message) error {
	select {
	case s.queue <- m:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *SMTP) run() {
	for m := range s.queue {
		if err := s.deliver(m); err != nil {
			s.log.Warn("send mail", "to", m.To, "err", err)
		}
	}
}

func (s *SMTP) deliver(m Message) error {
	to, err := mail.ParseAddress(m.To)
	if err != nil {
		return err
	}
	msg, err := Build(s.from, to, m)
	if err != nil {
		return err
	}
	u := s.cfg.URL
	host, port := u.Hostname(), u.Port()
	if port == "" {
		port = map[string]string{"smtp": "587", "smtps": "465"}[u.Scheme]
	}
	addr := net.JoinHostPort(host, port)
	conn, err := net.DialTimeout("tcp", addr, 15*time.Second)
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(time.Minute))
	tlsCfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if u.Scheme == "smtps" {
		conn = tls.Client(conn, tlsCfg)
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer func() { _ = c.Close() }()
	if u.Scheme == "smtp" {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(tlsCfg); err != nil {
				return err
			}
		}
	}
	if u.User != nil {
		pass, _ := u.User.Password()
		// PlainAuth refuses to send credentials without TLS, except to localhost.
		if err := c.Auth(smtp.PlainAuth("", u.User.Username(), pass, host)); err != nil {
			return err
		}
	}
	if err := c.Mail(s.from.Address); err != nil {
		return err
	}
	if err := c.Rcpt(to.Address); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// oneLine drops control characters, so a title cannot inject headers.
func oneLine(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s))
}

// Build renders an RFC 5322 message: quoted-printable UTF-8 text, plus an HTML
// alternative with its inline images when m.HTML is set.
func Build(from, to *mail.Address, m Message) ([]byte, error) {
	id := make([]byte, 12)
	_, _ = rand.Read(id)
	domain := "vitrine"
	if i := strings.LastIndex(from.Address, "@"); i >= 0 {
		domain = from.Address[i+1:]
	}
	var b bytes.Buffer
	h := func(k, v string) { b.WriteString(k + ": " + v + "\r\n") }
	h("From", from.String())
	h("To", to.String())
	h("Subject", mime.QEncoding.Encode("utf-8", oneLine(m.Subject)))
	h("Date", time.Now().Format(time.RFC1123Z))
	h("Message-ID", "<"+hex.EncodeToString(id)+"@"+domain+">")
	h("MIME-Version", "1.0")
	h("Auto-Submitted", "auto-generated")
	if m.HTML == "" {
		h("Content-Type", "text/plain; charset=utf-8")
		h("Content-Transfer-Encoding", "quoted-printable")
		b.WriteString("\r\n")
		if err := writeQP(&b, m.Body); err != nil {
			return nil, err
		}
		return b.Bytes(), nil
	}
	alt := multipart.NewWriter(&b)
	h("Content-Type", `multipart/alternative; boundary="`+alt.Boundary()+`"`)
	b.WriteString("\r\n")
	if err := textPart(alt, "text/plain; charset=utf-8", m.Body); err != nil {
		return nil, err
	}
	if len(m.Inline) == 0 {
		if err := textPart(alt, "text/html; charset=utf-8", m.HTML); err != nil {
			return nil, err
		}
	} else {
		// The HTML and its images travel together in a multipart/related part.
		bound := multipart.NewWriter(io.Discard).Boundary()
		pw, err := alt.CreatePart(textproto.MIMEHeader{"Content-Type": {`multipart/related; boundary="` + bound + `"`}})
		if err != nil {
			return nil, err
		}
		rel := multipart.NewWriter(pw)
		if err := rel.SetBoundary(bound); err != nil {
			return nil, err
		}
		if err := textPart(rel, "text/html; charset=utf-8", m.HTML); err != nil {
			return nil, err
		}
		for _, img := range m.Inline {
			if err := imagePart(rel, img); err != nil {
				return nil, err
			}
		}
		if err := rel.Close(); err != nil {
			return nil, err
		}
	}
	if err := alt.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func writeQP(w io.Writer, s string) error {
	qp := quotedprintable.NewWriter(w)
	if _, err := qp.Write([]byte(strings.ReplaceAll(s, "\n", "\r\n"))); err != nil {
		return err
	}
	return qp.Close()
}

func textPart(w *multipart.Writer, ctype, s string) error {
	pw, err := w.CreatePart(textproto.MIMEHeader{"Content-Type": {ctype}, "Content-Transfer-Encoding": {"quoted-printable"}})
	if err != nil {
		return err
	}
	return writeQP(pw, s)
}

func imagePart(w *multipart.Writer, img Inline) error {
	pw, err := w.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {img.Type + `; name="` + img.Name + `"`},
		"Content-Transfer-Encoding": {"base64"},
		"Content-ID":                {"<" + img.ID + ">"},
		"Content-Disposition":       {`inline; filename="` + img.Name + `"`},
	})
	if err != nil {
		return err
	}
	enc := base64.StdEncoding.EncodeToString(img.Data)
	for len(enc) > 76 {
		if _, err := io.WriteString(pw, enc[:76]+"\r\n"); err != nil {
			return err
		}
		enc = enc[76:]
	}
	_, err = io.WriteString(pw, enc+"\r\n")
	return err
}
