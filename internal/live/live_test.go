package live

import (
	"encoding/json"
	"testing"
	"unicode/utf16"
)

func enc(s string) []uint16 { return utf16.Encode([]rune(s)) }

func TestApplyAndDiff(t *testing.T) {
	doc := enc("héllo 👋\nworld")
	// Keep "héllo " (6), replace the emoji (2 UTF-16 units) with two lines, keep the rest.
	out, err := Apply(doc, json.RawMessage(`[6,[2,"there","big"],6]`))
	if err != nil || string(utf16.Decode(out)) != "héllo there\nbig\nworld" {
		t.Fatalf("apply: %q %v", string(utf16.Decode(out)), err)
	}
	for _, bad := range []string{`[5]`, `[20]`, `[[30]]`, `{"a":1}`, `[[1,2]]`} {
		if _, err := Apply(doc, json.RawMessage(bad)); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	for _, c := range [][2]string{{"abc", "abc"}, {"", "x\ny"}, {"one two", "one 2 two"}, {"a👋b", "ab"}, {"text", ""}} {
		d := Diff(enc(c[0]), enc(c[1]))
		got, err := Apply(enc(c[0]), d)
		if err != nil || string(utf16.Decode(got)) != c[1] {
			t.Errorf("diff %q → %q via %s: %q %v", c[0], c[1], d, string(utf16.Decode(got)), err)
		}
	}
}

func TestDoc(t *testing.T) {
	d := NewDoc("a\r\nb", 100)
	if d.String() != "a\nb" {
		t.Fatalf("line breaks: %q", d.String())
	}
	if err := d.Push(0, []Update{{ClientID: "x", Changes: json.RawMessage(`[3,[0,"c"]]`)}}); err != nil {
		t.Fatal(err)
	}
	if err := d.Push(0, []Update{{ClientID: "y", Changes: json.RawMessage(`[4]`)}}); err != ErrBehind {
		t.Fatalf("stale version: %v", err)
	}
	if err := d.Push(1, []Update{{Changes: json.RawMessage(`[4]`)}, {Changes: json.RawMessage(`[9]`)}}); err == nil || d.Version() != 1 {
		t.Fatalf("a failing batch applies nothing: %v v%d", err, d.Version())
	}
	if err := d.Push(1, []Update{{Changes: json.RawMessage(`[4,[0,"` + string(make([]byte, 0)) + `xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"]]`)}}); err == nil {
		t.Fatal("size limit")
	}
	if err := d.Push(1, []Update{{Changes: json.RawMessage(`[[4,"z"]]`)}}); err != nil {
		t.Fatal(err)
	}
	d.Trim(1)
	if _, err := d.Since(0); err != ErrGone {
		t.Fatalf("trimmed: %v", err)
	}
	if ups, err := d.Since(1); err != nil || len(ups) != 1 || d.String() != "z" {
		t.Fatalf("since: %v %v %q", ups, err, d.String())
	}
}
