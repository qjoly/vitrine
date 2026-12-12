package server_test

import (
	"bytes"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// fetch GETs url with c's cookies (nil: anonymous).
func fetch(t *testing.T, c *client, url string, hdr map[string]string) (int, []byte, http.Header) {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	hc := http.DefaultClient
	if c != nil {
		hc = c.http
	}
	res, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b, res.Header
}

type previewFixture struct {
	base, pub, org, priv string
	alice                *client
}

func newPreviewFixture(t *testing.T) previewFixture {
	base := setup(t)
	alice := newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice Martin", "password": "correct horse battery"})
	create := func(title, desc, vis string) string {
		code, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": title, "description": desc, "visibility": vis,
			"files": []map[string]string{{"path": "index.html", "content": "<p>x</p>"}}})
		if code != 201 {
			t.Fatalf("create %s: %d %v", title, code, a)
		}
		return str(a, "id")
	}
	return previewFixture{
		base:  base,
		alice: alice,
		pub:   create(`Launch "><script>alert(1)</script>`, "Plan & <b>roadmap</b>", "public"),
		org:   create("Org roadmap", "", "org"),
		priv:  create("Secret merger", "Top secret", "private"),
	}
}

func (f previewFixture) hideOrgPreviews(t *testing.T, hide bool) {
	_, st, _ := f.alice.do("GET", "/api/admin/settings", nil)
	if _, ok := st["hide_org_link_previews"]; !ok {
		t.Fatalf("settings lack hide_org_link_previews: %v", st)
	}
	st["hide_org_link_previews"] = hide
	if code, _, _ := f.alice.do("PUT", "/api/admin/settings", st); code != 200 {
		t.Fatalf("save settings: %d", code)
	}
}

// head returns the page's <head> with the id replaced, to compare pages.
func (f previewFixture) head(t *testing.T, c *client, id string) string {
	code, b, _ := fetch(t, c, f.base+"/a/"+id, nil)
	if code != 200 {
		t.Fatalf("/a/%s: %d", id, code)
	}
	h, _, _ := strings.Cut(string(b), "</head>")
	return strings.ReplaceAll(h, id, "ID")
}

func TestLinkPreviewTags(t *testing.T) {
	f := newPreviewFixture(t)

	pub := f.head(t, nil, f.pub)
	for _, want := range []string{
		`<meta property="og:title" content="Launch &#34;&gt;&lt;script&gt;alert(1)&lt;/script&gt;">`,
		`<meta property="og:description" content="Plan &amp; &lt;b&gt;roadmap&lt;/b&gt;">`,
		`<meta property="og:site_name" content="Vitrine">`,
		`<meta property="og:url" content="` + f.base + `/a/ID">`,
		`<meta property="og:image" content="` + f.base + `/og/ID.png?v=`,
		`<meta property="og:image:width" content="1200">`,
		`<meta name="twitter:card" content="summary_large_image">`,
		`<meta name="author" content="Alice Martin">`,
		`<link rel="alternate" type="application/json+oembed" href="` + f.base + `/oembed?format=json&amp;url=` + url.QueryEscape(f.base+"/a/ID"),
	} {
		if !strings.Contains(pub, want) {
			t.Errorf("public page lacks %s\n%s", want, pub)
		}
	}
	if strings.Contains(pub, "<script>alert") || strings.Count(pub, "<title>") != 1 {
		t.Fatalf("title not escaped or duplicated:\n%s", pub)
	}

	org := f.head(t, nil, f.org)
	if !strings.Contains(org, `<meta property="og:title" content="Org roadmap">`) ||
		!strings.Contains(org, `<meta property="og:description" content="A page on Vitrine">`) ||
		strings.Contains(org, "Alice") || !strings.Contains(org, "json+oembed") {
		t.Fatalf("org page:\n%s", org)
	}

	// Private, unknown and (with the setting off) org pages look the same, even to the owner.
	generic := f.head(t, nil, "doesnotexist")
	if !strings.Contains(generic, `<meta property="og:title" content="A page on Vitrine">`) ||
		!strings.Contains(generic, `<meta property="og:description" content="Sign in to open it.">`) ||
		strings.Contains(generic, "json+oembed") {
		t.Fatalf("generic page:\n%s", generic)
	}
	if priv := f.head(t, f.alice, f.priv); priv != generic || strings.Contains(priv, "Secret") {
		t.Fatalf("private page differs from an unknown one:\n%s", priv)
	}
	f.hideOrgPreviews(t, true)
	if org := f.head(t, f.alice, f.org); org != generic {
		t.Fatalf("hidden org page differs from an unknown one:\n%s", org)
	}
	if pub := f.head(t, nil, f.pub); !strings.Contains(pub, "Alice Martin") {
		t.Fatal("public pages keep their preview when org previews are hidden")
	}
	f.alice.do("DELETE", "/api/artifacts/"+f.pub, nil)
	if del := f.head(t, nil, f.pub); del != generic {
		t.Fatalf("deleted page differs from an unknown one:\n%s", del)
	}
}

