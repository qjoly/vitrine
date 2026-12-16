package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"maps"
	"math"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/render"
	"github.com/qjoly/vitrine/internal/store"
	"github.com/qjoly/vitrine/internal/visual"
)

var defaultCDNs = []string{
	"https://cdn.jsdelivr.net", "https://unpkg.com", "https://cdnjs.cloudflare.com", "https://esm.sh",
	"https://cdn.tailwindcss.com", "https://fonts.googleapis.com", "https://fonts.gstatic.com",
}

func (s *Server) contentRoutes(m *http.ServeMux) {
	for _, method := range []string{"GET", "PUT", "POST", "DELETE", "OPTIONS"} {
		m.HandleFunc(method+" /c/{token}/{path...}", s.content)
	}
	m.HandleFunc("GET /_kit/{path...}", s.kitAsset)
}

// contentCSP sandboxes every artifact response into an opaque origin.
// framed pages are loaded by another artifact's page (vitrine.embedURL): no frame-ancestors
// source matches its opaque origin, not even *, so they go without one.
func (s *Server) contentCSP(embed, framed bool) string {
	co := s.cfg.ContentOrigin()
	var hosts []string
	switch s.cfg.Network {
	case "open":
		hosts = []string{"https:", "wss:"}
	case "cdn":
		hosts = append(append([]string{}, defaultCDNs...), s.cfg.AllowedHosts...)
		if u, err := url.Parse(s.cfg.ESMCDN); err == nil && u.Host != "" {
			if h := u.Scheme + "://" + u.Host; !slices.Contains(hosts, h) {
				hosts = append(hosts, h)
			}
		}
	default:
		hosts = s.cfg.AllowedHosts
	}
	h := strings.Join(hosts, " ")
	img := "* data: blob:"
	if s.cfg.Network == "none" {
		img = "'self' " + co + " data: blob: " + h
	}
	ancestors := "; frame-ancestors " + s.cfg.PublicOrigin()
	if embed {
		ancestors = "; frame-ancestors *"
	}
	if framed {
		ancestors = ""
	}
	return "sandbox allow-scripts allow-forms allow-popups allow-popups-to-escape-sandbox allow-modals allow-downloads; " +
		fmt.Sprintf("default-src 'self' %[1]s data: blob: %[2]s; script-src 'self' %[1]s 'unsafe-inline' 'unsafe-eval' blob: %[2]s; "+
			"style-src 'self' %[1]s 'unsafe-inline' %[2]s; font-src 'self' %[1]s data: %[2]s; img-src %[3]s; media-src %[3]s; "+
			"connect-src 'self' %[1]s %[2]s; worker-src 'self' %[1]s blob:; frame-src 'self' %[1]s blob: data: %[2]s; "+
			"base-uri 'self' %[1]s%[4]s", co, h, img, ancestors)
}

func cors(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Methods", "GET, PUT, POST, DELETE, OPTIONS")
	h.Set("Access-Control-Allow-Headers", "Content-Type")
	h.Set("Access-Control-Max-Age", "600")
}

