package render

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDetectEntry(t *testing.T) {
	cases := []struct {
		paths       []string
		entry, kind string
	}{
		{[]string{"index.html", "App.jsx"}, "index.html", KindHTML},
		{[]string{"App.jsx", "components/Card.jsx"}, "App.jsx", KindReact},
		{[]string{"Dashboard.tsx"}, "Dashboard.tsx", KindReact},
		{[]string{"notes.md", "b.md"}, "b.md", KindMarkdown},
		{[]string{"README.md", "a.md"}, "README.md", KindMarkdown},
		{[]string{"report.html", "style.css"}, "report.html", KindHTML},
		{[]string{"index.canvas", "a.canvas", "boards/a.html"}, "index.canvas", KindCanvas},
		{[]string{"Design.canvas", "boards/a.html", "notes.md"}, "Design.canvas", KindCanvas},
		{[]string{"b.canvas", "a.canvas", "notes.md"}, "a.canvas", KindCanvas},
		{[]string{"boards/a.canvas", "notes.md"}, "notes.md", KindMarkdown},
		{[]string{"index.html", "index.canvas"}, "index.html", KindHTML},
	}
	for _, c := range cases {
		entry, kind := DetectEntry(c.paths)
		if entry != c.entry || kind != c.kind {
			t.Errorf("DetectEntry(%v) = %s %s, want %s %s", c.paths, entry, kind, c.entry, c.kind)
		}
	}
}

func TestBundleRewritesBareImports(t *testing.T) {
	r := New("https://esm.sh", "19", "/_kit/runtime.js")
	files := map[string][]byte{
		"App.jsx":   []byte(`import { motion } from "framer-motion"; import Card from "./Card"; export default function App() { return <Card><motion.div /></Card>; }`),
		"Card.jsx":  []byte(`import "./card.css"; export default function Card({ children }) { return <div className="card">{children}</div>; }`),
		"card.css":  []byte(`.card { padding: 1rem }`),
		"unused.md": []byte(`# not bundled`),
	}
	out, err := r.Bundle("k", func() (map[string][]byte, error) { return files, nil }, "App.jsx", true)
	if err != nil {
		t.Fatal(err)
	}
	js := string(out)
	for _, want := range []string{`https://esm.sh/framer-motion?external=react,react-dom`, `from "react/jsx-runtime"`, `createRoot`, `.card`} {
		if !strings.Contains(js, want) {
			t.Errorf("bundle misses %q", want)
		}
	}
	if _, err := r.Bundle("k2", func() (map[string][]byte, error) {
		return map[string][]byte{"App.jsx": []byte(`export default function App() { return <div> }`)}, nil
	}, "App.jsx", true); err == nil || !strings.Contains(err.Error(), "App.jsx") {
		t.Errorf("syntax errors must name the file, got %v", err)
	}
}

func TestBundleNeverReadsHostFiles(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(secret, []byte("TOP-SECRET-CONTENT"), 0o600); err != nil {
		t.Fatal(err)
	}
	sourceMap := base64.StdEncoding.EncodeToString([]byte(`{"version":3,"sources":["file://` + secret + `"],"mappings":"AAAA"}`))
	r := New("https://esm.sh", "19", "/_kit/runtime.js")
	for name, src := range map[string]string{
		"sourcemap": "export default function App() { return null }\n//# sourceMappingURL=data:application/json;base64," + sourceMap,
		"glob":      "export default async function App() { return import(`." + dir + "/${globalThis.n}.txt`) }",
	} {
		out, err := r.Bundle(name, func() (map[string][]byte, error) { return map[string][]byte{"App.jsx": []byte(src)}, nil }, "App.jsx", true)
		js := string(out)
		if _, m, ok := strings.Cut(js, "sourceMappingURL=data:application/json;base64,"); ok {
			b, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(m))
			js += string(b)
		}
		if strings.Contains(js, "TOP-SECRET") || (err != nil && strings.Contains(err.Error(), "TOP-SECRET")) {
			t.Errorf("%s: bundle leaked a host file", name)
		}
	}
}

