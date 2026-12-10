package render

import (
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
