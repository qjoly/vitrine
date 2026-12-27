package webhook

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCheckURL(t *testing.T) {
	for raw, ok := range map[string]bool{
		"https://hooks.slack.com/services/T/B/x": true,
		"https://ntfy.sh/my-topic":               true,
		"http://hooks.example.com/x":             false,
		"https://127.0.0.1/x":                    false,
		"https://[::1]/x":                        false,
		"https://10.0.0.5/x":                     false,
		"https://100.92.1.1/x":                   false, // VPN overlays (CGNAT)
		"https://169.254.169.254/latest":         false,
		"https://localhost:8080/x":               false,
		"https://vault.internal/x":               false,
		"https://user:pass@example.com/x":        false,
		"not a url":                              false,
	} {
		if err := CheckURL(raw, false); (err == nil) != ok {
			t.Errorf("%s: got %v, want ok=%v", raw, err, ok)
		}
	}
	if err := CheckURL("http://10.0.0.5:8080/x", true); err != nil {
		t.Errorf("private targets once allowed: %v", err)
	}
}

func TestDialRefusesPrivateAddresses(t *testing.T) {
	s := New(false, slog.New(slog.DiscardHandler))
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	// A public name may resolve to an internal address: the dialer checks what it connects to.
	dial := s.client.Transport.(*http.Transport).DialContext
	if c, err := dial(context.Background(), "tcp", srv.Listener.Addr().String()); err == nil {
		_ = c.Close()
		t.Fatal("dialed a loopback address")
	}
	if !blocked(netip.MustParseAddr("::ffff:192.168.1.1")) {
		t.Fatal("IPv4-mapped private address not blocked")
	}
}

func TestBodies(t *testing.T) {
	e := Event{Kind: "comment", Title: "Bob commented on Plan", Excerpt: "Looks good", URL: "https://v.example/a/x"}
	for f, want := range map[string]string{Chat: `"text":"Bob commented on Plan: “Looks good”\nhttps://v.example/a/x"`, Discord: `"content":`, JSON: `"event":"comment"`} {
		b, ct, _ := Body(f, e)
		if ct != "application/json" || !strings.Contains(string(b), want) {
			t.Errorf("%s: %s %s", f, ct, b)
		}
	}
	if b, ct, _ := Body(Text, e); string(b) != "Looks good" || !strings.HasPrefix(ct, "text/plain") {
		t.Errorf("text: %q %s", b, ct)
	}
}

func TestDeliverSignsAndRetries(t *testing.T) {
	var calls atomic.Int32
	got := make(chan http.Header, 4)
	ids := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		ids <- r.Header.Get("X-Vitrine-Delivery")
		var e Event
		if json.Unmarshal(body, &e) != nil || r.Header.Get("X-Vitrine-Signature") != Sign("k", body) {
			w.WriteHeader(400)
			return
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(503)
			return
		}
		got <- r.Header
	}))
	defer srv.Close()
	s := New(true, slog.New(slog.DiscardHandler))
	s.backoff = []time.Duration{10 * time.Millisecond}
	status := make(chan string, 1)
	s.OnResult = func(_ Target, st string) { status <- st }
	s.Send(Target{UserID: "u", URL: srv.URL, Format: JSON, Secret: "k"}, Event{Kind: "comment", Title: "t", URL: "https://x"})
	select {
	case st := <-status:
		if st != "200 OK" || calls.Load() != 2 {
			t.Fatalf("status %q after %d calls", st, calls.Load())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no delivery")
	}
	if h := <-got; h.Get("X-Vitrine-Event") != "comment" {
		t.Fatalf("headers: %v", h)
	}
	// A retry carries the delivery id of the first attempt.
	if first, second := <-ids, <-ids; first == "" || first != second {
		t.Fatalf("delivery ids: %q %q", first, second)
	}
}
