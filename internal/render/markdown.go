package render

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	ghtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var mdOptions = []goldmark.Option{
	goldmark.WithExtensions(extension.GFM, extension.Footnote, extension.DefinitionList),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
	goldmark.WithRendererOptions(ghtml.WithUnsafe()),
}

var (
	md = goldmark.New(mdOptions...)
	// mdEdit also renders attributes on code blocks, for the visual editor.
	mdEdit = goldmark.New(append(mdOptions, goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(codeRenderer{}, 100))))...)
)

var (
	calloutRe  = regexp.MustCompile(`(?s)<blockquote([^>]*)>\s*<p>\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION|DANGER)\]\s*`)
	mermaidRe  = regexp.MustCompile(`(?s)<pre([^>]*)><code class="language-mermaid">(.*?)</code></pre>`)
	taskBoxRe  = regexp.MustCompile(`<input ([^>]*?)disabled=""([^>]*?)>`)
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
	return markdownPage(fallbackTitle, src, "")
}

// MarkdownEditPage is MarkdownPage with each block marked with its source range in file.
func MarkdownEditPage(fallbackTitle, file string, src []byte) ([]byte, error) {
	return markdownPage(fallbackTitle, src, file)
}

func markdownPage(fallbackTitle string, src []byte, editFile string) ([]byte, error) {
	full, title := src, fallbackTitle
	if m := frontRe.FindSubmatch(src); m != nil {
		if t := titleField.FindSubmatch(m[1]); t != nil {
			title = strings.Trim(strings.TrimSpace(string(t[1])), `"'`)
		}
		src = src[len(m[0]):]
	} else if t := h1Re.FindSubmatch(src); t != nil && fallbackTitle == "" {
		title = strings.TrimSpace(string(t[1]))
	}
	var buf bytes.Buffer
	if editFile == "" {
		if err := md.Convert(src, &buf); err != nil {
			return nil, err
		}
	} else {
		doc, off := annotateMarkdown(full, editFile)
		if err := mdEdit.Renderer().Render(&buf, full[off:], doc); err != nil {
			return nil, err
		}
	}
	hasMermaid := mermaidRe.MatchString(buf.String())
	out := postMarkdown(buf.String())
	// Task checkboxes become interactive: rank in document order (goldmark renders
	// them in source order) so the injected script can flip the matching source line.
	taskIdx := 0
	out = taskBoxRe.ReplaceAllStringFunc(out, func(s string) string {
		if !strings.Contains(s, `type="checkbox"`) {
			return s
		}
		checked := ""
		if strings.Contains(s, `checked=""`) {
			checked = ` checked`
		}
		box := `<input` + checked + ` type="checkbox" class="vt-task" data-idx="` + strconv.Itoa(taskIdx) + `">`
		taskIdx++
		return box
	})
	hasTasks := taskIdx > 0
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
	if hasTasks {
		scripts.WriteString(taskScript)
	}
	head := `<style>
.hljs-keyword,.hljs-selector-tag,.hljs-built_in{color:var(--vt-chart-4,#7c5cff)}
.hljs-string,.hljs-attr{color:var(--vt-chart-2,#16a34a)}
.hljs-number,.hljs-literal{color:var(--vt-chart-3,#d97706)}
.hljs-comment{color:var(--vt-muted,#6b6760);font-style:italic}
.hljs-title,.hljs-function{color:var(--vt-chart-1,#2563eb)}
pre.mermaid{background:none;border:0;text-align:center}
` + taskStyle(hasTasks) + `</style>`
	body := `<body class="vt"><main class="vt-page"><article class="vt-prose vt-container">` + out + `</article></main>` + scripts.String() + `</body>`
	return shell(title, head, body), nil
}

func taskStyle(hasTasks bool) string {
	if !hasTasks {
		return ""
	}
	return "input.vt-task{cursor:pointer}\n"
}

