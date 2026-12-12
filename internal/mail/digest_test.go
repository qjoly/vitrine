package mail

import (
	"strings"
	"testing"
)

func testDigest() Digest {
	return Digest{
		Instance: "Acme", Accent: "#3366FF", Period: "Dec 7 – Dec 14", Day: "Monday",
		URL: "https://vitrine.example.com", SettingsURL: "https://vitrine.example.com/settings/notifications",
		New: []DigestPage{
			{Title: "Q4 <b>plan</b>", Icon: "🗺️", URL: "https://vitrine.example.com/a/1", Owner: "Alice <script>", Description: `<img src=x onerror=alert(1)>`, Viewers: 12},
			{Title: "élan", URL: "https://vitrine.example.com/a/2", Owner: "Bob"},
		},
		MoreNew: 2,
		Yours:   []DigestPage{{Title: "Sales", URL: "https://vitrine.example.com/a/3", NewViewers: 3, NewComments: 1}},
	}
}

func TestDigestEmail(t *testing.T) {
	m, err := testDigest().Message("carol@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if m.Subject != "This week on Acme" || m.To != "carol@example.com" {
		t.Fatalf("headers: %q %q", m.Subject, m.To)
	}
	for _, want := range []string{"NEW THIS WEEK", "- Q4 <b>plan</b>, by Alice <script> · 12 viewers", "- élan, by Bob\n", "2 more new pages: https://vitrine.example.com",
		"YOUR PAGES", "- Sales: 3 new viewers, 1 new comment", "every Monday"} {
		if !strings.Contains(m.Body, want) {
			t.Errorf("text part misses %q:\n%s", want, m.Body)
		}
	}
	h := m.HTML
	if strings.Contains(h, "<script>") || strings.Contains(h, "<b>plan") || strings.Contains(h, "<img src=x") || !strings.Contains(h, "Q4 &lt;b&gt;plan&lt;/b&gt;") {
		t.Fatalf("user content is not escaped:\n%s", h)
	}
	for _, want := range []string{`src="cid:logo@vitrine"`, "color:#3366FF", ">É<", ">4<", "new pages<", ">3<", "new viewers<", ">1<", "new comment<", "And 2 more new pages", "1 new comment"} {
		if !strings.Contains(h, want) {
			t.Errorf("HTML misses %q", want)
		}
	}
	if len(m.Inline) != 1 {
		t.Fatalf("inline logo: %d", len(m.Inline))
	}
}

func TestDigestSections(t *testing.T) {
	d := testDigest()
	d.Yours = nil
	m, err := d.Message("x@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(m.Body, "YOUR PAGES") || strings.Contains(m.HTML, "Your pages") || strings.Contains(m.HTML, "new viewers<") {
		t.Fatal("no section without pages")
	}
	if !(Digest{}).Empty() || d.Empty() {
		t.Fatal("Empty")
	}
}