func (s *Server) kitAsset(w http.ResponseWriter, r *http.Request) {
	p := r.PathValue("path")
	cors(w)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	if p == "kit.css" {
		b, err := fs.ReadFile(s.kit, "kit.css")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		// Admin branding overrides the kit accent.
		accent := s.svc.Settings(r.Context()).AccentColor
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write(b)
		_, _ = fmt.Fprintf(w, "\n:root{--vt-accent:%s;--vt-accent-contrast:%s}\n", accent, contrastOn(accent))
		return
	}
	if strings.HasSuffix(p, ".html") {
		w.Header().Set("Content-Security-Policy", s.contentCSP(false, false))
	}
	if _, err := fs.Stat(s.kit, p); err != nil {
		http.NotFound(w, r)
		return
	}
	if strings.HasPrefix(p, "fonts/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	http.ServeFileFS(w, r, s.kit, p)
}

func (s *Server) contentError(w http.ResponseWriter, status int, title, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", s.contentCSP(false, false))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<link rel="stylesheet" href="/_kit/kit.css"><title>%[1]s</title></head><body class="vt"><main class="vt-page vt-container" style="display:grid;place-items:center;min-height:80vh">
<div class="vt-empty"><h1>%[1]s</h1><p class="vt-muted">%[2]s</p></div></main></body></html>`, html.EscapeString(title), html.EscapeString(msg))
}

func (s *Server) content(w http.ResponseWriter, r *http.Request) {
	cors(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	tok := r.PathValue("token")
	claims, err := s.svc.VerifyView(tok)
	if err != nil {
		if strings.Contains(r.URL.Path, "/_api/") {
			writeErr(w, &app.Error{Status: 403, Code: "forbidden", Message: "this link expired; reload the page"})
			return
		}
		s.contentError(w, 403, "This link expired", "Reload the page in Vitrine to get a fresh one.")
		return
	}
	a, u, err := s.svc.CheckView(r.Context(), claims)
	if err != nil {
		if strings.Contains(r.URL.Path, "/_api/") {
			writeErr(w, err)
			return
		}
		s.contentError(w, 403, "Access revoked", "You no longer have access to this artifact.")
		return
	}
	if rest, ok := strings.CutPrefix(r.PathValue("path"), "_api/"); ok {
		s.runtimeAPI(w, r, tok, claims, a, u, rest)
		return
	}
	if id, ok := strings.CutPrefix(r.PathValue("path"), "_blob/"); ok {
		s.serveAsset(w, r, a, id)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	v, err := s.store.VersionByID(r.Context(), claims.V)
	if err != nil || v.ArtifactID != a.ID {
		s.contentError(w, 404, "Version not found", "This version no longer exists.")
		return
	}
	s.serveVersionFile(w, r, tok, claims, a, u, v, r.PathValue("path"))
}

func (s *Server) boot(r *http.Request, tok string, c *app.ViewClaims, a *store.Artifact, u *store.User, v *store.Version) map[string]any {
	role, _ := s.svc.Role(r.Context(), a, &app.Actor{User: u})
	b := map[string]any{
		"v":        1,
		"api":      s.svc.ContentBase(tok) + "_api",
		"app":      s.cfg.PublicOrigin(),
		"artifact": map[string]any{"id": a.ID, "title": a.Title, "version": v.Number, "role": role, "entry": v.Entry},
		"user":     nil,
		"ai":       s.aiLimits(u),
		"ls":       s.svc.LocalStorageSnapshot(r.Context(), c),
	}
	if u != nil {
		b["user"] = runtimeUser(u)
	}
	// What the viewer may do, for the page to offer only those controls (the server still enforces).
	edit := role == "owner" || role == "editor"
	b["can"] = map[string]bool{"data.write": u != nil && s.svc.DemoPublic(a, u) == nil, "files.write": edit, "assets.write": edit, "people.add": role == "owner"}
	if c.X && edit {
		b["edit"] = true
	}
	if c.F {
		b["framed"] = true
	}
	return b
}

func (s *Server) serveVersionFile(w http.ResponseWriter, r *http.Request, tok string, c *app.ViewClaims, a *store.Artifact, u *store.User, v *store.Version, p string) {
	h := w.Header()
	h.Set("Content-Security-Policy", s.contentCSP(c.M, c.F))
	h.Set("Referrer-Policy", "no-referrer")
	page := func(doc []byte) {
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		_, _ = w.Write(s.render.Inject(doc, s.boot(r, tok, c, a, u, v)))
	}
	loadAll := func() (map[string][]byte, error) { return s.store.ReadAll(r.Context(), v.ID) }
	readFile := func(p string) (*store.File, []byte, error) { return s.store.ReadFile(r.Context(), v.ID, p) }
	bundleKey, cache := v.ID, "private, max-age=3600"
	// The visual editor gets pages marked with their source ranges, for editors only.
	marks := c.X && s.svc.CanVisualEdit(r.Context(), a, u)
	if marks {
		cache = "no-store"
	}
	// Editors previewing live edits get the unsaved text over the version's files.
	if c.L {
		cache = "no-store"
		if draft, rev := s.svc.LiveDraft(r.Context(), a, u, v.ID); len(draft) > 0 {
			bundleKey = fmt.Sprintf("%s~%d", v.ID, rev)
			readFile = func(p string) (*store.File, []byte, error) {
				if d, ok := draft[p]; ok {
					return &store.File{Path: p, ContentType: render.ContentType(p), Size: int64(len(d))}, d, nil
				}
				return s.store.ReadFile(r.Context(), v.ID, p)
			}
			loadAll = func() (map[string][]byte, error) {
				all, err := s.store.ReadAll(r.Context(), v.ID)
				if err != nil {
					return nil, err
				}
				maps.Copy(all, draft)
				return all, nil
			}
		}
	}

	if p == "" {
		switch v.Kind {
		case render.KindReact:
			page(s.render.ReactShell(a.Title))
			return
		case render.KindFiles:
			files, _ := s.store.Files(r.Context(), v.ID)
			names := make([]string, 0, len(files))
			for _, f := range files {
				names = append(names, f.Path)
			}
			page(render.FilesPage(a.Title, names))
			return
		case render.KindSVG:
			page(render.SVGPage(a.Title, v.Entry))
			return
		}
		p = v.Entry
	}
	if p == render.EntryScript && v.Kind == render.KindReact {
		js, err := s.render.Bundle(bundleKey, loadAll, v.Entry, true)
		if err != nil {
			js = []byte(fmt.Sprintf("document.body.innerHTML = %s;", jsString(string(render.ErrorPage(a.Title, err.Error())))))
		}
		h.Set("Content-Type", "text/javascript; charset=utf-8")
		h.Set("Cache-Control", cache)
		_, _ = w.Write(js)
		return
	}
	f, data, err := readFile(p)
	if errors.Is(err, store.ErrNotFound) {
		for _, alt := range []string{p + "index.html", p + ".html", p + "/index.html"} {
			if f, data, err = readFile(strings.TrimPrefix(alt, "/")); err == nil {
				p = alt
				break
			}
		}
	}
	if err != nil {
		s.contentError(w, 404, "Not found", p+" is not part of this artifact.")
		return
	}
	switch ext := strings.ToLower(path.Ext(p)); {
	case ext == ".html" || ext == ".htm":
		if marks {
			data = visual.AnnotateHTML(f.Path, data)
		}
		page(data)
	case ext == ".md" && r.URL.Query().Get("raw") == "":
		title := a.Title
		if p != v.Entry {
			title = ""
		}
		doc, err := render.MarkdownPage(title, data)
		if marks {
			doc, err = render.MarkdownEditPage(title, f.Path, data)
		}
		if err != nil {
			s.contentError(w, 500, "Rendering failed", err.Error())
			return
		}
		page(doc)
	case (ext == ".jsx" || ext == ".tsx" || ext == ".ts") && r.URL.Query().Get("raw") == "":
		js, err := s.render.Bundle(bundleKey, loadAll, p, false)
		if err != nil {
			js = []byte("console.error(" + jsString(err.Error()) + ");")
		}
		h.Set("Content-Type", "text/javascript; charset=utf-8")
		h.Set("Cache-Control", cache)
		_, _ = w.Write(js)
	default:
		h.Set("Content-Type", f.ContentType)
		h.Set("Cache-Control", cache)
		if !c.L {
			h.Set("ETag", `"`+f.SHA+`"`)
		}
		if !c.L && r.Header.Get("If-None-Match") == `"`+f.SHA+`"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write(data)
	}
}

