package app

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/qjoly/vitrine/internal/store"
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

func dbService(t *testing.T) (*Service, *Actor, *Actor, string) {
	t.Helper()
	ctx := context.Background()
	s, _ := digestService(t, filepath.Join(t.TempDir(), "db.db"))
	ann, bob := &store.User{Email: "ann@example.com", Name: "Ann"}, &store.User{Email: "bob@example.com", Name: "Bob"}
	for _, u := range []*store.User{ann, bob} {
		if err := s.Store.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	owner := &Actor{User: ann, Via: "api"}
	locked := []DBRule{{Path: "locks", Write: "editor"}}
	a, err := s.Create(ctx, owner, CreateInput{Title: "DB", Files: map[string][]byte{"index.html": []byte("v1")}, DBRules: &locked})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddShare(ctx, owner, a.ID, "user", bob.Email, "viewer"); err != nil {
		t.Fatal(err)
	}
	return s, owner, &Actor{User: bob, Via: "api"}, a.ID
}

func TestDBAcquire(t *testing.T) {
	ctx := context.Background()
	s, ann, bob, id := dbService(t)
	now := int64(1_800_000_000_000)
	t.Cleanup(func() { dbNow = store.Now })
	dbNow = func() int64 { return now }
	access := func(a *Actor) *DBAccess {
		x, err := s.DBAccessFor(ctx, a, id, "")
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	acquire := func(a *Actor, op DBOp) *DBLease {
		t.Helper()
		op.Op, op.Path = "acquire", "turns/t1"
		l, err := s.DBAcquire(ctx, access(a), op)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}

	// Granted without data: the document is not created.
	if l := acquire(ann, DBOp{Holder: "h1"}); !l.Acquired || l.Holder != "h1" || l.Version != 0 || l.ExpiresAt != ts(now+30_000) {
		t.Fatalf("grant: %+v", l)
	}
	if d, _ := s.DBGet(ctx, access(ann), "turns/t1"); d != nil {
		t.Fatalf("acquire without data created %v", d)
	}
	// Busy: when it ends, never who holds it; the data is not merged.
	if l := acquire(bob, DBOp{Holder: "h2", Data: json.RawMessage(`{"turn":"bob"}`)}); l.Acquired || l.Holder != "" || l.Version != 0 || l.ExpiresAt != ts(now+30_000) {
		t.Fatalf("busy: %+v", l)
	}
	// The same holder renews, and its data is merged into a new document.
	now += 10_000
	if l := acquire(ann, DBOp{Holder: "h1", TTLMs: 5_000, Data: json.RawMessage(`{"turn":"ann","n":1}`)}); !l.Acquired || l.Version != 1 || l.ExpiresAt != ts(now+5_000) {
		t.Fatalf("renew: %+v", l)
	}
	// Once it expires, another holder gets it.
	now += 5_000
	if l := acquire(bob, DBOp{Holder: "h2", TTLMs: 1, Data: json.RawMessage(`{"turn":"bob"}`)}); !l.Acquired || l.Version != 2 || l.ExpiresAt != ts(now+1_000) {
		t.Fatalf("after expiry: %+v", l)
	}
	if d, _ := s.DBGet(ctx, access(bob), "turns/t1"); d == nil || string(d.Data) != `{"n":1,"turn":"bob"}` {
		t.Fatalf("merged: %v", d)
	}
	now += 1_000
	if l := acquire(ann, DBOp{Holder: "h1", TTLMs: 1 << 40}); !l.Acquired || l.ExpiresAt != ts(now+600_000) {
		t.Fatalf("clamped: %+v", l)
	}

	// Acquiring needs the right to write the path.
	_, err := s.DBAcquire(ctx, access(bob), DBOp{Op: "acquire", Path: "locks/l1", Holder: "h2"})
	if AsError(err).Status != 403 {
		t.Fatalf("viewer under an editor rule: %v", err)
	}
	if l, err := s.DBAcquire(ctx, access(ann), DBOp{Op: "acquire", Path: "locks/l1", Holder: "h1"}); err != nil || !l.Acquired {
		t.Fatalf("owner: %+v %v", l, err)
	}
	for _, op := range []DBOp{{Op: "acquire", Path: "turns/t2"}, {Op: "acquire", Path: "turns", Holder: "h"}, {Op: "acquire", Path: "turns/t2", Holder: "h", IfVersion: 1}} {
		if _, err := s.DBAcquire(ctx, access(ann), op); AsError(err).Status != 400 {
			t.Errorf("%+v: %v", op, err)
		}
	}
	if _, err := s.DBWriteCall(ctx, access(ann), []DBOp{{Op: "acquire", Path: "turns/t3", Holder: "h"}, {Op: "delete", Path: "turns/t4"}}, false); AsError(err).Status != 400 {
		t.Fatalf("acquire in a batch: %v", err)
	}
}

func TestDBRulesFollowVersions(t *testing.T) {
	ctx := context.Background()
	s, ann, bob, id := dbService(t)
	versionID := func(ref string) string {
		_, v, err := s.ResolveVersion(ctx, ann, id, ref)
		if err != nil {
			t.Fatal(err)
		}
		return v.ID
	}
	// canWrite tells whether bob may write locks/l1 on a page serving version ref.
	canWrite := func(ref string) bool {
		t.Helper()
		x, err := s.DBAccessForView(ctx, &ViewClaims{A: id, V: versionID(ref), U: bob.UserID()})
		if err != nil {
			t.Fatal(err)
		}
		return x.can([]string{"locks", "l1"}, true)
	}
	rulesOf := func(ref string) string {
		_, v, _ := s.ResolveVersion(ctx, ann, id, ref)
		if v.DBRules == nil {
			return "none"
		}
		return *v.DBRules
	}
	publish := func(html string, rules *[]DBRule) error {
		d, err := s.Get(ctx, ann, id)
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = s.Publish(ctx, ann, id, PublishInput{BaseVersion: d.Version.ID, Files: map[string][]byte{"index.html": []byte(html)}, DBRules: rules})
		return err
	}
	open := []DBRule{}

	if canWrite("1") {
		t.Fatal("v1 locks the path")
	}
	if err := publish("v2", &open); err != nil {
		t.Fatal(err)
	}
	if !canWrite("2") || canWrite("1") {
		t.Fatal("v2 opens it; a page pinned to v1 keeps v1's rules")
	}
	// Omitted rules carry forward; rules alone make a version; the same rules again change nothing.
	if err := publish("v3", nil); err != nil || rulesOf("3") != "[]" {
		t.Fatalf("carried: %s %v", rulesOf("3"), err)
	}
	if err := publish("v3", nil); AsError(err).Status != 400 {
		t.Fatalf("no change: %v", err)
	}
	locked := []DBRule{{Path: "locks", Write: "owner"}}
	if err := publish("v3", &locked); err != nil || canWrite("4") {
		t.Fatalf("rules only: %v", err)
	}
	if canWrite("3") {
		t.Fatal("an older version never grants more than the live rules")
	}

	// A version that declares no rules (older than versioned rules) runs with the live version's.
	if _, err := s.Store.DB.Exec(`UPDATE versions SET db_rules = NULL WHERE id = ?`, versionID("2")); err != nil {
		t.Fatal(err)
	}
	if canWrite("2") {
		t.Fatal("v2 now runs with the live rules")
	}
	r, err := s.DBRulesGet(ctx, ann, id, "2")
	if err != nil || !r.Inherited || r.Version != 2 || len(r.Rules) != 1 {
		t.Fatalf("rules of v2: %+v %v", r, err)
	}

	// db_rules_set changes the live version in place.
	if _, err := s.DBRulesSet(ctx, ann, id, []DBRule{}); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.DBRulesGet(ctx, ann, id, ""); r.Version != 4 || len(r.Rules) != 0 || r.Inherited || !canWrite("2") || !canWrite("4") {
		t.Fatalf("set in place: %+v", r)
	}
	if _, err := s.DBRulesGet(ctx, bob, id, ""); AsError(err).Status != 403 {
		t.Fatalf("viewers cannot read the rules: %v", err)
	}

	// Restoring brings a version's rules back: its own, else the live ones.
	if _, _, err := s.RestoreVersion(ctx, ann, id, "1"); err != nil || rulesOf("5") != rulesOf("1") || canWrite("5") {
		t.Fatalf("restore v1: %s %v", rulesOf("5"), err)
	}
	if _, _, err := s.RestoreVersion(ctx, ann, id, "2"); err != nil || rulesOf("6") != rulesOf("5") {
		t.Fatalf("restore v2: %s %v", rulesOf("6"), err)
	}

	// A fork copies the live rules.
	f, err := s.Fork(ctx, bob, id, "")
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := s.DBRulesGet(ctx, bob, f.ID, ""); len(r.Rules) != 1 || r.Rules[0].Path != "locks" {
		t.Fatalf("fork: %+v", r)
	}
}
