package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/og"
)

// Link previews (Open Graph tags, card image, oEmbed) only show what an anonymous visitor
// may see: see app.LinkPreview.

func (s *Server) ogCard(p app.LinkPreview) og.Card {
	c := og.Card{Instance: p.Instance, Host: s.cfg.PublicURL.Host, Accent: p.Accent}
	if !p.Shown {
		c.Title, c.Locked = "A page on "+p.Instance, true
		return c
	}
	c.Title, c.Description, c.Owner = p.Title, p.Description, p.Owner
	return c
}

func (s *Server) ogImageURL(id string, c og.Card) string {
	return s.cfg.PublicURL.String() + "/og/" + url.PathEscape(id) + ".png?v=" + c.Key()
}

var titleTag = regexp.MustCompile(`<title>[^<]*</title>`)

// withPreview swaps the index's <title> for the page's title and unfurl tags.
func (s *Server) withPreview(r *http.Request, index []byte, id string) []byte {
	p := s.svc.LinkPreview(r.Context(), id)
	c := s.ogCard(p)
	page := s.svc.ArtifactURL(url.PathEscape(id))
	title, desc, doc := "A page on "+p.Instance, "Sign in to open it.", p.Instance
	if p.Shown {
		title, doc = p.Title, p.Title+" · "+p.Instance
		desc = strings.Join(strings.Fields(p.Description), " ")
		switch {
		case desc != "":
			desc = clipRunes(desc, 300)
		case p.Owner != "":
			desc = "A page by " + p.Owner + " on " + p.Instance
		default:
			desc = "A page on " + p.Instance
		}
	}
	var b strings.Builder
	b.WriteString("<title>" + html.EscapeString(doc) + "</title>")
	meta := func(attr, key, val string) {
		fmt.Fprintf(&b, "\n    <meta %s=\"%s\" content=\"%s\">", attr, key, html.EscapeString(val))
	}
	meta("name", "description", desc)
	meta("property", "og:type", "website")
	meta("property", "og:site_name", p.Instance)
	meta("property", "og:title", title)
	meta("property", "og:description", desc)
	meta("property", "og:url", page)
	meta("property", "og:image", s.ogImageURL(id, c))
	meta("property", "og:image:type", "image/png")
	meta("property", "og:image:width", strconv.Itoa(og.Width))
	meta("property", "og:image:height", strconv.Itoa(og.Height))
	meta("property", "og:image:alt", title)
	meta("name", "twitter:card", "summary_large_image")
	if p.Owner != "" {
		meta("name", "author", p.Owner)
		meta("name", "twitter:label1", "Author")
		meta("name", "twitter:data1", p.Owner)
	}
	if p.Shown {
		oembed := s.cfg.PublicURL.String() + "/oembed?format=json&url=" + url.QueryEscape(page)
		fmt.Fprintf(&b, "\n    <link rel=\"alternate\" type=\"application/json+oembed\" href=\"%s\" title=\"%s\">",
			html.EscapeString(oembed), html.EscapeString(title))
	}
	loc := titleTag.FindIndex(index)
	if loc == nil {
		return index
	}
	return append(append(append([]byte{}, index[:loc[0]]...), b.String()...), index[loc[1]:]...)
}

// artifactRoute returns the id of SPA paths /a/{id} and /a/{id}/v/{n}.
func artifactRoute(p string) (string, bool) {
	segs := strings.Split(p, "/")
	if len(segs) < 2 || segs[0] != "a" || segs[1] == "" {
		return "", false
	}
	return segs[1], true
}

// ogImage serves the card image; unknown and private ids get the same generic card.
func (s *Server) ogImage(w http.ResponseWriter, r *http.Request) {
	id, ok := strings.CutSuffix(r.PathValue("file"), ".png")
	if !ok || id == "" {
		http.NotFound(w, r)
		return
	}
	c := s.ogCard(s.svc.LinkPreview(r.Context(), id))
	b, err := og.PNG(c)
	if err != nil {
		s.log.Error("og image", "err", err)
		http.Error(w, "unavailable", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("Cache-Control", "public, max-age=600")
	h.Set("ETag", `"`+c.Key()+`"`)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
}

// oembed answers https://oembed.com requests for this instance's page and embed URLs.
func (s *Server) oembed(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if f := q.Get("format"); f != "" && f != "json" {
		http.Error(w, "only json is supported", http.StatusNotImplemented)
		return
	}
	var p app.LinkPreview
	id := s.pageID(q.Get("url"))
	if id != "" {
		p = s.svc.LinkPreview(r.Context(), id)
	}
	if !p.Shown {
		writeErr(w, app.NotFound("page"))
		return
	}
	width, wOK := dimension(q.Get("maxwidth"), 800, og.Width)
	height, hOK := dimension(q.Get("maxheight"), 600, og.Height)
	src := s.cfg.PublicURL.String() + "/embed/" + url.PathEscape(id)
	out := map[string]any{
		"version": "1.0", "type": "rich", "title": p.Title,
		"provider_name": p.Instance, "provider_url": s.cfg.PublicURL.String(),
		"width": width, "height": height,
		"html": fmt.Sprintf(`<iframe src="%s" width="%d" height="%d" style="border:0" loading="lazy" allow="clipboard-write; fullscreen" title="%s"></iframe>`,
			html.EscapeString(src), width, height, html.EscapeString(p.Title)),
	}
	if p.Owner != "" {
		out["author_name"] = p.Owner
	}
	// The thumbnail must respect maxwidth and maxheight too.
	if wOK && hOK {
		out["thumbnail_url"] = s.ogImageURL(id, s.ogCard(p))
		out["thumbnail_width"], out["thumbnail_height"] = og.Width, og.Height
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=600")
	_ = json.NewEncoder(w).Encode(out)
}

// dimension clamps def to a max query value; fits reports whether thumb fits in it.
func dimension(raw string, def, thumb int) (v int, fits bool) {
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return def, true
	}
	return min(def, n), n >= thumb
}

// pageID returns the artifact id of a page or embed URL on this instance, or "".
func (s *Server) pageID(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme+"://"+u.Host, s.cfg.PublicOrigin()) {
		return ""
	}
	rest, ok := strings.CutPrefix(u.Path, s.cfg.PublicURL.Path+"/")
	if !ok {
		return ""
	}
	segs := strings.Split(rest, "/")
	switch {
	case len(segs) >= 2 && segs[0] == "a":
		return segs[1]
	case len(segs) == 2 && segs[0] == "embed":
		return segs[1]
	}
	return ""
}

func clipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n-1])) + "…"
}
