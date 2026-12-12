package mail

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"testing"
)

func testNotification() Notification {
	return Notification{
		Instance: "Acme", Accent: "#3366FF", Actor: "Alice Martin", Verb: "commented on", Artifact: "Q4 <b>plan</b>",
		Excerpt: `<script>alert(1)</script> & "quotes"`, Action: "View the comment",
		URL: "https://vitrine.example.com/a/x?panel=comments", Reason: "You follow this page.",
		SettingsURL: "https://vitrine.example.com/settings/notifications",
	}
}

// parts walks a MIME tree and returns the decoded leaf parts by content type.
func parts(t *testing.T, ctype string, body io.Reader, out map[string][]*multipart.Part, data map[string][]byte) {
	t.Helper()
	mt, params, err := mime.ParseMediaType(ctype)
	if err != nil {
		t.Fatal(err)
	}
	r := multipart.NewReader(body, params["boundary"])
	for {
		p, err := r.NextRawPart()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatalf("%s: %v", mt, err)
		}
		pt, _, _ := mime.ParseMediaType(p.Header.Get("Content-Type"))
		if strings.HasPrefix(pt, "multipart/") {
			parts(t, p.Header.Get("Content-Type"), p, out, data)
			continue
		}
		var b []byte
		switch p.Header.Get("Content-Transfer-Encoding") {
		case "quoted-printable":
			b, err = io.ReadAll(quotedprintable.NewReader(p))
		case "base64":
			b, err = io.ReadAll(base64.NewDecoder(base64.StdEncoding, p))
		default:
			b, err = io.ReadAll(p)
		}
		if err != nil {
			t.Fatal(err)
		}
		out[pt] = append(out[pt], p)
		data[pt] = b
	}
}

func buildParts(t *testing.T, n Notification) (*mail.Message, map[string][]*multipart.Part, map[string][]byte) {
	t.Helper()
	m, err := n.Message("bob@example.com")
	if err != nil {
		t.Fatal(err)
	}
	from, _ := mail.ParseAddress("Vitrine <vitrine@example.com>")
	to, _ := mail.ParseAddress(m.To)
	raw, err := Build(from, to, m)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	out, data := map[string][]*multipart.Part{}, map[string][]byte{}
	parts(t, msg.Header.Get("Content-Type"), msg.Body, out, data)
	return msg, out, data
}

func TestNotificationEmail(t *testing.T) {
	msg, out, data := buildParts(t, testNotification())
	if ct := msg.Header.Get("Content-Type"); !strings.HasPrefix(ct, "multipart/alternative") {
		t.Fatalf("content type %q", ct)
	}
	text, html := string(data["text/plain"]), string(data["text/html"])
	if !strings.Contains(text, "Alice Martin commented on Q4 <b>plan</b>.") || !strings.Contains(text, "View the comment: https://vitrine.example.com/a/x?panel=comments") {
		t.Fatalf("text part:\n%s", text)
	}
	if strings.Contains(html, "<script>") || strings.Contains(html, "<b>plan") || !strings.Contains(html, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatalf("user content is not escaped in the HTML part:\n%s", html)
	}
	if !strings.Contains(html, `src="cid:logo@vitrine"`) || !strings.Contains(html, "background:#3366FF") || !strings.Contains(html, ">AM<") {
		t.Fatalf("HTML misses logo, accent or initials:\n%s", html)
	}
	img := out["image/png"]
	if len(img) != 1 || img[0].Header.Get("Content-Id") != "<logo@vitrine>" || !bytes.Equal(data["image/png"], logoPNG) {
		t.Fatalf("inline logo missing: %v", img)
	}
}

func TestNotificationLogoAndAccent(t *testing.T) {
	n := testNotification()
	n.LogoURL, n.Accent = "https://cdn.example.com/logo.png", "red;background:url(x)"
	_, out, data := buildParts(t, n)
	html := string(data["text/html"])
	if len(out["image/png"]) != 0 || !strings.Contains(html, `src="https://cdn.example.com/logo.png"`) {
		t.Fatal("a custom https logo should replace the embedded mark")
	}
	if strings.Contains(html, "url(x)") || !strings.Contains(html, "background:#E2553A") {
		t.Fatal("an invalid accent should fall back to the default")
	}

	n.LogoURL = "javascript:alert(1)"
	_, out, data = buildParts(t, n)
	if len(out["image/png"]) != 1 || strings.Contains(string(data["text/html"]), "javascript:") {
		t.Fatal("a non-http logo URL should be ignored")
	}
}

func TestInitials(t *testing.T) {
	for in, want := range map[string]string{"Alice Martin (mail test)": "AM", "bob": "B", "élodie durand": "ÉD", "": "?", "(x)": "?"} {
		if got := initials(in); got != want {
			t.Errorf("initials(%q) = %q, want %q", in, got, want)
		}
	}
}