func TestInjectAddsCSPWarning(t *testing.T) {
	r := New("https://esm.sh", "19", "/_kit/runtime.js")
	doc := []byte("<!doctype html><html lang=\"fr\"><head><title>x</title></head><body><p>hi</p></body></html>")
	out := string(r.Inject(doc, map[string]any{"v": 1}))
	for _, want := range []string{"window.__VITRINE__=", "/_kit/runtime.js", "securitypolicyviolation", "VITRINE_ARTIFACT_ALLOWED_HOSTS", "<title>x</title>", "<p>hi</p>"} {
		if !strings.Contains(out, want) {
			t.Errorf("injected doc misses %q", want)
		}
	}
}

func TestMarkdownPage(t *testing.T) {
	out, err := MarkdownPage("fallback", []byte("---\ntitle: Plan\n---\n# Plan\n\n> [!WARNING]\n> careful\n\n```mermaid\ngraph TD; A-->B\n```\n\n<script>alert(1)</script>\n"))
	if err != nil {
		t.Fatal(err)
	}
	html := string(out)
	for _, want := range []string{"<title>Plan</title>", `vt-callout--warning`, `<pre class="mermaid">`, "mermaid@11"} {
		if !strings.Contains(html, want) {
			t.Errorf("markdown page misses %q", want)
		}
	}
}

