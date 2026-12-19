package render

import (
	"bytes"
	"container/list"
	"encoding/json"
	"fmt"
	"html"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/evanw/esbuild/pkg/api"
)

// EntryScript is the virtual module served for React artifacts.
const EntryScript = "__vitrine_entry.js"

type Renderer struct {
	ESM          string // e.g. https://esm.sh
	ReactVersion string
	RuntimeURL   string // path of runtime.js on the content origin
	cache        *lru
}

func New(esm, reactVersion, runtimeURL string) *Renderer {
	return &Renderer{ESM: esm, ReactVersion: reactVersion, RuntimeURL: runtimeURL, cache: newLRU(256)}
}

var (
	headTag    = regexp.MustCompile(`(?i)<head(\s[^>]*)?>`)
	htmlTag    = regexp.MustCompile(`(?i)<html(\s[^>]*)?>`)
	doctypeTag = regexp.MustCompile(`(?i)<!doctype[^>]*>`)
)

// cspWarning listens for securitypolicyviolation and shows a dismissible banner naming
// the blocked host and directive, so a page whose font/script/fetch was blocked by the
// network policy says why (and which env var would allow it) instead of failing silently.
var cspWarning = `<script>(function(){
var seen={};
function banner(e){
var k=e.violatedDirective+"|"+e.blockedURI;
if(seen[k])return;seen[k]=1;
var fr=/^fr/i.test(document.documentElement.lang||"");
var host=e.blockedURI;try{host=new URL(e.blockedURI).host}catch(_){}
var msg=(fr?"Ressource bloquée par la politique réseau de Vitrine : ":"Resource blocked by the Vitrine network policy: ")+host+" ("+e.violatedDirective+"). "+(fr?"Ajoute cet hôte à VITRINE_ARTIFACT_ALLOWED_HOSTS pour l'autoriser.":"Add this host to VITRINE_ARTIFACT_ALLOWED_HOSTS to allow it.");
var d=document.createElement("div");
d.setAttribute("style","position:fixed;z-index:2147483647;left:0;right:0;bottom:0;display:flex;gap:10px;align-items:center;background:#7a1f1f;color:#fff;font:13px/1.45 system-ui,sans-serif;padding:9px 14px;");
var s=document.createElement("span");s.textContent=msg;s.style.flex="1";
var b=document.createElement("button");b.textContent=fr?"Fermer":"Dismiss";
b.setAttribute("style","flex:none;border:0;border-radius:4px;background:#fff;color:#7a1f1f;padding:3px 12px;font:inherit;cursor:pointer");
b.onclick=function(){d.remove()};
d.appendChild(s);d.appendChild(b);
(document.body||document.documentElement).appendChild(d);
}
document.addEventListener("securitypolicyviolation",function(e){
if(document.body)banner(e);else document.addEventListener("DOMContentLoaded",function(){banner(e)});
});
})();</script>`

// Inject inserts the boot config, the runtime and the CSP-violation warning at the top of <head>.
func (r *Renderer) Inject(doc []byte, boot any) []byte {
	b, _ := json.Marshal(boot)
	snippet := []byte(`<script>window.__VITRINE__=` + string(b) + `</script><script src="` + r.RuntimeURL + `"></script>` + cspWarning)
	if loc := headTag.FindIndex(doc); loc != nil {
		return splice(doc, loc[1], snippet)
	}
	wrapped := append(append([]byte("<head>"), snippet...), "</head>"...)
	if loc := htmlTag.FindIndex(doc); loc != nil {
		return splice(doc, loc[1], wrapped)
	}
	if loc := doctypeTag.FindIndex(doc); loc != nil {
		return splice(doc, loc[1], wrapped)
	}
	return append(wrapped, doc...)
}

func splice(doc []byte, at int, ins []byte) []byte {
	out := make([]byte, 0, len(doc)+len(ins))
	out = append(out, doc[:at]...)
	out = append(out, ins...)
	return append(out, doc[at:]...)
}

