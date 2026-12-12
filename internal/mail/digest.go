package mail

import (
	"bytes"
	_ "embed"
	"html/template"
	"strconv"
	"strings"
	"unicode/utf8"
)

//go:embed digest.html
var digestHTML string

var digestTmpl = template.Must(template.New("digest").Funcs(template.FuncMap{"count": count}).Parse(digestHTML))

// Digest is the weekly summary email.
type Digest struct {
	Instance    string
	Accent      string // #RRGGBB
	LogoURL     string // absolute http(s) logo; empty embeds the Vitrine mark
	Period      string // e.g. "Dec 7 – Dec 14"
	New         []DigestPage
	MoreNew     int // new pages left out of New
	Yours       []DigestPage
	URL         string // the instance's home page
	Day         string // weekday it is sent on, e.g. "Monday"
	SettingsURL string
}

// DigestPage is one artifact in the digest: a new page by someone else, or one of the reader's.
type DigestPage struct {
	Title       string
	Icon        string
	URL         string
	Owner       string
	Description string
	Viewers     int
	NewViewers  int
	NewComments int
}

// Tile is what fills the page's square: its emoji, or the title's first letter.
func (p DigestPage) Tile() string {
	if p.Icon != "" {
		return p.Icon
	}
	r, _ := utf8.DecodeRuneInString(strings.TrimSpace(p.Title))
	if r == utf8.RuneError {
		return "?"
	}
	return strings.ToUpper(string(r))
}

// Byline reads like "Alice Martin · 12 viewers".
func (p DigestPage) Byline() string {
	if p.Viewers == 0 {
		return p.Owner
	}
	return p.Owner + " · " + count(p.Viewers, "viewer")
}

// Activity reads like "3 new viewers, 2 new comments".
func (p DigestPage) Activity() []string {
	var out []string
	if p.NewViewers > 0 {
		out = append(out, count(p.NewViewers, "new viewer"))
	}
	if p.NewComments > 0 {
		out = append(out, count(p.NewComments, "new comment"))
	}
	return out
}

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

// Empty reports a digest with nothing to say.
func (d Digest) Empty() bool { return len(d.New) == 0 && len(d.Yours) == 0 }

func (d Digest) totals() (pages, viewers, comments int) {
	for _, p := range d.Yours {
		viewers += p.NewViewers
		comments += p.NewComments
	}
	return len(d.New) + d.MoreNew, viewers, comments
}

// Message renders d for one recipient.
func (d Digest) Message(to string) (Message, error) {
	m := Message{To: to, Subject: "This week on " + d.Instance}
	accent, logo := brand(&m, d.Accent, d.LogoURL)
	pages, viewers, comments := d.totals()

	type stat struct {
		N     int
		Label string
	}
	var tiles []stat
	var stats []string
	for _, s := range []struct {
		n    int
		noun string
	}{{pages, "new page"}, {viewers, "new viewer"}, {comments, "new comment"}} {
		if s.n > 0 {
			tiles = append(tiles, stat{s.n, plural(s.n, s.noun)})
			stats = append(stats, count(s.n, s.noun))
		}
	}
	preheader := strings.Join(stats, " · ")

	var t strings.Builder
	t.WriteString("This week on " + d.Instance + "\n" + d.Period + "\n")
	if len(d.New) > 0 {
		t.WriteString("\nNEW THIS WEEK\n")
		for _, p := range d.New {
			t.WriteString("\n- " + p.Title + ", by " + p.Byline() + "\n  " + p.URL + "\n")
		}
		if d.MoreNew > 0 {
			t.WriteString("\n" + count(d.MoreNew, "more new page") + ": " + d.URL + "\n")
		}
	}
	if len(d.Yours) > 0 {
		t.WriteString("\nYOUR PAGES\n")
		for _, p := range d.Yours {
			t.WriteString("\n- " + p.Title + ": " + strings.Join(p.Activity(), ", ") + "\n  " + p.URL + "\n")
		}
	}
	t.WriteString("\n-- \nYou get this digest every " + d.Day + ".\nTurn it off: " + d.SettingsURL + "\n")
	m.Body = t.String()

	var h bytes.Buffer
	err := digestTmpl.Execute(&h, struct {
		Digest
		Accent    template.CSS
		Logo      template.URL
		Preheader string
		Stats     []stat
		Width     string
	}{d, accent, logo, preheader, tiles, strconv.Itoa(100/max(len(tiles), 1)) + "%"})
	if err != nil {
		return Message{}, err
	}
	m.HTML = h.String()
	return m, nil
}

func plural(n int, noun string) string {
	if n == 1 {
		return noun
	}
	return noun + "s"
}