// contrastOn picks readable text for an accent background (WCAG relative luminance).
func contrastOn(hex string) string {
	if len(hex) != 7 {
		return "#FFFFFF"
	}
	var rgb [3]float64
	for i := range 3 {
		var v int
		_, _ = fmt.Sscanf(hex[1+2*i:3+2*i], "%02x", &v)
		c := float64(v) / 255
		if c <= 0.03928 {
			rgb[i] = c / 12.92
		} else {
			rgb[i] = math.Pow((c+0.055)/1.055, 2.4)
		}
	}
	l := 0.2126*rgb[0] + 0.7152*rgb[1] + 0.0722*rgb[2]
	if (l+0.05)/0.05 > 1.05/(l+0.05) {
		return "#1B1A17"
	}
	return "#FFFFFF"
}

func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// runtimeAPI serves window.vitrine calls from artifact pages (token-authorised, no cookies).
func (s *Server) runtimeAPI(w http.ResponseWriter, r *http.Request, tok string, c *app.ViewClaims, a *store.Artifact, u *store.User, rest string) {
	// Keys may contain "/", so split the escaped path ourselves.
	esc := r.URL.EscapedPath()
	i := strings.Index(esc, "/_api/")
	segs := strings.Split(esc[i+len("/_api/"):], "/")
	for i, sgm := range segs {
		if d, err := url.PathUnescape(sgm); err == nil {
			segs[i] = d
		}
	}
	ctx := r.Context()
	fail := func(err error) { writeErr(w, err) }
	switch {
	case segs[0] == "me" && r.Method == http.MethodGet:
		if u == nil {
			writeJSON(w, 200, nil)
			return
		}
		writeJSON(w, 200, runtimeUser(u))
	case segs[0] == "people" && len(segs) == 1 && r.Method == http.MethodGet:
		s.runtimePeople(w, r, u)
	case segs[0] == "events" && r.Method == http.MethodGet:
		s.runtimeEvents(w, r, c)
	case segs[0] == "ai" && len(segs) == 1 && r.Method == http.MethodPost:
		s.runtimeAI(w, r, c, u)
	case segs[0] == "publish" && len(segs) == 1 && r.Method == http.MethodPost:
		s.runtimePublish(w, r, c, a, u)
	case segs[0] == "embed" && len(segs) == 1 && r.Method == http.MethodPost:
		var in struct {
			Artifact string          `json:"artifact"`
			Version  json.RawMessage `json:"version"`
		}
		if err := readJSON(r, &in, 4<<10); err != nil {
			fail(err)
			return
		}
		link, exp, err := s.svc.EmbedURL(ctx, c, u, in.Artifact, rawString(in.Version))
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, 200, map[string]any{"url": link, "expires_at": exp.UTC().Format(time.RFC3339)})
	case segs[0] == "assets":
		s.runtimeAssets(w, r, tok, a, u, segs)
	case segs[0] == "room" && len(segs) == 1 && r.Method == http.MethodGet:
		s.roomStream(w, r, c, u)
	case segs[0] == "room" && len(segs) == 2 && r.Method == http.MethodPost:
		if err := s.svc.DemoPublic(a, u); err != nil {
			fail(err)
			return
		}
		s.roomCall(w, r, c, segs[1])
	case segs[0] == "visual" && len(segs) == 2 && segs[1] == "markdown" && r.Method == http.MethodPost:
		var in struct {
			File     string `json:"file"`
			Start    int    `json:"start"`
			End      int    `json:"end"`
			Markdown string `json:"markdown"`
		}
		if err := readJSON(r, &in, 512<<10); err != nil {
			fail(err)
			return
		}
		out, err := s.svc.VisualPreview(ctx, c, a, u, in.File, in.Start, in.End, in.Markdown)
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, 200, map[string]string{"html": out})
	case segs[0] == "db" && len(segs) == 2:
		x, err := s.svc.DBAccessForView(ctx, c)
		if err == nil {
			err = s.dbCall(w, r, x, segs[1])
		}
		if err != nil {
			fail(err)
		}
	case segs[0] == "kv" && len(segs) == 2 && r.Method == http.MethodGet:
		items, err := s.svc.RuntimeKVList(ctx, c, segs[1], r.URL.Query().Get("prefix"))
		if err != nil {
			fail(err)
			return
		}
		writeJSON(w, 200, map[string]any{"items": items})
	case segs[0] == "kv" && len(segs) >= 3:
		scope, key := segs[1], strings.Join(segs[2:], "/")
		switch r.Method {
		case http.MethodGet:
			v, err := s.svc.RuntimeKVGet(ctx, c, scope, key)
			if err != nil {
				fail(err)
				return
			}
			writeJSON(w, 200, map[string]any{"key": key, "value": v})
		case http.MethodPut:
			body, err := io.ReadAll(io.LimitReader(r.Body, 300<<10))
			if err != nil {
				fail(err)
				return
			}
			if err := s.svc.RuntimeKVSet(ctx, c, scope, key, body); err != nil {
				fail(err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case http.MethodDelete:
			if err := s.svc.RuntimeKVDelete(ctx, c, scope, key); err != nil {
				fail(err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	default:
		writeErr(w, app.NotFound("endpoint"))
	}
}

// runtimePublish persists one edited artifact file (task checkbox toggles in a
// rendered .md) through the view token. Publish enforces the editor role, and
// base_version defaults to the version the token pins — the same optimistic
// concurrency the code editor uses.
func (s *Server) runtimePublish(w http.ResponseWriter, r *http.Request, c *app.ViewClaims, a *store.Artifact, u *store.User) {
	var in struct {
		Doc         string `json:"doc"`
		Content     string `json:"content"`
		BaseVersion string `json:"base_version"`
		Message     string `json:"message"`
	}
	if err := readJSON(r, &in, s.bodyLimit()); err != nil {
		writeErr(w, err)
		return
	}
	in.Doc = strings.TrimPrefix(in.Doc, "/")
	if !strings.HasSuffix(strings.ToLower(in.Doc), ".md") || strings.Contains(in.Doc, "..") {
		writeErr(w, app.BadRequest("doc must be a markdown file in the artifact"))
		return
	}
	base := c.V
	if in.BaseVersion != "" {
		base = in.BaseVersion
	}
	message := in.Message
	if message == "" {
		message = "Update " + in.Doc
	}
	_, v, err := s.svc.Publish(r.Context(), &app.Actor{User: u, Via: "web"}, a.ID, app.PublishInput{
		BaseVersion: base,
		Files:       map[string][]byte{in.Doc: []byte(in.Content)},
		Message:     message,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"version": v})
}

// embed is a frameable wrapper for public artifacts.
func (s *Server) embed(w http.ResponseWriter, r *http.Request) {
	actor, _ := s.resolveActor(r, "pat")
	if actor == nil {
		actor = &app.Actor{}
	}
	id := r.PathValue("id")
	a, _, err := s.svc.Load(r.Context(), actor, id, "viewer")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	frames := "'self'"
	if s.cfg.SplitOrigins() {
		frames += " " + s.cfg.ContentOrigin()
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src 'self' data:; frame-src "+frames+"; frame-ancestors *")
	if err != nil {
		_, _ = fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><style>body{font:15px system-ui;display:grid;place-items:center;height:100vh;margin:0;color:#6B6760}</style>
<p>This artifact is private. <a href="%s/a/%s" target="_blank" rel="noopener">Open it in Vitrine</a>.</p>`, s.cfg.PublicURL, html.EscapeString(id))
		return
	}
	src, _, err := s.svc.ViewURL(r.Context(), actor, a.ID, "", a.Visibility == "public", false)
	if err != nil {
		http.Error(w, "unavailable", http.StatusInternalServerError)
		return
	}
	_, _ = fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>%[1]s</title>
<style>html,body{margin:0;height:100%%;background:transparent}iframe{border:0;width:100%%;height:100%%;display:block}
a{position:fixed;right:10px;bottom:10px;font:500 11px/1 system-ui;color:#1B1A17;background:rgba(255,255,255,.86);backdrop-filter:blur(6px);
border:1px solid rgba(0,0,0,.08);padding:6px 9px;border-radius:999px;text-decoration:none;opacity:.75}a:hover{opacity:1}</style></head>
<body><iframe src="%[2]s" title="%[1]s" sandbox="allow-scripts allow-forms allow-popups allow-popups-to-escape-sandbox allow-modals allow-downloads" allow="clipboard-write; fullscreen"></iframe>
<a href="%[3]s" target="_blank" rel="noopener">Vitrine ↗</a></body></html>`, html.EscapeString(a.Title), html.EscapeString(src), html.EscapeString(s.svc.ArtifactURL(a.ID)))
}