func shell(title, head, body string) []byte {
	return []byte(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>` + html.EscapeString(title) + `</title>
<link rel="stylesheet" href="/_kit/kit.css">
` + head + `
</head>
` + body + `
</html>`)
}

// ReactShell is the document that hosts a React artifact.
func (r *Renderer) ReactShell(title string) []byte {
	v := r.ReactVersion
	imports := map[string]string{
		"react":            r.ESM + "/react@" + v,
		"react/":           r.ESM + "/react@" + v + "/",
		"react-dom":        r.ESM + "/react-dom@" + v + "?external=react",
		"react-dom/client": r.ESM + "/react-dom@" + v + "/client?external=react",
		"react-dom/server": r.ESM + "/react-dom@" + v + "/server?external=react",
	}
	im, _ := json.Marshal(map[string]any{"imports": imports})
	head := `<script type="importmap">` + string(im) + `</script>
<script src="https://cdn.jsdelivr.net/npm/@tailwindcss/browser@4"></script>
<style>html,body{margin:0;min-height:100%}#root{min-height:100vh}</style>`
	body := `<body>
<div id="root"></div>
<script type="module" src="./` + EntryScript + `"></script>
</body>`
	return shell(title, head, body)
}

// sourceMapComment matches what esbuild's lexer takes for a source map reference.
var sourceMapComment = regexp.MustCompile(`(//|/\*)([#@]) sourceMappingURL=`)

var mountsItself = regexp.MustCompile(`createRoot\s*\(|ReactDOM\.render\s*\(|hydrateRoot\s*\(`)

// Bundle compiles a JS/TS/JSX entry and its relative imports into one ES module.
// Bare imports are left to the import map (react) or rewritten to the ESM CDN.
// With mount set, the default export is rendered into #root unless the file mounts itself.
func (r *Renderer) Bundle(cacheKey string, load func() (map[string][]byte, error), entry string, mount bool) ([]byte, error) {
	key := cacheKey + "|" + entry + fmt.Sprint(mount)
	if b, ok := r.cache.get(key); ok {
		return b, nil
	}
	files, err := load()
	if err != nil {
		return nil, err
	}
	stdin := fmt.Sprintf("import %q;", "./"+entry)
	if mount && !mountsItself.Match(files[entry]) {
		stdin = fmt.Sprintf(`import * as M from %q;
import { createRoot } from "react-dom/client";
import { createElement } from "react";
const C = M.default ?? Object.values(M).find((v) => typeof v === "function");
const el = document.getElementById("root");
if (C) createRoot(el).render(createElement(C));
else el.textContent = "This React artifact has no default export.";`, "./"+entry)
	}
	res := api.Build(api.BuildOptions{
		Stdin:         &api.StdinOptions{Contents: stdin, ResolveDir: "/", Sourcefile: "vitrine-entry.js", Loader: api.LoaderJS},
		AbsWorkingDir: "/",
		Bundle:        true,
		Write:         false,
		Outfile:       "/out.js",
		Format:        api.FormatESModule,
		Target:        api.ES2020,
		Platform:      api.PlatformBrowser,
		JSX:           api.JSXAutomatic,
		Sourcemap:     api.SourceMapInline,
		// esbuild fills missing sources from the host disk.
		SourcesContent: api.SourcesContentExclude,
		Charset:        api.CharsetUTF8,
		LogLevel:       api.LogLevelSilent,
		Plugins:        []api.Plugin{r.vfs(files)},
	})
	if len(res.Errors) > 0 {
		msgs := api.FormatMessages(res.Errors, api.FormatMessagesOptions{Kind: api.ErrorMessage})
		return nil, fmt.Errorf("%s", strings.Join(msgs, "\n"))
	}
	for _, f := range res.OutputFiles {
		if strings.HasSuffix(f.Path, ".js") {
			r.cache.put(key, f.Contents)
			return f.Contents, nil
		}
	}
	return nil, fmt.Errorf("bundle produced no output")
}

func isReact(p string) bool {
	return p == "react" || p == "react-dom" || strings.HasPrefix(p, "react/") || strings.HasPrefix(p, "react-dom/")
}

func (r *Renderer) vfs(files map[string][]byte) api.Plugin {
	return api.Plugin{Name: "vitrine", Setup: func(b api.PluginBuild) {
		b.OnResolve(api.OnResolveOptions{Filter: ".*"}, func(a api.OnResolveArgs) (api.OnResolveResult, error) {
			p := a.Path
			switch {
			case strings.HasPrefix(p, "http://"), strings.HasPrefix(p, "https://"), strings.HasPrefix(p, "data:"):
				return api.OnResolveResult{Path: p, External: true}, nil
			case strings.HasPrefix(p, "."), strings.HasPrefix(p, "/"):
				dir := a.ResolveDir
				if dir == "" {
					dir = "/"
				}
				full := path.Clean(path.Join(dir, p))
				if strings.HasPrefix(p, "/") {
					full = path.Clean(p)
				}
				if found := resolveVFS(files, full); found != "" {
					return api.OnResolveResult{Path: found, Namespace: "vfs"}, nil
				}
				return api.OnResolveResult{}, fmt.Errorf("cannot find %q (imported from %s)", p, a.Importer)
			case isReact(p):
				return api.OnResolveResult{Path: p, External: true}, nil
			default:
				return api.OnResolveResult{Path: r.ESM + "/" + p + "?external=react,react-dom", External: true}, nil
			}
		})
		// Glob imports (import(`./${x}`)) skip OnResolve and reach the host disk: refuse those loads.
		b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "file"}, func(api.OnLoadArgs) (api.OnLoadResult, error) {
			return api.OnLoadResult{}, fmt.Errorf("dynamic import paths are not supported")
		})
		b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "vfs"}, func(a api.OnLoadArgs) (api.OnLoadResult, error) {
			data := files[strings.TrimPrefix(a.Path, "/")]
			contents := string(data)
			loader := api.LoaderJSX
			switch strings.ToLower(path.Ext(a.Path)) {
			case ".ts", ".mts":
				loader = api.LoaderTS
			case ".tsx":
				loader = api.LoaderTSX
			case ".json":
				loader = api.LoaderJSON
			case ".css":
				s, _ := json.Marshal(contents)
				contents = "const s=document.createElement('style');s.textContent=" + string(s) + ";document.head.appendChild(s);"
			case ".md", ".txt", ".csv", ".svg", ".html":
				loader = api.LoaderText
			case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".woff", ".woff2":
				loader = api.LoaderDataURL
			}
			if loader != api.LoaderText && loader != api.LoaderDataURL {
				// esbuild would read a referenced source map from the host disk.
				contents = sourceMapComment.ReplaceAllString(contents, "${1}${2} sourceMappingURL_=")
			}
			return api.OnLoadResult{Contents: &contents, Loader: loader, ResolveDir: path.Dir(a.Path)}, nil
		})
	}}
}

