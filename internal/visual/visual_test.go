package visual

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/qjoly/vitrine/internal/render"
	"golang.org/x/net/html"
)

const page = `<!doctype html>
<html><head><title>T</title><style>h1{color:red}</style></head>
<body>
  <main>
    <h1 class="title">Quarterly <em>review</em></h1>
    <p>Revenue is <strong>48%</strong> &amp; rising.</p>
    <ul>
      <li>Alpha</li>
      <li>Beta</li>
      <li>Gamma</li>
    </ul>
    <section id="a"><h2>A</h2></section>
    <section id="b"><h2>B</h2></section>
  </main>
  <script>document.body.dataset.ok = "<h1>"</script>
</body></html>`

// at returns the range of the element whose start tag begins with needle.
func at(t *testing.T, src, needle string) Range {
	t.Helper()
	i := strings.Index(src, needle)
	if i < 0 {
		t.Fatalf("%q not in source", needle)
	}
	d, err := scanHTML("index.html", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range d.cands {
		if e.start == i {
			return Range{Start: e.start, End: e.end, Expect: src[e.start:e.end]}
		}
	}
	t.Fatalf("no element at %q", needle)
	return Range{}
}

func op(kind string, r Range) Op {
	return Op{Op: kind, File: "index.html", Start: r.Start, End: r.End, Expect: r.Expect}
}

func apply(t *testing.T, src string, ops ...Op) (string, error) {
	t.Helper()
	out, err := Apply(map[string][]byte{"index.html": []byte(src)}, ops)
	if err != nil {
		return "", err
	}
	return string(out["index.html"]), nil
}

func mustApply(t *testing.T, src string, ops ...Op) string {
	t.Helper()
	out, err := apply(t, src, ops...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAnnotateHTML(t *testing.T) {
	out := string(AnnotateHTML("index.html", []byte(page)))
	for _, needle := range []string{`<h1 class="title">`, `<li>Alpha</li>`, `<section id="b">`, `<main>`, `<em>`} {
		r := at(t, page, needle)
		attr := fmt.Sprintf(`data-vitrine-src="index.html:%d-%d"`, r.Start, r.End)
		if !strings.Contains(out, attr) {
			t.Errorf("%s: missing %s", needle, attr)
		}
	}
	if r := at(t, page, "<li>Beta"); r.Expect != "<li>Beta</li>" {
		t.Errorf("li range: %q", r.Expect)
	}
	marked := regexp.MustCompile(`<(\w+) data-vitrine-src`).FindAllStringSubmatch(out, -1)
	for _, m := range marked {
		if skipTags[m[1]] {
			t.Errorf("<%s> must not be marked", m[1])
		}
	}
	if !regexp.MustCompile(`<h1 data-vitrine-src="[^"]+" data-vitrine-sig="[0-9a-f]{8}" data-vitrine-edit="text" class="title">`).MatchString(out) {
		t.Errorf("h1 should be text-editable: %s", out)
	}
	if regexp.MustCompile(`<ul data-vitrine-src="[^"]+" data-vitrine-sig="[^"]+" data-vitrine-edit`).MatchString(out) {
		t.Error("a list is not text-editable")
	}
	// Marks never change what the browser builds.
	a, _ := html.Parse(strings.NewReader(page))
	b, _ := html.Parse(strings.NewReader(out))
	if fmt.Sprint(flatten(a)) != fmt.Sprint(flatten(b)) {
		t.Error("annotation changed the page")
	}
}

func TestAnnotateHTMLOnlyExactRanges(t *testing.T) {
	cases := []struct {
		name, src, needle string
		valid             bool
	}{
		{"implied tbody", `<table><tr><td>1</td></tr></table>`, "<tr>", true},
		{"table cell", `<table><tr><td>1</td></tr></table>`, "<td>", true},
		{"p closed early by a div", `<p>intro<div>block</div></p>`, "<p>", false},
		{"div after an early-closed p", `<p>intro<div>block</div></p>`, "<div>", true},
		{"formatting cloned by the parser", `<b>1<p>2</b>3</p>`, "<b>", false},
		{"inside svg", `<svg><g><text>x</text></g></svg>`, "<g>", false},
		{"the svg itself", `<svg><g><text>x</text></g></svg>`, "<svg>", true},
		{"script", `<p>a</p><script>var x = "<p>b</p>"</script>`, "<script>", false},
		{"markup inside a script", `<p>a</p><script>var x = "<p>b</p>"</script>`, "<p>b", false},
		{"unclosed element", `<div class=x><p>a</p>`, "<div", false},
	}
	for _, c := range cases {
		src := "<!doctype html><html><head></head><body>" + c.src + "</body></html>"
		d, err := scanHTML("index.html", []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		i := strings.Index(src, c.needle)
		got := false
		for _, e := range d.cands {
			if e.start == i {
				got = e.valid
			}
		}
		if got != c.valid {
			t.Errorf("%s: valid = %v, want %v", c.name, got, c.valid)
		}
		if string(d.root.bytes()) != src {
			t.Errorf("%s: the source does not round-trip", c.name)
		}
	}
}

func TestTemplatesRoundTrip(t *testing.T) {
	for _, f := range []string{"kpi-dashboard", "slide-deck", "team-retro", "team-survey"} {
		src, err := os.ReadFile("../templates/data/" + f + "/index.html")
		if err != nil {
			t.Fatal(err)
		}
		d, err := scanHTML("index.html", src)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(d.root.bytes(), src) {
			t.Errorf("%s does not round-trip", f)
		}
		valid := 0
		for _, e := range d.cands {
			if e.valid {
				valid++
			}
		}
		if valid == 0 || valid < len(d.cands)*9/10 {
			t.Errorf("%s: only %d of %d elements are editable", f, valid, len(d.cands))
		}
	}
}

func TestTextEditEscapesMarkup(t *testing.T) {
	h1 := at(t, page, `<h1 class="title">`)
	o := op("text", h1)
	o.Text = []string{`<script>alert(1)</script> & "q" `, "<b>review</b>"}
	out := mustApply(t, page, o)
	want := `<h1 class="title">&lt;script&gt;alert(1)&lt;/script&gt; &amp; "q" <em>&lt;b&gt;review&lt;/b&gt;</em></h1>`
	if !strings.Contains(out, want) {
		t.Fatalf("got %s", out)
	}
	if strings.Contains(out, "<script>alert") || strings.Contains(out, "<b>review") {
		t.Fatal("markup leaked into the page")
	}
}

func TestTextEditKeepsInlineMarkupAndUntouchedRuns(t *testing.T) {
	p := at(t, page, "<p>Revenue")
	o := op("text", p)
	o.Text = []string{"Income is ", "50%", " & rising."}
	out := mustApply(t, page, o)
	if !strings.Contains(out, "<p>Income is <strong>50%</strong> &amp; rising.</p>") {
		t.Fatalf("got %s", out)
	}
}

func TestTextEditRefusals(t *testing.T) {
	p := at(t, page, "<p>Revenue")
	short := op("text", p)
	short.Text = []string{"only one run"}
	if _, err := apply(t, page, short); err == nil {
		t.Error("a text change with the wrong number of runs must fail")
	}
	ul := op("text", at(t, page, "<ul>"))
	ul.Text = []string{"x"}
	if _, err := apply(t, page, ul); err == nil {
		t.Error("an element with blocks inside is not text-editable")
	}
	md := op("text", p)
	s := "**bold**"
	md.Markdown = &s
	if _, err := apply(t, page, md); err == nil {
		t.Error("HTML text changes take text runs, not Markdown")
	}
}

func TestMoveReordersSiblings(t *testing.T) {
	o := op("move", at(t, page, "<li>Gamma"))
	ref := at(t, page, "<li>Alpha")
	o.Ref, o.Place = &ref, "before"
	out := mustApply(t, page, o)
	want := "<ul>\n      <li>Gamma</li>\n      <li>Alpha</li>\n      <li>Beta</li>\n    </ul>"
	if !strings.Contains(out, want) {
		t.Fatalf("got %s", out)
	}
	o = op("move", at(t, page, "<li>Alpha"))
	ref = at(t, page, "<li>Gamma")
	o.Ref, o.Place = &ref, "after"
	out = mustApply(t, page, o)
	want = "<ul>\n      <li>Beta</li>\n      <li>Gamma</li>\n      <li>Alpha</li>\n    </ul>"
	if !strings.Contains(out, want) {
		t.Fatalf("got %s", out)
	}
}

// Blank lines between siblings stay where they were when siblings move or go.
func TestGapsStayInPlace(t *testing.T) {
	src := "<body><div>\n  <p>A</p>\n\n  <p>B</p>\n  <p>C</p>\n</div></body>"
	o := op("move", at(t, src, "<p>A"))
	ref := at(t, src, "<p>B")
	o.Ref, o.Place = &ref, "after"
	if out := mustApply(t, src, o); !strings.Contains(out, "<div>\n  <p>B</p>\n\n  <p>A</p>\n  <p>C</p>\n</div>") {
		t.Fatalf("move: %q", out)
	}
	o = op("move", at(t, src, "<p>C"))
	ref = at(t, src, "<p>A")
	o.Ref, o.Place = &ref, "before"
	if out := mustApply(t, src, o); !strings.Contains(out, "<div>\n  <p>C</p>\n  <p>A</p>\n\n  <p>B</p>\n</div>") {
		t.Fatalf("move before: %q", out)
	}
	if out := mustApply(t, src, op("delete", at(t, src, "<p>A"))); !strings.Contains(out, "<div>\n  <p>B</p>\n  <p>C</p>\n</div>") {
		t.Fatalf("delete first: %q", out)
	}
	if out := mustApply(t, src, op("delete", at(t, src, "<p>C"))); !strings.Contains(out, "<div>\n  <p>A</p>\n\n  <p>B</p>\n</div>") {
		t.Fatalf("delete last: %q", out)
	}
	if out := mustApply(t, src, op("duplicate", at(t, src, "<p>C"))); !strings.Contains(out, "<p>C</p>\n  <p>C</p>\n</div>") {
		t.Fatalf("duplicate last: %q", out)
	}
}

func TestMoveRefusesOtherParents(t *testing.T) {
	cases := map[string][2]string{
		"into another list level": {"<li>Alpha", `<section id="a">`},
		"between sections":        {"<h2>A", "<h2>B"},
		"onto itself":             {"<li>Beta", "<li>Beta"},
		"into its own child":      {`<section id="a">`, "<h2>A"},
	}
	for name, c := range cases {
		o := op("move", at(t, page, c[0]))
		ref := at(t, page, c[1])
		o.Ref, o.Place = &ref, "after"
		if _, err := apply(t, page, o); !errors.Is(err, errSiblings) {
			t.Errorf("%s: got %v, want %v", name, err, errSiblings)
		}
	}
	o := op("move", at(t, page, "<li>Alpha"))
	ref := at(t, page, "<li>Beta")
	o.Ref, o.Place = &ref, "inside"
	if _, err := apply(t, page, o); err == nil {
		t.Error("place must be before or after")
	}
}

func TestDeleteAndDuplicate(t *testing.T) {
	beta := at(t, page, "<li>Beta")
	out := mustApply(t, page, op("delete", beta))
	if !strings.Contains(out, "<ul>\n      <li>Alpha</li>\n      <li>Gamma</li>\n    </ul>") {
		t.Fatalf("delete: %s", out)
	}
	out = mustApply(t, page, op("duplicate", at(t, page, `<section id="b">`)))
	want := `<section id="b"><h2>B</h2></section>` + "\n    " + `<section id="b"><h2>B</h2></section>` + "\n  </main>"
	if !strings.Contains(out, want) {
		t.Fatalf("duplicate: %s", out)
	}
	// Changes build on each other; the removed element cannot be changed afterwards.
	edit := op("text", beta)
	edit.Text = []string{"Bêta"}
	out = mustApply(t, page, edit, op("duplicate", beta))
	if strings.Count(out, "<li>Bêta</li>") != 2 {
		t.Fatalf("edit then duplicate: %s", out)
	}
	if _, err := apply(t, page, op("delete", beta), edit); !errors.Is(err, errGone) {
		t.Fatalf("change after delete: %v", err)
	}
}

func TestStaleOrForeignRanges(t *testing.T) {
	beta := at(t, page, "<li>Beta")
	stale := op("delete", beta)
	stale.Expect = "<li>Bêta</li>"
	if _, err := apply(t, page, stale); !errors.Is(err, ErrStale) {
		t.Fatalf("mismatched expected source: %v", err)
	}
	h1 := at(t, page, `<h1 class="title">`)
	for name, r := range map[string][2]int{
		"two siblings":       {beta.Start, at(t, page, "<li>Gamma").End},
		"text inside":        {beta.Start + 4, beta.End - 5},
		"the script":         {strings.Index(page, "<script>"), strings.Index(page, "</body>")},
		"head":               {strings.Index(page, "<head>"), strings.Index(page, "<body>")},
		"element plus space": {h1.Start, h1.End + 1},
	} {
		o := Op{Op: "delete", File: "index.html", Start: r[0], End: r[1], Expect: page[r[0]:r[1]]}
		if _, err := apply(t, page, o); !errors.Is(err, errUnknown) {
			t.Errorf("%s: got %v, want %v", name, err, errUnknown)
		}
	}
	if _, err := apply(t, page, Op{Op: "delete", File: "index.html", Start: 10, End: len(page) + 5}); err == nil {
		t.Error("out of range")
	}
}

func TestOpsAcrossFiles(t *testing.T) {
	other := "<!doctype html><html><body><ul><li>One</li><li>Two</li></ul></body></html>"
	files := map[string][]byte{"index.html": []byte(page), "other.html": []byte(other), "app.js": []byte("x")}
	two := strings.Index(other, "<li>Two")
	foreign := Range{Start: two, End: two + len("<li>Two</li>"), Expect: "<li>Two</li>"}
	o := op("move", at(t, page, "<li>Alpha"))
	o.Ref, o.Place = &foreign, "after"
	if _, err := Apply(files, []Op{o}); err == nil {
		t.Error("a ref from another file must be refused")
	}
	for _, f := range []string{"app.js", "missing.html", "../other.html"} {
		bad := op("delete", at(t, page, "<li>Alpha"))
		bad.File = f
		if _, err := Apply(files, []Op{bad}); err == nil {
			t.Errorf("%s: must be refused", f)
		}
	}
}

func TestSideEffectsRefused(t *testing.T) {
	src := "<!doctype html><html><body><p>intro<div>block</div>more</body></html>"
	d, _ := scanHTML("index.html", []byte(src))
	i := strings.Index(src, "<div>")
	var div *elem
	for _, e := range d.cands {
		if e.start == i && e.valid {
			div = e
		}
	}
	if div == nil {
		t.Fatal("the div should be editable on its own")
	}
	// Removing the div would pull "more" into the paragraph the browser closed before it.
	_, err := apply(t, src, Op{Op: "delete", File: "index.html", Start: div.start, End: div.end, Expect: src[div.start:div.end]})
	if !errors.Is(err, errSideEffects) {
		t.Fatalf("got %v", err)
	}
}

const doc = `---
title: Plan
---
# Plan

First paragraph with <kbd>Ctrl</kbd>.

- one
- two
- three

` + "```mermaid\ngraph TD; A-->B\n```" + `

Last paragraph.`

// mdRange returns the top-level block starting at needle, or else the list item.
func mdRange(t *testing.T, src, needle string) Range {
	t.Helper()
	return mdFind(t, src, needle, false)
}

func mdItem(t *testing.T, src, needle string) Range {
	t.Helper()
	return mdFind(t, src, needle, true)
}

func mdFind(t *testing.T, src, needle string, item bool) Range {
	t.Helper()
	i := strings.Index(src, needle)
	for _, b := range render.MarkdownBlocks([]byte(src)) {
		if b.Start == i && !item {
			return Range{Start: b.Start, End: b.End, Expect: src[b.Start:b.End]}
		}
		for _, it := range b.Items {
			if it.Start == i {
				return Range{Start: it.Start, End: it.End, Expect: src[it.Start:it.End]}
			}
		}
	}
	t.Fatalf("no block at %q", needle)
	return Range{}
}

func mdOp(kind string, r Range) Op {
	return Op{Op: kind, File: "index.md", Start: r.Start, End: r.End, Expect: r.Expect}
}

func mdApply(src string, ops ...Op) (string, error) {
	out, err := Apply(map[string][]byte{"index.md": []byte(src)}, ops)
	return string(out["index.md"]), err
}

func TestAnnotateMarkdown(t *testing.T) {
	out, err := render.MarkdownEditPage("Plan", "index.md", []byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, c := range []struct{ needle, tag, slice string }{
		{"# Plan", "h1", "# Plan\n"},
		{"First", "p", "First paragraph with <kbd>Ctrl</kbd>.\n"},
		{"- one", "ul", "- one\n- two\n- three\n"},
		{"- two", "li", "- two\n"},
		{"Last", "p", "Last paragraph."},
	} {
		r := mdRange(t, doc, c.needle)
		if r.Expect != c.slice {
			t.Errorf("%s: range holds %q", c.needle, r.Expect)
		}
		if !regexp.MustCompile(fmt.Sprintf(`<%s[^>]* data-vitrine-src="index.md:%d-%d" data-vitrine-edit="md"`, c.tag, r.Start, r.End)).MatchString(s) {
			t.Errorf("%s: not marked in %s", c.needle, s)
		}
	}
	mermaid := mdRange(t, doc, "```mermaid")
	if !strings.Contains(s, fmt.Sprintf(`<pre class="mermaid" data-vitrine-src="index.md:%d-%d">`, mermaid.Start, mermaid.End)) {
		t.Errorf("the diagram is a block but not text-editable: %s", s)
	}
	plain, _ := render.MarkdownPage("Plan", []byte(doc))
	if strings.Contains(string(plain), "data-vitrine") {
		t.Error("normal viewing must not carry marks")
	}
}

func TestMarkdownOps(t *testing.T) {
	head := mdOp("text", mdRange(t, doc, "# Plan"))
	s := "# New plan"
	head.Markdown = &s
	three := mdOp("move", mdItem(t, doc, "- three"))
	one := mdItem(t, doc, "- one")
	three.Ref, three.Place = &one, "before"
	out, err := mdApply(doc, head, three, mdOp("delete", mdRange(t, doc, "First")), mdOp("duplicate", mdRange(t, doc, "Last")))
	if err != nil {
		t.Fatal(err)
	}
	want := "---\ntitle: Plan\n---\n# New plan\n\n- three\n- one\n- two\n\n```mermaid\ngraph TD; A-->B\n```\n\nLast paragraph.\n\nLast paragraph.\n"
	if out != want {
		t.Fatalf("got %q\nwant %q", out, want)
	}
	// The last block, moved up, keeps its own line.
	last := mdOp("move", mdRange(t, doc, "Last"))
	first := mdRange(t, doc, "# Plan")
	last.Ref, last.Place = &first, "before"
	out, err = mdApply(doc, last)
	if err != nil || !strings.HasPrefix(out, "---\ntitle: Plan\n---\nLast paragraph.\n\n# Plan\n") {
		t.Fatalf("got %q, %v", out, err)
	}
}

func TestMarkdownRefusals(t *testing.T) {
	first := mdRange(t, doc, "First")
	for name, text := range map[string]string{
		"new raw HTML":    "First <script>alert(1)</script>",
		"html block":      "<div onclick=x>hi</div>",
		"javascript link": "[click](javascript:alert(1)) <kbd>Ctrl</kbd>",
		"empty":           "  \n",
		"merges the rest": "```\nopen fence",
	} {
		o := mdOp("text", first)
		o.Markdown = &text
		if _, err := mdApply(doc, o); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
	keep := "Second paragraph with <kbd>Ctrl</kbd>."
	o := mdOp("text", first)
	o.Markdown = &keep
	if out, err := mdApply(doc, o); err != nil || !strings.Contains(out, keep+"\n\n- one") {
		t.Fatalf("existing HTML may stay: %q %v", out, err)
	}
	two, three := mdRange(t, doc, "- two"), mdRange(t, doc, "Last")
	cross := mdOp("move", two)
	cross.Ref, cross.Place = &three, "after"
	if _, err := mdApply(doc, cross); !errors.Is(err, errSiblings) {
		t.Errorf("a list item cannot leave its list: %v", err)
	}
	html := mdOp("text", mdRange(t, doc, "# Plan"))
	html.Text = []string{"x"}
	if _, err := mdApply(doc, html); err == nil {
		t.Error("Markdown blocks change as Markdown source")
	}
}

func TestPreviewMarkdown(t *testing.T) {
	two := mdRange(t, doc, "- two")
	out, err := PreviewMarkdown([]byte(doc), two.Start, two.End, "- **deux**")
	if err != nil || out != "<li><strong>deux</strong></li>\n" {
		t.Fatalf("item preview: %q %v", out, err)
	}
	if _, err := PreviewMarkdown([]byte(doc), two.Start, two.End, "- <img src=x onerror=alert(1)>"); err == nil {
		t.Fatal("the preview checks like a save")
	}
}
