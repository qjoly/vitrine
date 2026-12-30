package server_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCanvas(t *testing.T) {
	base := setup(t)
	alice := newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})

	phone := "<title>Phone</title><p>phone screen</p>"
	canvas := `{"nodes":[
		{"id":"g","type":"group","label":"Checkout","x":0,"y":0,"width":2000,"height":1000},
		{"id":"p","type":"file","file":"screens/phone.html","x":80,"y":300,"width":390,"height":600}
	]}`
	_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Screens", "files": []map[string]string{
		{"path": "index.canvas", "content": canvas},
		{"path": "screens/phone.html", "content": phone},
	}})
	id := str(a, "id")
	if str(a, "kind") != "canvas" || str(a, "version", "entry") != "index.canvas" {
		t.Fatalf("kind %q entry %q", str(a, "kind"), str(a, "version", "entry"))
	}

	_, vt, _ := alice.do("POST", "/api/artifacts/"+id+"/view-token", nil)
	get := func(url string) (int, string, string) {
		res, err := http.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header.Get("Content-Security-Policy"), string(b)
	}
	// Opened alone, the canvas lists its sections and pages.
	if code, _, body := get(str(vt, "url")); code != 200 || !strings.Contains(body, "<h2>Checkout</h2>") || !strings.Contains(body, `href="./screens/phone.html"`) {
		t.Fatalf("root: %d %s", code, body)
	}
	// Each page is served like any page of the artifact, sandboxed, with the runtime.
	if code, csp, body := get(str(vt, "url") + "screens/phone.html"); code != 200 || !strings.HasPrefix(csp, "sandbox ") || !strings.Contains(body, "__VITRINE__") {
		t.Fatalf("page: %d %q %s", code, csp, body)
	}

	// Pages of a canvas can be edited visually, like a page.
	code, et, _ := alice.do("POST", "/api/artifacts/"+id+"/view-token", map[string]any{"edit": true})
	if code != 200 || str(et, "url") == "" {
		t.Fatalf("visual edit of a canvas: %d %v", code, et)
	}
	p := marked(t, fetchPage(t, str(et, "url")+"screens/phone.html"), phone, "p", "phone screen")
	code, out, _ := alice.do("POST", "/api/artifacts/"+id+"/visual-edit", map[string]any{"base_version": str(a, "version", "id"),
		"ops": []map[string]any{editOp("text", p, map[string]any{"text": []string{"phone page"}})}})
	if code != 200 || str(out, "artifact", "kind") != "canvas" {
		t.Fatalf("save a visual edit of a canvas page: %d %v", code, out)
	}

	// A comment pinned in a page keeps the page it is on.
	alice.do("POST", "/api/artifacts/"+id+"/comments", map[string]any{"body": "on the phone", "anchor": map[string]any{"selector": "p", "text": "phone screen", "file": "screens/phone.html"}})
	req, _ := http.NewRequest("GET", base+"/api/artifacts/"+id+"/comments", nil)
	res, err := alice.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(b), `"file":"screens/phone.html"`) {
		t.Fatalf("comment anchor lost its file: %s", b)
	}
}

// A root index.html wins over a canvas: agents adding one to a page are told how to show it.
func TestMCPCanvasHiddenByIndex(t *testing.T) {
	base := setup(t)
	alice := newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	_, tok, _ := alice.do("POST", "/api/tokens", map[string]any{"name": "ci"})
	m := &client{t: t, base: base, http: http.DefaultClient, token: str(tok, "secret")}

	const hidden = "The canvas is not shown"
	_, a, _ := mcpCall(t, m, "publish_artifact", map[string]any{"title": "Screens", "content": "<p>old</p>"})
	files := []map[string]any{{"path": "index.canvas", "content": `{"nodes":[]}`}}
	out, b, isErr := mcpCall(t, m, "publish_artifact", map[string]any{"id": str(a, "id"), "base_version": str(a, "version", "id"), "files": files})
	if isErr || str(b, "kind") != "html" || !strings.Contains(str(out[0], "text"), hidden) {
		t.Fatalf("a hidden canvas must be reported: %v", out)
	}
	out, b, isErr = mcpCall(t, m, "publish_artifact", map[string]any{"id": str(a, "id"), "base_version": str(b, "version", "id"), "remove": []string{"index.html"}})
	if isErr || str(b, "kind") != "canvas" || strings.Contains(str(out[0], "text"), hidden) {
		t.Fatalf("removing index.html must show the canvas: %v", out)
	}
}