var resolveExts = []string{"", ".tsx", ".ts", ".jsx", ".js", ".mjs", ".json", ".css", "/index.tsx", "/index.ts", "/index.jsx", "/index.js"}

func resolveVFS(files map[string][]byte, full string) string {
	base := strings.TrimPrefix(full, "/")
	for _, ext := range resolveExts {
		if _, ok := files[base+ext]; ok {
			return "/" + base + ext
		}
	}
	return ""
}

// SVGPage centres a single SVG.
func SVGPage(title, file string) []byte {
	return shell(title, `<style>body{margin:0;min-height:100vh;display:grid;place-items:center;background:var(--vt-bg,#fff)}img{max-width:100%;max-height:100vh}</style>`,
		`<body><img src="./`+html.EscapeString(file)+`" alt="`+html.EscapeString(title)+`"></body>`)
}

// FilesPage lists files when no entry document exists.
func FilesPage(title string, files []string) []byte {
	sort.Strings(files)
	var b bytes.Buffer
	for _, f := range files {
		fmt.Fprintf(&b, `<li><a href="./%s"><code>%s</code></a></li>`, html.EscapeString(f), html.EscapeString(f))
	}
	return shell(title, "", `<body class="vt"><main class="vt-page vt-container"><article class="vt-prose"><h1>`+html.EscapeString(title)+
		`</h1><p>This artifact has no entry document. Its files:</p><ul>`+b.String()+`</ul></article></main></body>`)
}

// ErrorPage renders a friendly error inside the sandbox (e.g. a React build failure).
func ErrorPage(title, msg string) []byte {
	return shell(title, `<style>pre{white-space:pre-wrap}</style>`, `<body class="vt"><main class="vt-page vt-container"><article class="vt-prose">
<h1>This page could not be built</h1><pre><code>`+html.EscapeString(msg)+`</code></pre></article></main></body>`)
}

type lru struct {
	mu    sync.Mutex
	max   int
	ll    *list.List
	items map[string]*list.Element
}

type lruEntry struct {
	key string
	val []byte
}

func newLRU(max int) *lru { return &lru{max: max, ll: list.New(), items: map[string]*list.Element{}} }

func (c *lru) get(k string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.items[k]; ok {
		c.ll.MoveToFront(e)
		return e.Value.(*lruEntry).val, true
	}
	return nil, false
}

func (c *lru) put(k string, v []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.items[k]; ok {
		e.Value.(*lruEntry).val = v
		c.ll.MoveToFront(e)
		return
	}
	c.items[k] = c.ll.PushFront(&lruEntry{k, v})
	if c.ll.Len() > c.max {
		last := c.ll.Back()
		c.ll.Remove(last)
		delete(c.items, last.Value.(*lruEntry).key)
	}
}
