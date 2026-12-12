package app

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestDBRules(t *testing.T) {
	_, rules, err := normalizeRules([]DBRule{
		{Path: "votes", Read: "view", Write: "owner"},
		{Path: "votes/{self}", Write: "interact"},
		{Path: "signoffs", Read: "admin", Write: "self"},
		{Path: "signoffs/{self}", Read: "viewer", Write: "viewer"},
	})
	if err != nil {
		t.Fatal(err)
	}
	bob := &DBAccess{UserID: "bob", Level: lvViewer, rules: rules}
	owner := &DBAccess{UserID: "ann", Level: lvOwner, rules: rules}
	for _, c := range []struct {
		x     *DBAccess
		path  string
		write bool
		want  bool
	}{
		{bob, "votes/bob", true, true},
		{bob, "votes/ann", true, false},
		{bob, "votes/ann", false, true},
		{owner, "votes/bob", true, true},
		{bob, "signoffs/bob", false, true},
		{bob, "signoffs/ann", false, false},
		{owner, "signoffs/bob", false, true},
		{owner, "signoffs/bob", true, false}, // self: not even the owner
		{bob, "tasks/t1", true, true},        // defaults: viewers write
		{bob, "data/users/bob/notes", true, true},
		{owner, "data/users/bob/notes", false, false}, // private, even from the owner
	} {
		if got := c.x.can(strings.Split(c.path, "/"), c.write); got != c.want {
			t.Errorf("%s write=%v on %s: got %v", c.x.UserID, c.write, c.path, got)
		}
	}
	if _, _, err := normalizeRules([]DBRule{{Path: "a", Read: "boss"}}); err == nil {
		t.Error("unknown level accepted")
	}
}

func TestDBFilters(t *testing.T) {
	where, err := ParseWhere(json.RawMessage(`[{"field":"score","op":"gte","value":3},{"field":"tags","op":"array-contains","value":"x"}]`))
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := decodeObject([]byte(`{"score": 4, "tags": ["x", "y"]}`))
	for _, w := range where {
		if !matches(doc, w) {
			t.Errorf("%+v should match", w)
		}
	}
	eq, _ := ParseWhere(json.RawMessage(`{"team": "red"}`))
	if red, _ := decodeObject([]byte(`{"team":"red"}`)); !matches(red, eq[0]) {
		t.Error("equality object")
	}
	if missing, _ := decodeObject([]byte(`{}`)); matches(missing, DBWhere{Field: "a", Op: "!=", Value: 1.0}) {
		t.Error("a missing field matches nothing")
	}
	if _, err := ParseWhere(json.RawMessage(`[{"field":"a","op":"like","value":1}]`)); err == nil {
		t.Error("unknown op accepted")
	}
	o, _ := ParseOrder(json.RawMessage(`"-score"`))
	if o.Field != "score" || o.Direction != "desc" {
		t.Errorf("order: %+v", o)
	}
	merged := deepMerge(map[string]any{"a": map[string]any{"b": 1, "c": 2}, "d": 3},
		map[string]any{"a": map[string]any{"c": map[string]any{"__delete__": true}}, "d": map[string]any{"__delete__": true}})
	if !reflect.DeepEqual(merged, map[string]any{"a": map[string]any{"b": 1}}) {
		t.Errorf("merge: %v", merged)
	}
	if checkMarkers(map[string]any{"a": []any{map[string]any{"__delete__": true}}}, true) {
		t.Error("marker inside an array accepted")
	}
}
