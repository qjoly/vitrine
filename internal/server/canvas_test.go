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

	canvas := `{"nodes":[
		{"id":"g","type":"group","label":"Checkout","x":0,"y":0,"width":2000,"height":1000},
		{"id":"p","type":"file","file":"screens/phone.html","x":80,"y":300,"width":390,"height":600}
	]}`
	_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Screens", "files": []map[string]string{
		{"path": "index.canvas", "content": canvas},
		{"path": "screens/phone.html", "content": "<title>Phone</title><p>phone screen</p>"},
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
