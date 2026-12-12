package server_test

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"
)

// mcpCall returns a tool's content blocks, structured content and error flag.
func mcpCall(t *testing.T, m *client, name string, args map[string]any) ([]map[string]any, map[string]any, bool) {
	t.Helper()
	_, out, _ := m.do("POST", "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
	res, _ := out["result"].(map[string]any)
	var blocks []map[string]any
	items, _ := res["content"].([]any)
	for _, b := range items {
		blocks = append(blocks, b.(map[string]any))
	}
	if len(blocks) == 0 {
		t.Fatalf("%s: no content: %v", name, out)
	}
	sc, _ := res["structuredContent"].(map[string]any)
	isErr, _ := res["isError"].(bool)
	return blocks, sc, isErr
}

func TestMCPAssetsAndAllComments(t *testing.T) {
	t.Setenv("VITRINE_SIGNUP", "true")
	base := setup(t)
	alice, bob := newClient(t, base), newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	bob.do("POST", "/api/auth/signup", map[string]any{"email": "bob@example.com", "name": "Bob", "password": "bob password 12"})
	_, tok, _ := alice.do("POST", "/api/tokens", map[string]any{"name": "ci"})
	m := &client{t: t, base: base, http: http.DefaultClient, token: str(tok, "secret")}

	_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Gallery", "files": []map[string]string{{"path": "index.html", "content": "<p>g</p>"}}})
	id := str(a, "id")
	png := []byte("\x89PNG\r\n\x1a\nfake")
	_, sc, isErr := mcpCall(t, m, "upload_asset", map[string]any{"id": id, "files": []map[string]any{
		{"name": "scores.csv", "content": "team,score\nred,3"},
		{"name": "dot.png", "content": base64.StdEncoding.EncodeToString(png), "encoding": "base64"},
	}})
	ups, _ := sc["assets"].([]any)
	if isErr || len(ups) != 2 || !strings.HasPrefix(str(ups[0].(map[string]any), "path"), "_blob/") {
		t.Fatalf("upload: %v", sc)
	}
	csv, img := str(ups[0].(map[string]any), "id"), str(ups[1].(map[string]any), "id")
	if blocks, _, isErr := mcpCall(t, m, "upload_asset", map[string]any{"id": id, "files": []map[string]any{{"name": "tool.exe", "content": "MZ"}}}); !isErr || !strings.Contains(str(blocks[0], "text"), "files[0]") {
		t.Fatalf("refused type names the file: %v", blocks)
	}

	if blocks, _, _ := mcpCall(t, m, "read_asset", map[string]any{"id": id, "asset_id": csv}); !strings.Contains(str(blocks[0], "text"), "red,3") {
		t.Fatalf("csv reads as text: %v", blocks)
	}
	if blocks, _, _ := mcpCall(t, m, "read_asset", map[string]any{"id": id, "asset_id": img}); len(blocks) != 2 || str(blocks[1], "type") != "image" || str(blocks[1], "mimeType") != "image/png" {
		t.Fatalf("png reads as an image: %v", blocks)
	}
	_, part, _ := mcpCall(t, m, "read_asset", map[string]any{"id": id, "asset_id": img, "byte_offset": 0, "max_bytes": 4})
	if raw, _ := base64.StdEncoding.DecodeString(str(part, "data")); string(raw) != string(png[:4]) || part["next_byte_offset"] != float64(4) {
		t.Fatalf("first part: %v", part)
	}

	if _, _, isErr := mcpCall(t, m, "delete_asset", map[string]any{"id": id, "asset_id": csv}); isErr {
		t.Fatal("delete")
	}
	if _, sc, _ := mcpCall(t, m, "list_assets", map[string]any{"id": id}); len(sc["assets"].([]any)) != 1 {
		t.Fatalf("one file left: %v", sc)
	}

	// Comments on what Alice owns or edits, not on what she only views.
	alice.do("POST", "/api/artifacts/"+id+"/shares", map[string]any{"type": "user", "principal": "bob@example.com", "role": "viewer"})
	bob.do("POST", "/api/artifacts/"+id+"/comments", map[string]any{"body": "Add captions"})
	_, b, _ := bob.do("POST", "/api/artifacts", map[string]any{"title": "Bob's notes", "files": []map[string]string{{"path": "index.html", "content": "<p>b</p>"}}})
	bob.do("POST", "/api/artifacts/"+str(b, "id")+"/shares", map[string]any{"type": "user", "principal": "alice@example.com", "role": "viewer"})
	bob.do("POST", "/api/artifacts/"+str(b, "id")+"/comments", map[string]any{"body": "Note to self"})

	_, sc, _ = mcpCall(t, m, "read_all_comments", map[string]any{})
	arts, _ := sc["artifacts"].([]any)
	if len(arts) != 1 || str(arts[0].(map[string]any), "id") != id {
		t.Fatalf("all comments: %v", sc)
	}
	if th := arts[0].(map[string]any)["threads"].([]any); len(th) != 1 || str(th[0].(map[string]any), "body") != "Add captions" {
		t.Fatalf("threads: %v", th)
	}
	later := time.Now().Add(time.Minute).UTC().Format(time.RFC3339)
	if _, sc, _ := mcpCall(t, m, "read_all_comments", map[string]any{"since": later}); len(sc["artifacts"].([]any)) != 0 {
		t.Fatalf("nothing changed since: %v", sc)
	}
}
