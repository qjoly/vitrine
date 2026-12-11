package server_test

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
)

func TestMCPFilesFollowFavorite(t *testing.T) {
	t.Setenv("VITRINE_SIGNUP", "true")
	base := setup(t)
	alice := newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	_, tok, _ := alice.do("POST", "/api/tokens", map[string]any{"name": "ci"})
	m := &client{t: t, base: base, http: http.DefaultClient, token: str(tok, "secret")}

	png := []byte("\x89PNG\r\n\x1a\nfake")
	_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Site", "files": []map[string]string{
		{"path": "index.html", "content": "<h1>Site</h1>\n<p>one</p>\n<p>two</p>\n"},
		{"path": "css/site.css", "content": "body{margin:0}"},
		{"path": "logo.png", "content": base64.StdEncoding.EncodeToString(png), "encoding": "base64"},
	}})
	id := str(a, "id")

	_, sc, _ := mcpCall(t, m, "list_files", map[string]any{"id": id})
	files, _ := sc["files"].([]any)
	if len(files) != 3 || sc["entry"] != "index.html" || len(str(files[0].(map[string]any), "sha256")) != 64 {
		t.Fatalf("list_files: %v", sc)
	}
	if blocks, _, _ := mcpCall(t, m, "read_file", map[string]any{"id": id, "path": "index.html", "offset": 2, "limit": 1}); !strings.HasSuffix(str(blocks[0], "text"), "<p>one</p>\n") {
		t.Fatalf("text lines: %v", blocks)
	}
	if blocks, _, _ := mcpCall(t, m, "read_file", map[string]any{"id": id, "path": "logo.png"}); len(blocks) != 2 || str(blocks[1], "type") != "image" {
		t.Fatalf("picture: %v", blocks)
	}
	blocks, _, _ := mcpCall(t, m, "read_file", map[string]any{"id": id, "paths": []string{"css/site.css", "logo.png"}})
	if len(blocks) != 3 || blocks[1]["resource"].(map[string]any)["text"] != "body{margin:0}" || blocks[2]["resource"].(map[string]any)["blob"] == nil {
		t.Fatalf("paths: %v", blocks)
	}
	if _, _, isErr := mcpCall(t, m, "read_file", map[string]any{"id": id, "path": "missing.js"}); !isErr {
		t.Fatal("missing file")
	}

	if _, sc, _ := mcpCall(t, m, "follow_artifact", map[string]any{"id": id, "following": false}); sc["following"] != false {
		t.Fatalf("unfollow: %v", sc)
	}
	if _, f, _ := alice.do("GET", "/api/artifacts/"+id+"/follow", nil); f["following"] != false {
		t.Fatalf("owner muted: %v", f)
	}
	mcpCall(t, m, "favorite_artifact", map[string]any{"id": id})
	if _, list, _ := alice.do("GET", "/api/artifacts/"+id, nil); list["favorite"] != true {
		t.Fatalf("favorite: %v", list)
	}
}