func TestMarkdownTaskCheckboxes(t *testing.T) {
	src := "---\ntitle: Plan\n---\n\n# Plan\n\n- [ ] alpha\n- [x] beta\n  - [ ] gamma\n"
	out, err := MarkdownPage("fallback", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	html := string(out)
	for _, want := range []string{
		box(0, strings.Index(src, "[ ] alpha"), false),
		box(1, strings.Index(src, "[x] beta"), true),
		box(2, strings.Index(src, "[ ] gamma"), false),
		`input.vt-task{cursor:pointer}`,
		`querySelectorAll("input.vt-task")`,
		`"/publish"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("task page misses %q", want)
		}
	}
	if strings.Contains(html, `type="checkbox" disabled`) {
		t.Errorf("task checkboxes must render active, got %s", html)
	}
}

// box is a rendered task checkbox whose "[" sits at byte off of the file.
func box(idx, off int, checked bool) string {
	c := ""
	if checked {
		c = " checked"
	}
	return fmt.Sprintf(`<input%s type="checkbox" class="vt-task" data-idx="%d" data-off="%d">`, c, idx, off)
}

func TestMarkdownTaskCheckboxesInTables(t *testing.T) {
	src := "---\ntitle: Courses\n---\n\n| [ ] Reçu | Produit |\n|---|---|\n| - [ ] | Mewtwo |\n| [x] | Pikachu, see [ ] later |\n| text [ ] | no box |\n\n> - [ ] quoted\n\n<input disabled=\"\" type=\"checkbox\">\n\n```md\n- [ ] in code\n```\n"
	want := []string{
		box(0, strings.Index(src, "[ ] | Mewtwo"), false),
		box(1, strings.Index(src, "[x] | Pikachu"), true),
		box(2, strings.Index(src, "[ ] quoted"), false),
	}
	for name, render := range map[string]func() ([]byte, error){
		"view": func() ([]byte, error) { return MarkdownPage("", []byte(src)) },
		"edit": func() ([]byte, error) { return MarkdownEditPage("", "index.md", []byte(src)) },
	} {
		out, err := render()
		if err != nil {
			t.Fatal(err)
		}
		html := string(out)
		for _, w := range want {
			if !strings.Contains(html, w) {
				t.Errorf("%s: page misses %q", name, w)
			}
		}
		if n := strings.Count(html, `class="vt-task"`); n != len(want) {
			t.Errorf("%s: %d task boxes, want %d (header, mid-cell, raw HTML and code are not tasks)", name, n, len(want))
		}
		if !strings.Contains(html, "<th>[ ] Reçu</th>") || !strings.Contains(html, `<input disabled="" type="checkbox">`) {
			t.Errorf("%s: header cell and raw HTML must stay as written, got %s", name, html)
		}
	}
}

func TestMarkdownSnippetTasksStayDisabled(t *testing.T) {
	out, err := MarkdownSnippet([]byte("- [x] done\n"), false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `<input checked type="checkbox" disabled>`) || strings.Contains(out, "vt-task") {
		t.Errorf("snippet checkboxes are previews, got %s", out)
	}
}

func TestMarkdownTaskScriptOnlyWithTasks(t *testing.T) {
	out, err := MarkdownPage("fallback", []byte("# Plan\n\nA paragraph and a table.\n\n| a | b |\n|---|---|\n| 1 | 2 |\n"))
	if err != nil {
		t.Fatal(err)
	}
	if html := string(out); strings.Contains(html, "vt-task") {
		t.Errorf("pages without task lists must not ship the task script, got %s", html)
	}
}

func TestCanvasPage(t *testing.T) {
	src := []byte(`{"nodes":[
		{"id":"g","type":"group","x":0,"y":0,"width":1000,"height":800,"label":"Phone & tablet"},
		{"id":"b","type":"file","file":"boards/Main.html","x":10,"y":300,"width":390,"height":400},
		{"id":"t","type":"text","text":"# Title\nSome **bold** note","x":10,"y":10,"width":300,"height":100},
		{"id":"p","type":"file","file":"img/a b.png","x":2000,"y":0,"width":100,"height":100},
		{"id":"l","type":"link","url":"javascript:alert(1)","x":3000,"y":0,"width":100,"height":100}
	]}`)
	out := string(CanvasPage("Board", []CanvasDoc{{Label: "Overview", Src: src}}))
	for _, want := range []string{"<h2>Phone &amp; tablet</h2>", "<strong>bold</strong>", `<a href="./boards/Main.html">Main</a>`, `<img src="./img/a b.png"`} {
		if !strings.Contains(out, want) {
			t.Errorf("canvas page misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "javascript:") {
		t.Errorf("canvas page links a javascript: URL")
	}
	// Notes come before the board below them, and the loose picture before the section.
	if i, j := strings.Index(out, "Title"), strings.Index(out, "Main.html"); i > j {
		t.Errorf("reading order: title at %d, board at %d", i, j)
	}
	if !strings.Contains(string(CanvasPage("x", []CanvasDoc{{Label: "x", Src: []byte("{")}})), "not valid JSON Canvas") {
		t.Errorf("invalid JSON shows an error page")
	}
}

func TestCanvasFiles(t *testing.T) {
	got := CanvasFiles([]string{"10 Admin.canvas", "2 Search.canvas", "index.canvas", "b/c.canvas", "notes.md", "1 Home.CANVAS"})
	want := []string{"index.canvas", "1 Home.CANVAS", "2 Search.canvas", "10 Admin.canvas"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("CanvasFiles = %q, want %q", got, want)
	}
	for in, want := range map[string]string{"index.canvas": "Overview", "2 Search.canvas": "Search", "03-flow.canvas": "flow", "2024.canvas": "2024", "Admin.canvas": "Admin"} {
		if got := CanvasLabel(in); got != want {
			t.Errorf("CanvasLabel(%q) = %q, want %q", in, got, want)
		}
	}
	// Several canvases: one section each, named after its tab.
	out := string(CanvasPage("x", []CanvasDoc{{Label: "Home", Src: []byte(`{"nodes":[]}`)}, {Label: "Search", Src: []byte(`{"nodes":[]}`)}}))
	if !strings.Contains(out, "<h2>Home</h2>") || !strings.Contains(out, "<h2>Search</h2>") {
		t.Errorf("tabs are sections: %s", out)
	}
}
