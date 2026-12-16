// Package render turns stored files into documents the browser can run:
// entry detection, React bundling with esbuild, Markdown rendering, HTML injection.
package render

import (
	"mime"
	"path"
	"sort"
	"strings"
)

const (
	KindHTML     = "html"
	KindReact    = "react"
	KindMarkdown = "markdown"
	KindSVG      = "svg"
	KindFiles    = "files"
	// KindCanvas is a JSON Canvas (jsoncanvas.org): pages and pictures laid out on a board.
	KindCanvas = "canvas"
)

var reactEntries = []string{
	"App.tsx", "App.jsx", "app.tsx", "app.jsx", "index.tsx", "index.jsx", "main.tsx", "main.jsx",
	"src/App.tsx", "src/App.jsx", "src/main.tsx", "src/main.jsx", "src/index.tsx", "src/index.jsx",
}

// DetectEntry picks the document served at the artifact root.
func DetectEntry(paths []string) (entry, kind string) {
	set := map[string]bool{}
	for _, p := range paths {
		set[p] = true
	}
	if set["index.html"] {
		return "index.html", KindHTML
	}
	byExt := map[string][]string{}
	for _, p := range paths {
		if !strings.Contains(p, "/") {
			ext := strings.ToLower(path.Ext(p))
			byExt[ext] = append(byExt[ext], p)
		}
	}
	if set["index.canvas"] {
		return "index.canvas", KindCanvas
	}
	if c := byExt[".canvas"]; len(c) == 1 {
		return c[0], KindCanvas
	}
	for _, e := range reactEntries {
		if set[e] {
			return e, KindReact
		}
	}
	for _, ext := range []string{".jsx", ".tsx"} {
		if len(byExt[ext]) == 1 {
			return byExt[ext][0], KindReact
		}
	}
	for _, e := range []string{"index.md", "README.md", "readme.md"} {
		if set[e] {
			return e, KindMarkdown
		}
	}
	if md := byExt[".md"]; len(md) > 0 {
		sort.Strings(md)
		return md[0], KindMarkdown
	}
	if html := append(byExt[".html"], byExt[".htm"]...); len(html) > 0 {
		sort.Strings(html)
		return html[0], KindHTML
	}
	if svg := byExt[".svg"]; len(svg) == 1 {
		return svg[0], KindSVG
	}
	return "", KindFiles
}

var contentTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".htm":   "text/html; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".jsx":   "text/jsx; charset=utf-8",
	".tsx":   "text/tsx; charset=utf-8",
	".ts":    "text/typescript; charset=utf-8",
	".json":  "application/json",
	".md":    "text/markdown; charset=utf-8",
	".txt":   "text/plain; charset=utf-8",
	".csv":   "text/csv; charset=utf-8",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".gif":   "image/gif",
	".webp":  "image/webp",
	".avif":  "image/avif",
	".ico":   "image/x-icon",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".wasm":  "application/wasm",
	".pdf":   "application/pdf",
	".mp4":   "video/mp4",
	".webm":  "video/webm",
	".mp3":   "audio/mpeg",
	".wav":   "audio/wav",
	".xml":   "application/xml",
	".yaml":  "text/yaml; charset=utf-8",
	".yml":   "text/yaml; charset=utf-8",
	".mmd":   "text/plain; charset=utf-8",
}

func ContentType(p string) string {
	ext := strings.ToLower(path.Ext(p))
	if ext == ".canvas" {
		return "application/json"
	}
	if ct, ok := contentTypes[ext]; ok {
		return ct
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

// IsText reports whether a content type holds editable text.
func IsText(ct string) bool {
	return strings.HasPrefix(ct, "text/") || strings.HasPrefix(ct, "application/json") ||
		strings.HasPrefix(ct, "image/svg") || strings.HasPrefix(ct, "application/xml")
}
