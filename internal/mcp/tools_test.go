package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestJSONResultWrapsSliceInItems(t *testing.T) {
	items := []map[string]any{{"id": "v1", "number": 1}, {"id": "v2", "number": 2}}
	res := jsonResult(items, "2 entries.")

	b, err := json.Marshal(res.Structured)
	if err != nil {
		t.Fatal(err)
	}
	var structured map[string]any
	if err := json.Unmarshal(b, &structured); err != nil {
		t.Fatalf("structured content is not a JSON object: %v (%s)", err, b)
	}
	got, ok := structured["items"].([]any)
	if !ok || len(got) != 2 {
		t.Fatalf("structured[\"items\"] = %v, want 2 entries", structured["items"])
	}
	if !strings.Contains(res.Text, `"id": "v1"`) || !strings.HasPrefix(res.Text, "2 entries.") {
		t.Fatalf("text must keep the hint and the raw array JSON, got:\n%s", res.Text)
	}
}

func TestJSONResultKeepsMapStructured(t *testing.T) {
	m := map[string]any{"id": "a1", "title": "Hello", "tags": []string{"x"}}
	res := jsonResult(m, "")

	b, err := json.Marshal(res.Structured)
	if err != nil {
		t.Fatal(err)
	}
	var structured map[string]any
	if err := json.Unmarshal(b, &structured); err != nil {
		t.Fatalf("structured content is not a JSON object: %v (%s)", err, b)
	}
	if structured["id"] != "a1" || structured["title"] != "Hello" {
		t.Fatalf("structured = %v, want the input map unchanged", structured)
	}
	want, _ := json.Marshal(m)
	if string(b) != string(want) {
		t.Fatalf("structured = %s, want %s", b, want)
	}
}