func TestLinkPreviewImage(t *testing.T) {
	f := newPreviewFixture(t)
	image := func(id string, hdr map[string]string) (int, []byte, http.Header) {
		code, b, h := fetch(t, nil, f.base+"/og/"+id+".png", hdr)
		if code == 200 {
			img, err := png.Decode(bytes.NewReader(b))
			if err != nil || img.Bounds().Dx() != 1200 || img.Bounds().Dy() != 630 {
				t.Fatalf("%s: not a 1200×630 PNG (%v)", id, err)
			}
			if h.Get("Content-Type") != "image/png" || h.Get("ETag") == "" || !strings.Contains(h.Get("Cache-Control"), "max-age") {
				t.Fatalf("%s: headers %v", id, h)
			}
		}
		return code, b, h
	}
	_, pub, h := image(f.pub, nil)
	if code, _, _ := image(f.pub, map[string]string{"If-None-Match": h.Get("ETag")}); code != 304 {
		t.Fatalf("If-None-Match: %d", code)
	}
	_, org, _ := image(f.org, nil)
	_, unknown, uh := image("doesnotexist", nil)
	_, priv, ph := image(f.priv, nil)
	if !bytes.Equal(priv, unknown) || ph.Get("ETag") != uh.Get("ETag") {
		t.Fatal("private and unknown images differ")
	}
	if bytes.Equal(pub, unknown) || bytes.Equal(org, unknown) || bytes.Equal(pub, org) {
		t.Fatal("public and org pages need their own card")
	}
	f.hideOrgPreviews(t, true)
	if _, org, _ := image(f.org, nil); !bytes.Equal(org, unknown) {
		t.Fatal("hidden org image differs from the generic one")
	}
	if code, _, _ := fetch(t, nil, f.base+"/og/"+f.pub+".jpg", nil); code != 404 {
		t.Fatalf("non-png: %d", code)
	}
}

func TestOEmbed(t *testing.T) {
	f := newPreviewFixture(t)
	oembed := func(target, extra string) (int, map[string]any) {
		code, b, _ := fetch(t, nil, f.base+"/oembed?url="+url.QueryEscape(target)+extra, nil)
		var out map[string]any
		_ = json.Unmarshal(b, &out)
		return code, out
	}
	code, o := oembed(f.base+"/a/"+f.pub, "&format=json")
	if code != 200 || o["type"] != "rich" || o["version"] != "1.0" || o["author_name"] != "Alice Martin" ||
		o["provider_name"] != "Vitrine" || !strings.Contains(str(o, "html"), `src="`+f.base+`/embed/`+f.pub+`"`) ||
		strings.Contains(str(o, "html"), "<script>") || !strings.HasPrefix(str(o, "thumbnail_url"), f.base+"/og/"+f.pub+".png?v=") {
		t.Fatalf("public: %d %v", code, o)
	}
	if code, o := oembed(f.base+"/embed/"+f.pub, "&maxwidth=400"); code != 200 || o["width"] != 400.0 || o["thumbnail_url"] != nil {
		t.Fatalf("embed URL with maxwidth: %d %v", code, o)
	}
	if code, o := oembed(f.base+"/a/"+f.org, ""); code != 200 || o["title"] != "Org roadmap" || o["author_name"] != nil {
		t.Fatalf("org: %d %v", code, o)
	}
	_, unknown := oembed(f.base+"/a/doesnotexist", "")
	for name, target := range map[string]string{
		"private": f.base + "/a/" + f.priv,
		"unknown": f.base + "/a/doesnotexist",
		"foreign": "https://evil.example/a/" + f.pub,
		"other":   f.base + "/api/artifacts/" + f.pub,
	} {
		if code, o := oembed(target, ""); code != 404 || str(o, "error", "message") != str(unknown, "error", "message") {
			t.Errorf("%s: %d %v", name, code, o)
		}
	}
	if code, _ := oembed(f.base+"/a/"+f.pub, "&format=xml"); code != 501 {
		t.Fatalf("xml: %d", code)
	}
	f.hideOrgPreviews(t, true)
	if code, _ := oembed(f.base+"/a/"+f.org, ""); code != 404 {
		t.Fatalf("hidden org: %d", code)
	}
}
