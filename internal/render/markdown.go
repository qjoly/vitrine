package render

import (
	"bytes"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	ghtml "github.com/yuin/goldmark/renderer/html"
)

var md = goldmark.New(
	goldmark.WithExtensions(extension.GFM, extension.Footnote, extension.DefinitionList),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
	goldmark.WithRendererOptions(ghtml.WithUnsafe()),
)

var (
	calloutRe  = regexp.MustCompile(`(?s)<blockquote>\s*<p>\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION|DANGER)\]\s*`)
	mermaidRe  = regexp.MustCompile(`(?s)<pre><code class="language-mermaid">(.*?)</code></pre>`)
	frontRe    = regexp.MustCompile(`(?s)\A---\r?\n(.*?)\r?\n---\r?\n`)
	titleField = regexp.MustCompile(`(?m)^title:\s*(.+)$`)
	h1Re       = regexp.MustCompile(`(?m)^#\s+(.+)$`)
)

var calloutKinds = map[string][2]string{
	"NOTE": {"note", "Note"}, "TIP": {"tip", "Tip"}, "IMPORTANT": {"note", "Important"},
	"WARNING": {"warning", "Warning"}, "CAUTION": {"danger", "Caution"}, "DANGER": {"danger", "Danger"},
}

// MarkdownPage renders Markdown into a kit-styled document.
func MarkdownPage(fallbackTitle string, src []byte) ([]byte, error) {
	title := fallbackTitle
	if m := frontRe.FindSubmatch(src); m != nil {
		if t := titleField.FindSubmatch(m[1]); t != nil {
			title = strings.Trim(strings.TrimSpace(string(t[1])), `"'`)
		}
		src = src[len(m[0]):]
	} else if t := h1Re.FindSubmatch(src); t != nil && fallbackTitle == "" {
		title = strings.TrimSpace(string(t[1]))
	}
	var buf bytes.Buffer
	if err := md.Convert(src, &buf); err != nil {
		return nil, err
	}
	out := buf.String()
	out = calloutRe.ReplaceAllStringFunc(out, func(s string) string {
		k := calloutKinds[calloutRe.FindStringSubmatch(s)[1]]
		return `<blockquote class="vt-callout vt-callout--` + k[0] + `"><p><strong class="vt-callout__title">` + k[1] + `</strong> `
	})
	hasMermaid := mermaidRe.MatchString(out)
	out = mermaidRe.ReplaceAllString(out, `<pre class="mermaid">$1</pre>`)
	hasCode := strings.Contains(out, `<code class="language-`)

	var scripts strings.Builder
	if hasMermaid {
		scripts.WriteString(`<script type="module">
import mermaid from "https://cdn.jsdelivr.net/npm/mermaid@11/dist/mermaid.esm.min.mjs";
const root = document.documentElement;
const nodes = [...document.querySelectorAll("pre.mermaid")];
nodes.forEach((n) => (n.dataset.src = n.textContent));
// Diagrams use the kit tokens and redraw when the app switches theme.
async function draw() {
  const css = getComputedStyle(root), v = (n) => css.getPropertyValue(n).trim();
  const t = root.dataset.theme;
  const dark = t ? t === "dark" : matchMedia("(prefers-color-scheme: dark)").matches;
  mermaid.initialize({ startOnLoad: false, theme: "base", fontFamily: "Inter Variable, Inter, system-ui, sans-serif", themeVariables: {
    darkMode: dark, background: v("--vt-bg"), fontSize: "15px",
    primaryColor: v("--vt-surface"), primaryTextColor: v("--vt-ink"), primaryBorderColor: v("--vt-border-strong"),
    secondaryColor: v("--vt-surface-2"), tertiaryColor: v("--vt-bg-subtle"), lineColor: v("--vt-muted"),
    textColor: v("--vt-ink-2"), edgeLabelBackground: v("--vt-bg"), clusterBkg: v("--vt-bg-subtle"), clusterBorder: v("--vt-border"),
  } });
  nodes.forEach((n) => { n.removeAttribute("data-processed"); n.textContent = n.dataset.src; });
  await mermaid.run({ nodes });
}
// One draw at a time: resetting a diagram mid-render breaks mermaid.
let drawing = Promise.resolve();
const redraw = () => (drawing = drawing.then(draw).catch(console.error));
redraw();
new MutationObserver(redraw).observe(root, { attributes: true, attributeFilter: ["data-theme"] });
</script>`)
	}
	if hasCode {
		scripts.WriteString(`<script src="https://cdn.jsdelivr.net/npm/@highlightjs/cdn-assets@11/highlight.min.js"></script>
<script>window.hljs && hljs.highlightAll();</script>`)
	}
	head := `<style>
.hljs-keyword,.hljs-selector-tag,.hljs-built_in{color:var(--vt-chart-4,#7c5cff)}
.hljs-string,.hljs-attr{color:var(--vt-chart-2,#16a34a)}
.hljs-number,.hljs-literal{color:var(--vt-chart-3,#d97706)}
.hljs-comment{color:var(--vt-muted,#6b6760);font-style:italic}
.hljs-title,.hljs-function{color:var(--vt-chart-1,#2563eb)}
pre.mermaid{background:none;border:0;text-align:center}
</style>`
	body := `<body class="vt"><main class="vt-page"><article class="vt-prose vt-container">` + out + `</article></main>` + scripts.String() + `</body>`
	return shell(title, head, body), nil
}
