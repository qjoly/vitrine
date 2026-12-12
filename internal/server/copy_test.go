package server_test

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestCopyBetweenArtifacts(t *testing.T) {
	t.Setenv("VITRINE_SIGNUP", "true")
	base := setup(t)
	alice, bob := newClient(t, base), newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	bob.do("POST", "/api/auth/signup", map[string]any{"email": "bob@example.com", "name": "Bob", "password": "bob password 12"})

	font := base64.StdEncoding.EncodeToString([]byte("wOF2fake"))
	_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Src", "files": []map[string]string{
		{"path": "index.html", "content": "<p>src</p>"},
		{"path": "fonts/body.woff2", "content": font, "encoding": "base64"},
		{"path": "logo.svg", "content": "<svg xmlns='http://www.w3.org/2000/svg'/>"},
	}})
	src := str(a, "id")
	_, vt, _ := alice.do("POST", "/api/artifacts/"+src+"/view-token", nil)
	_, up := post(t, str(vt, "url")+"_api/assets?name=photo.png", "image/png", []byte("\x89PNG\r\n\x1a\nfake"))
	assetID := str(up, "id")

	_, d, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Dst", "files": []map[string]string{{"path": "index.html", "content": "<p>dst</p>"}}})
	dst, dstV := str(d, "id"), str(d, "version", "id")

	// Assets by id keep their id, so a page's _blob/<id> links carry over.
	code, out, _ := alice.do("POST", "/api/artifacts/"+dst+"/assets/copy", map[string]any{"from": src, "ids": []string{assetID}})
	got, _ := out["assets"].([]any)
	if code != 200 || len(got) != 1 || str(got[0].(map[string]any), "path") != "_blob/"+assetID {
		t.Fatalf("copy asset: %d %v", code, out)
	}
	_, out, _ = alice.do("POST", "/api/artifacts/"+dst+"/assets/copy", map[string]any{"from": src, "ids": []string{assetID}})
	if got, _ := out["assets"].([]any); got[0].(map[string]any)["existing"] != true {
		t.Fatalf("copying again reuses the file: %v", out)
	}
	code, out, _ = alice.do("POST", "/api/artifacts/"+dst+"/assets/copy", map[string]any{"from": src, "paths": []string{"logo.svg"}})
	if code != 200 || str(out["assets"].([]any)[0].(map[string]any), "content_type") != "image/svg+xml" {
		t.Fatalf("copy published file into assets: %d %v", code, out)
	}
	if code, _, _ := alice.do("POST", "/api/artifacts/"+dst+"/assets/copy", map[string]any{"from": src, "paths": []string{"index.html"}}); code != 415 {
		t.Fatalf("pages are not assets: %d", code)
	}
	_, list, _ := alice.do("GET", "/api/artifacts/"+dst+"/assets", nil)
	if items, _ := list["assets"].([]any); len(items) != 2 {
		t.Fatalf("destination lists both copies: %v", list)
	}

	// Published files become a new version that keeps the rest.
	code, out, _ = alice.do("POST", "/api/artifacts/"+dst+"/files/copy", map[string]any{"base_version": dstV, "from": src,
		"files": []map[string]string{{"from_path": "fonts/body.woff2"}, {"from_path": "logo.svg", "as": "img/logo.svg"}}})
	if v, _ := out["version"].(map[string]any); code != 200 || v["number"] != float64(2) {
		t.Fatalf("copy files: %d %v", code, out)
	}
	_, files, _ := alice.do("GET", "/api/artifacts/"+dst+"/versions/2", nil)
	if raw := strings.Join(paths(files), ","); raw != "fonts/body.woff2,img/logo.svg,index.html" {
		t.Fatalf("version 2 files: %s", raw)
	}
	v2 := str(out, "version", "id")
	for _, f := range []map[string]string{{"from_path": "index.html", "as": "copy.html"}, {"from_path": "logo.svg", "as": "index.html"}} {
		if code, _, _ := alice.do("POST", "/api/artifacts/"+dst+"/files/copy", map[string]any{"base_version": v2, "from": src, "files": []map[string]string{f}}); code != 400 {
			t.Fatalf("entry documents are neither copied nor replaced (%v): %d", f, code)
		}
	}

	// Bob cannot read Src, nor write Dst.
	_, b, _ := bob.do("POST", "/api/artifacts", map[string]any{"title": "Bob's", "files": []map[string]string{{"path": "index.html", "content": "<p>b</p>"}}})
	if code, _, _ := bob.do("POST", "/api/artifacts/"+str(b, "id")+"/assets/copy", map[string]any{"from": src, "ids": []string{assetID}}); code != 404 {
		t.Fatalf("copy from an artifact bob cannot open: %d", code)
	}
	alice.do("POST", "/api/artifacts/"+dst+"/shares", map[string]any{"type": "user", "principal": "bob@example.com", "role": "viewer"})
	if code, _, _ := bob.do("POST", "/api/artifacts/"+dst+"/assets/copy", map[string]any{"from": str(b, "id"), "paths": []string{"index.html"}}); code != 403 {
		t.Fatalf("viewers cannot copy into an artifact: %d", code)
	}
}

func paths(version map[string]any) []string {
	var out []string
	files, _ := version["files"].([]any)
	for _, f := range files {
		out = append(out, str(f.(map[string]any), "path"))
	}
	return out
}
