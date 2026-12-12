package mail

import (
	"bytes"
	_ "embed"
	"html/template"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

//go:embed logo.png
var logoPNG []byte

//go:embed notification.html
var notificationHTML string

var notificationTmpl = template.Must(template.New("notification").Parse(notificationHTML))

var hexColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

const logoCID = "logo@vitrine"

// Notification is what a notification email says; Message renders it as text and HTML.
type Notification struct {
	Instance    string // instance name, in the header and the subject
	Accent      string // #RRGGBB for the button and the avatar
	LogoURL     string // absolute http(s) logo; empty embeds the Vitrine mark
	Actor       string
	Verb        string // "commented on", "shared"
	Artifact    string
	Suffix      string // words after the title, e.g. "with you"
	Excerpt     string // quoted comment or version message
	Action      string // button label
	URL         string
	Reason      string // why the reader gets this email
	SettingsURL string
}

// Headline is the one-line summary, e.g. "Alice commented on Plan".
func (n Notification) Headline() string {
	return strings.Join(strings.Fields(n.Actor+" "+n.Verb+" "+n.Artifact+" "+n.Suffix), " ")
}

// brand checks the accent colour and picks the logo: an http(s) URL, or the embedded mark.
func brand(m *Message, accent, logoURL string) (template.CSS, template.URL) {
	if !hexColor.MatchString(accent) {
		accent = "#E2553A"
	}
	if strings.HasPrefix(logoURL, "https://") || strings.HasPrefix(logoURL, "http://") {
		return template.CSS(accent), template.URL(logoURL)
	}
	m.Inline = []Inline{{ID: logoCID, Type: "image/png", Name: "logo.png", Data: logoPNG}}
	return template.CSS(accent), template.URL("cid:" + logoCID)
}

// Message renders n for one recipient.
func (n Notification) Message(to string) (Message, error) {
	m := Message{To: to, Subject: "[" + n.Instance + "] " + n.Headline()}
	accent, logo := brand(&m, n.Accent, n.LogoURL)

	var t strings.Builder
	t.WriteString(n.Headline() + ".\n\n")
	if n.Excerpt != "" {
		t.WriteString("> " + strings.ReplaceAll(n.Excerpt, "\n", "\n> ") + "\n\n")
	}
	t.WriteString(n.Action + ": " + n.URL + "\n\n-- \n")
	t.WriteString(n.Reason + "\nTurn off email notifications: " + n.SettingsURL + "\n")
	m.Body = t.String()

	preheader := n.Excerpt
	if preheader == "" {
		preheader = n.Headline()
	}
	var h bytes.Buffer
	err := notificationTmpl.Execute(&h, struct {
		Notification
		Accent    template.CSS
		Logo      template.URL
		Headline  string
		Preheader string
		Initials  string
	}{n, accent, logo, n.Headline(), preheader, initials(n.Actor)})
	if err != nil {
		return Message{}, err
	}
	m.HTML = h.String()
	return m, nil
}

// initials takes the first letter of the first two words: "Alice Martin" gives "AM".
func initials(name string) string {
	var out []rune
	for _, w := range strings.Fields(name) {
		r, _ := utf8.DecodeRuneInString(w)
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out = append(out, unicode.ToUpper(r))
		}
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}
