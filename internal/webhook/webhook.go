// Package webhook posts notifications to user-configured URLs, off the request path.
package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// Formats a webhook can take.
const (
	Chat    = "chat"    // {"text"}: Slack, Mattermost, Google Chat, Rocket.Chat
	Discord = "discord" // {"content"}
	Text    = "text"    // plain text with Title and Click headers: ntfy
	JSON    = "json"    // the full event
)

func ValidFormat(f string) bool { return f == Chat || f == Discord || f == Text || f == JSON }

// Event is one notification to deliver.
type Event struct {
	ID        string         `json:"id"` // one per event, the same on retries
	Kind      string         `json:"event"`
	Title     string         `json:"title"` // one line, e.g. "Bob commented on Plan"
	Excerpt   string         `json:"excerpt,omitempty"`
	URL       string         `json:"url"`
	Artifact  map[string]any `json:"artifact,omitempty"`
	Space     map[string]any `json:"space,omitempty"`
	Actor     map[string]any `json:"actor,omitempty"`
	Version   int            `json:"version,omitempty"`
	CommentID string         `json:"comment_id,omitempty"`
	CreatedAt string         `json:"created_at"`
}

// Target is where and how to send: a user's webhook, or a space's when SpaceID is set.
type Target struct {
	UserID  string
	SpaceID string
	URL     string
	Format  string
	Secret  string
}

// Body renders an event in a format, with its content type.
func Body(f string, e Event) ([]byte, string, error) {
	line := e.Title
	if e.Excerpt != "" {
		line += ": “" + e.Excerpt + "”"
	}
	line += "\n" + e.URL
	var v any
	switch f {
	case Chat:
		v = map[string]string{"text": line}
	case Discord:
		v = map[string]string{"content": line}
	case Text:
		body := e.Excerpt
		if body == "" {
			body = e.Title
		}
		return []byte(body), "text/plain; charset=utf-8", nil
	default:
		v = e
	}
	b, err := json.Marshal(v)
	return b, "application/json", err
}

// Sign returns the X-Vitrine-Signature value for a body.
func Sign(secret string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// CheckURL rejects what the sender would refuse anyway, so users see it when saving.
func CheckURL(raw string, allowPrivate bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return errors.New("enter a full URL, like https://hooks.slack.com/services/…")
	}
	if u.Scheme != "https" && (!allowPrivate || u.Scheme != "http") {
		return errors.New("the URL must start with https://")
	}
	if !allowPrivate {
		if ip, err := netip.ParseAddr(strings.Trim(u.Hostname(), "[]")); err == nil && blocked(ip) {
			return errors.New("private and local addresses are not allowed")
		}
		if h := strings.ToLower(u.Hostname()); h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".internal") || strings.HasSuffix(h, ".local") {
			return errors.New("private and local addresses are not allowed")
		}
	}
	return nil
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// blocked reports addresses a webhook must not reach: loopback, private, link-local, CGNAT (VPN overlays).
func blocked(ip netip.Addr) bool {
	ip = ip.Unmap()
	return !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() || cgnat.Contains(ip)
}

// Sender delivers events with a small queue and retries.
type Sender struct {
	client   *http.Client
	private  bool
	log      *slog.Logger
	queue    chan job
	OnResult func(t Target, status string) // last delivery status, for the settings page
	backoff  []time.Duration
}

type job struct {
	t Target
	e Event
}

// New starts two workers. allowPrivate lets webhooks reach private networks and plain http.
func New(allowPrivate bool, log *slog.Logger) *Sender {
	d := &net.Dialer{Timeout: 10 * time.Second}
	if !allowPrivate {
		// Checked on the resolved address, so DNS cannot point a public name at an internal host.
		d.Control = func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil || blocked(ap.Addr()) {
				return fmt.Errorf("webhook to %s refused: private address", address)
			}
			return nil
		}
	}
	tr := &http.Transport{Proxy: nil, DialContext: d.DialContext, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 15 * time.Second}
	s := &Sender{
		client: &http.Client{Transport: tr, Timeout: 20 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		private: allowPrivate, log: log, queue: make(chan job, 256),
		backoff: []time.Duration{10 * time.Second, time.Minute},
	}
	for range 2 {
		go s.run()
	}
	return s
}

// AllowsPrivate reports whether private targets are allowed.
func (s *Sender) AllowsPrivate() bool { return s.private }

// Send queues an event; it is dropped when the queue is full.
func (s *Sender) Send(t Target, e Event) {
	if e.ID == "" {
		e.ID = rand.Text()
	}
	select {
	case s.queue <- job{t, e}:
	default:
		s.log.Warn("webhook queue full, dropping event", "user", t.UserID, "space", t.SpaceID)
	}
}

func (s *Sender) run() {
	for j := range s.queue {
		var status string
		for i := 0; ; i++ {
			code, err := s.Deliver(context.Background(), j.t, j.e)
			status = Status(code, err)
			retry := err != nil || code >= 500 || code == http.StatusTooManyRequests
			if !retry || i >= len(s.backoff) {
				break
			}
			time.Sleep(s.backoff[i])
		}
		if s.OnResult != nil {
			s.OnResult(j.t, status)
		}
	}
}

// Status renders a delivery result for people: "200 OK" or the error.
func Status(code int, err error) string {
	if err != nil {
		msg := err.Error()
		if i := strings.LastIndex(msg, ": "); i >= 0 && strings.Contains(msg, "refused") {
			msg = msg[i+2:]
		}
		return "error: " + msg
	}
	return fmt.Sprintf("%d %s", code, http.StatusText(code))
}

// Deliver posts one event now and returns the HTTP status.
func (s *Sender) Deliver(ctx context.Context, t Target, e Event) (int, error) {
	if err := CheckURL(t.URL, s.private); err != nil {
		return 0, err
	}
	if e.ID == "" {
		e.ID = rand.Text()
	}
	body, ctype, err := Body(t.Format, e)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.URL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", ctype)
	req.Header.Set("User-Agent", "Vitrine-Webhook/1")
	req.Header.Set("X-Vitrine-Event", e.Kind)
	req.Header.Set("X-Vitrine-Delivery", e.ID)
	if t.Secret != "" {
		req.Header.Set("X-Vitrine-Signature", Sign(t.Secret, body))
	}
	if t.Format == Text {
		req.Header.Set("Title", mime.BEncoding.Encode("utf-8", e.Title))
		req.Header.Set("Click", e.URL)
	}
	res, err := s.client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return 0, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	_ = res.Body.Close()
	return res.StatusCode, nil
}