// taskScript persists task list toggles in the markdown source: flipping the
// idx-th "- [ ]"/"- [x]" line publishes a new artifact version through the
// runtime API (the server enforces the editor role; base_version keeps the
// same optimistic concurrency as the code editor). Viewers get disabled boxes.
const taskScript = `<script type="module">
const boot = window.__VITRINE__ || {};
const art = boot.artifact || {};
const boxes = [...document.querySelectorAll("input.vt-task")];
const can = boot.can || {};
const editable = can["files.write"] === true || art.role === "owner" || art.role === "editor";
if (!editable) {
  boxes.forEach((b) => (b.disabled = true));
} else {
  const api = String(boot.api || "");
  // The source file behind this page: the .md in the URL, else the entry file.
  let doc = "", src = null;
  const m = location.pathname.match(/\/c\/[^/]+\/(.+)$/);
  if (m && /\.md$/i.test(m[1])) {
    doc = decodeURIComponent(m[1]);
    src = location.pathname + "?raw=1";
  }
  const enc = (p) => p.split("/").map(encodeURIComponent).join("/");
  const candidates = [];
  const entry = String(art.entry || "");
  if (/\.md$/i.test(entry) && entry !== doc) candidates.push(entry);
  for (const c of ["index.md", "README.md"]) if (c !== doc && !candidates.includes(c)) candidates.push(c);
  const findDoc = async () => {
    if (src) return;
    for (const p of candidates) {
      const u = new URL("./" + enc(p), location.href).href + "?raw=1";
      const r = await fetch(u, { cache: "no-store" });
      if (r.ok) { doc = p; src = u; return; }
    }
    throw new Error("no markdown source found");
  };
  // setTask rewrites the idx-th task marker, skipping front matter and fenced
  // code the way the renderer does (indented code is not skipped: keep task
  // lists out of it).
  const setTask = (text, idx, checked) => {
    let head = "", body = text;
    const fm = /^---\r?\n[\s\S]*?\r?\n---\r?\n/.exec(text);
    if (fm) { head = fm[0]; body = text.slice(fm[0].length); }
    const mark = /^([ \t]*(?:[-*+]|\d{1,9}[.)]) \[)([ xX])(\])(?=[ \r]|$)/;
    let fence = "", n = -1;
    const lines = body.split("\n");
    for (let i = 0; i < lines.length; i++) {
      const line = lines[i];
      const f = /^ {0,3}(` + "`" + `{3,}|~{3,})/.exec(line);
      if (f) {
        if (!fence) fence = f[1][0];
        else if (f[1][0] === fence && /^ {0,3}(` + "`" + `{3,}|~{3,})\s*$/.test(line)) fence = "";
        continue;
      }
      if (fence) continue;
      const hit = mark.exec(line);
      if (!hit) continue;
      if (++n === idx) {
        lines[i] = line.slice(0, hit[1].length) + (checked ? "x" : " ") + "]" + line.slice(hit[0].length);
        return head + lines.join("\n");
      }
    }
    return null;
  };
  let chain = null; // { base, content } of our last publish, to keep editing on top of it
  boxes.forEach((b) => b.addEventListener("change", async () => {
    const idx = Number(b.dataset.idx);
    b.disabled = true;
    try {
      await findDoc();
      let base = "", content;
      if (chain) { base = chain.base; content = chain.content; }
      else {
        const r = await fetch(src, { cache: "no-store" });
        if (!r.ok) throw new Error("cannot read " + doc);
        content = await r.text();
      }
      const next = setTask(content, idx, b.checked);
      if (next === null) throw new Error("task " + idx + " not found in " + doc);
      const res = await fetch(api + "/publish", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          doc: doc,
          content: next,
          base_version: base,
          message: (b.checked ? "Check " : "Uncheck ") + "task " + (idx + 1) + " in " + doc,
        }),
      });
      if (!res.ok) throw new Error("save failed (" + res.status + ")");
      const j = await res.json().catch(() => null);
      chain = { base: (j && j.version && j.version.id) || "", content: next };
    } catch (err) {
      b.checked = !b.checked; // optimistic flip rolled back
      b.title = "Vitrine: could not save this change";
      console.error("vt-task:", err);
    } finally {
      b.disabled = false;
    }
  }));
}
</script>`

// postMarkdown turns GitHub callouts and mermaid fences into kit markup.
func postMarkdown(out string) string {
	out = calloutRe.ReplaceAllStringFunc(out, func(s string) string {
		m := calloutRe.FindStringSubmatch(s)
		k := calloutKinds[m[2]]
		return `<blockquote class="vt-callout vt-callout--` + k[0] + `"` + m[1] + `><p><strong class="vt-callout__title">` + k[1] + `</strong> `
	})
	return mermaidRe.ReplaceAllString(out, `<pre class="mermaid"$1>$2</pre>`)
}

// MarkdownSnippet renders blocks for the visual editor's preview; items renders list items without their list.
func MarkdownSnippet(src []byte, items bool) (string, error) {
	var buf bytes.Buffer
	doc := md.Parser().Parse(text.NewReader(src))
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		if !items || n.Kind() != ast.KindList {
			if err := md.Renderer().Render(&buf, src, n); err != nil {
				return "", err
			}
			continue
		}
		for it := n.FirstChild(); it != nil; it = it.NextSibling() {
			if err := md.Renderer().Render(&buf, src, it); err != nil {
				return "", err
			}
		}
	}
	return postMarkdown(buf.String()), nil
}

// codeRenderer writes code blocks as goldmark does, plus the node's attributes on <pre>.
type codeRenderer struct{}

func (codeRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindCodeBlock, renderCode)
	reg.Register(ast.KindFencedCodeBlock, renderCode)
}

func renderCode(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		_, _ = w.WriteString("</code></pre>\n")
		return ast.WalkContinue, nil
	}
	_, _ = w.WriteString("<pre")
	ghtml.RenderAttributes(w, n, nil)
	_, _ = w.WriteString("><code")
	if f, ok := n.(*ast.FencedCodeBlock); ok {
		if lang := f.Language(source); lang != nil {
			_, _ = w.WriteString(` class="language-`)
			ghtml.DefaultWriter.Write(w, lang)
			_ = w.WriteByte('"')
		}
	}
	_ = w.WriteByte('>')
	lines := n.Lines()
	for i := range lines.Len() {
		line := lines.At(i)
		ghtml.DefaultWriter.RawWrite(w, line.Value(source))
	}
	return ast.WalkContinue, nil
}
