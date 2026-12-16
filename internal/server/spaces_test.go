package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// ids lists the artifact ids of a list response.
func ids(t *testing.T, c *client, path string) map[string]bool {
	t.Helper()
	code, out, _ := c.do("GET", path, nil)
	if code != 200 {
		t.Fatalf("%s: %d %v", path, code, out)
	}
	got := map[string]bool{}
	items, _ := out["items"].([]any)
	for _, it := range items {
		got[it.(map[string]any)["id"].(string)] = true
	}
	return got
}

// list decodes a JSON array response.
func list(t *testing.T, c *client, path string) []map[string]any {
	t.Helper()
	code, out, _ := c.do("GET", path, nil)
	var items []map[string]any
	if code != 200 || json.Unmarshal([]byte(str(out, "_raw")), &items) != nil {
		t.Fatalf("%s: %d %v", path, code, out)
	}
	return items
}

func TestSpaces(t *testing.T) {
	t.Setenv("VITRINE_SIGNUP", "true")
	base := setup(t)
	signup := func(email string) (*client, string) {
		c := newClient(t, base)
		code, me, _ := c.do("POST", "/api/auth/signup", map[string]any{"email": email, "name": email[:3], "password": "correct horse battery"})
		if code != 201 && code != 200 {
			t.Fatalf("signup %s: %d %v", email, code, me)
		}
		return c, str(me, "id")
	}
	admin, _ := signup("adm@example.com")
	bob, _ := signup("bob@example.com")
	carol, _ := signup("car@example.com")
	dave, daveID := signup("dav@example.com")
	create := func(c *client, title string) string {
		code, a, _ := c.do("POST", "/api/artifacts", map[string]any{"title": title, "files": []map[string]string{{"path": "index.html", "content": "<p>x</p>"}}})
		if code != 201 {
			t.Fatalf("create %s: %d %v", title, code, a)
		}
		return str(a, "id")
	}
	move := func(c *client, art string, space any) (int, map[string]any) {
		code, out, _ := c.do("PUT", "/api/artifacts/"+art+"/space", map[string]any{"space_id": space})
		return code, out
	}
	member := func(c *client, space, typ, principal, role string) int {
		code, _, _ := c.do("PUT", "/api/spaces/"+space+"/members", map[string]any{"type": typ, "principal": principal, "role": role})
		return code
	}

	code, sp, _ := bob.do("POST", "/api/spaces", map[string]any{"name": "Growth", "description": "Team pages"})
	if code != 201 || str(sp, "role") != "manager" || sp["can_manage"] != true {
		t.Fatalf("create space: %d %v", code, sp)
	}
	space := str(sp, "id")
	art := create(bob, "Plan")
	if code, a := move(bob, art, space); code != 200 || str(a, "space", "name") != "Growth" {
		t.Fatalf("move in: %d %v", code, a)
	}

	// Non-members see neither the space nor its artifacts.
	for _, p := range []string{"/api/spaces/" + space, "/api/artifacts/" + art, "/api/artifacts?space=" + space} {
		if code, _, _ := carol.do("GET", p, nil); code != 404 {
			t.Fatalf("non-member %s: want 404, got %d", p, code)
		}
	}
	if ids(t, carol, "/api/artifacts")[art] {
		t.Fatal("non-member lists a space artifact")
	}

	// Viewer by user: reads, cannot edit.
	if code := member(bob, space, "user", "car@example.com", "viewer"); code != 200 {
		t.Fatalf("add carol: %d", code)
	}
	if code, a, _ := carol.do("GET", "/api/artifacts/"+art, nil); code != 200 || str(a, "role") != "viewer" || str(a, "space", "id") != space {
		t.Fatalf("viewer get: %d %v", code, a)
	}
	if code, _, _ := carol.do("PATCH", "/api/artifacts/"+art, map[string]any{"title": "Nope"}); code != 403 {
		t.Fatalf("viewer edit: want 403, got %d", code)
	}
	if !ids(t, carol, "/api/artifacts")[art] || !ids(t, carol, "/api/artifacts?space="+space)[art] || ids(t, carol, "/api/artifacts?space=none")[art] {
		t.Fatal("list filter or inclusion wrong for a space member")
	}
	if got := list(t, carol, "/api/spaces"); len(got) != 1 || got[0]["id"] != space {
		t.Fatalf("carol's spaces: %v", got)
	}

	// Editor by group: may edit.
	if code, _, _ := admin.do("PATCH", "/api/admin/users/"+daveID, map[string]any{"groups": []string{"team"}}); code != 200 {
		t.Fatalf("set groups: %d", code)
	}
	if code := member(bob, space, "group", "team", "editor"); code != 200 {
		t.Fatalf("add group: %d", code)
	}
	if code, a, _ := dave.do("PATCH", "/api/artifacts/"+art, map[string]any{"title": "Plan v2"}); code != 200 || str(a, "role") != "editor" {
		t.Fatalf("group editor edit: %d %v", code, a)
	}
	if code, _, _ := dave.do("PATCH", "/api/artifacts/"+art, map[string]any{"visibility": "org"}); code != 403 {
		t.Fatalf("space editor changing visibility: want 403, got %d", code)
	}

	// Moves: owner + editor of the space, nobody else.
	if code, _ := move(dave, create(dave, "Dave's"), space); code != 200 {
		t.Fatalf("owner + space editor move: %d", code)
	}
	if code, _ := move(carol, create(carol, "Carol's"), space); code != 403 {
		t.Fatalf("space viewer move: want 403, got %d", code)
	}
	if code, _ := move(dave, art, nil); code != 403 {
		t.Fatalf("non-owner editor move out: want 403, got %d", code)
	}
	if code, _, _ := carol.do("PUT", "/api/spaces/"+space+"/members", map[string]any{"type": "user", "principal": "car@example.com", "role": "manager"}); code != 403 {
		t.Fatalf("viewer managing members: want 403, got %d", code)
	}

	// The last manager stays.
	if code, _, _ := bob.do("DELETE", "/api/spaces/"+space+"/members/user/bob@example.com", nil); code != 409 {
		t.Fatalf("remove last manager: want 409, got %d", code)
	}
	if code := member(bob, space, "user", "bob@example.com", "editor"); code != 409 {
		t.Fatalf("demote last manager: want 409, got %d", code)
	}
	if code := member(bob, space, "user", "car@example.com", "manager"); code != 200 {
		t.Fatalf("promote carol: %d", code)
	}
	if code, _, _ := bob.do("DELETE", "/api/spaces/"+space+"/members/user/bob@example.com", nil); code != 204 {
		t.Fatalf("leave with another manager: %d", code)
	}
	// Bob still owns his artifact; the manager may take it out of the space.
	if code, a := move(carol, art, nil); code != 200 || a["space"] != nil {
		t.Fatalf("manager move out: %d %v", code, a)
	}
	if code, _ := move(bob, art, space); code != 404 {
		t.Fatalf("owner moving into a space he left: want 404, got %d", code)
	}

	// Admins see every space; deleting one detaches its artifacts.
	if got := list(t, admin, "/api/spaces"); len(got) != 1 {
		t.Fatalf("admin spaces: %v", got)
	}

	// An admin cannot open someone's private artifact to a space of theirs.
	_, adminSpace, _ := admin.do("POST", "/api/spaces", map[string]any{"name": "Admin's"})
	if code, _ := move(admin, create(carol, "Private"), str(adminSpace, "id")); code != 403 {
		t.Fatalf("admin moving another's artifact in: want 403, got %d", code)
	}

	// A space whose only manager was deleted still lets members leave.
	eve, eveID := signup("eve@example.com")
	_, eveSpace, _ := eve.do("POST", "/api/spaces", map[string]any{"name": "Orphan"})
	orphan := str(eveSpace, "id")
	if code := member(eve, orphan, "user", "car@example.com", "viewer"); code != 200 {
		t.Fatalf("add carol to orphan: %d", code)
	}
	if code, _, _ := admin.do("DELETE", "/api/admin/users/"+eveID, nil); code != 204 && code != 200 {
		t.Fatalf("delete eve: %d", code)
	}
	if code, _, _ := carol.do("DELETE", "/api/spaces/"+orphan+"/members/user/car@example.com", nil); code != 204 {
		t.Fatalf("leave a space with no manager: want 204, got %d", code)
	}
	davesArt := create(dave, "Kept")
	move(dave, davesArt, space)
	if code, _, _ := carol.do("DELETE", "/api/spaces/"+space, nil); code != 204 {
		t.Fatalf("delete space: %d", code)
	}
	if code, a, _ := dave.do("GET", "/api/artifacts/"+davesArt, nil); code != 200 || a["space"] != nil || str(a, "role") != "owner" {
		t.Fatalf("after delete: %d %v", code, a)
	}
	if code, _, _ := carol.do("GET", "/api/artifacts/"+davesArt, nil); code != 404 {
		t.Fatalf("access through a deleted space: want 404, got %d", code)
	}
}

func TestSpaceGuests(t *testing.T) {
	t.Setenv("VITRINE_SIGNUP", "true")
	base := setup(t)
	alice := newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	_, st, _ := alice.do("GET", "/api/admin/settings", nil)
	st["default_role"] = "guest"
	alice.do("PUT", "/api/admin/settings", st)
	gus := newClient(t, base)
	gus.do("POST", "/api/auth/signup", map[string]any{"email": "gus@example.com", "password": "gus password 12"})

	if code, _, _ := gus.do("POST", "/api/spaces", map[string]any{"name": "Mine"}); code != 403 {
		t.Fatalf("guest creating a space: want 403, got %d", code)
	}
	_, sp, _ := alice.do("POST", "/api/spaces", map[string]any{"name": "Partners"})
	space := str(sp, "id")
	_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Org page", "visibility": "org", "space_id": space,
		"files": []map[string]string{{"path": "index.html", "content": "<p>x</p>"}}})
	art := str(a, "id")
	if str(a, "space", "id") != space {
		t.Fatalf("create in space: %v", a)
	}
	if code, _, _ := gus.do("GET", "/api/artifacts/"+art, nil); code != 404 {
		t.Fatalf("guest before membership: want 404, got %d", code)
	}
	if code, _, _ := alice.do("PUT", "/api/spaces/"+space+"/members", map[string]any{"type": "user", "principal": "gus@example.com", "role": "manager"}); code != 200 {
		t.Fatalf("add guest: %d", code)
	}
	if code, a, _ := gus.do("GET", "/api/artifacts/"+art, nil); code != 200 || str(a, "role") != "editor" {
		t.Fatalf("guest member: %d %v", code, a)
	}
	code, got, _ := gus.do("GET", "/api/spaces/"+space, nil)
	if code != 200 || got["can_manage"] != false {
		t.Fatalf("guests never manage: %d %v", code, got)
	}
	for _, m := range got["members"].([]any) {
		u := m.(map[string]any)["user"].(map[string]any)
		if u["email"] == "alice@example.com" {
			t.Fatal("a guest sees another member's email")
		}
	}
}

func TestSpacesMCP(t *testing.T) {
	base := setup(t)
	c := newClient(t, base)
	c.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "Alice", "password": "correct horse battery"})
	_, tok, _ := c.do("POST", "/api/tokens", map[string]any{"name": "ci"})
	m := &client{t: t, base: base, http: http.DefaultClient, token: str(tok, "secret")}
	call := func(name string, args map[string]any) (string, map[string]any) {
		t.Helper()
		_, out, _ := m.do("POST", "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		res, _ := out["result"].(map[string]any)
		if isErr, _ := res["isError"].(bool); isErr {
			t.Fatalf("%s: %v", name, res)
		}
		sc, _ := res["structuredContent"].(map[string]any)
		content, _ := res["content"].([]any)
		return str(content[0].(map[string]any), "text"), sc
	}

	if text, _ := call("list_spaces", map[string]any{}); !strings.Contains(text, "no space") {
		t.Fatalf("empty list_spaces: %s", text)
	}
	_, sp, _ := c.do("POST", "/api/spaces", map[string]any{"name": "Docs"})
	space := str(sp, "id")
	if text, _ := call("list_spaces", map[string]any{}); !strings.Contains(text, space) || !strings.Contains(text, "manager") {
		t.Fatalf("list_spaces: %s", text)
	}
	_, a := call("publish_artifact", map[string]any{"title": "Doc", "content": "<p>x</p>", "space": space})
	if str(a, "space", "id") != space {
		t.Fatalf("publish in space: %v", a)
	}
	id := str(a, "id")
	if _, a := call("publish_artifact", map[string]any{"id": id, "space": "none"}); a["space"] != nil {
		t.Fatalf("take out of space: %v", a)
	}
	_, out := call("list_artifacts", map[string]any{"space": "none"})
	if items, _ := out["items"].([]any); len(items) != 1 {
		t.Fatalf("list_artifacts space=none: %v", out)
	}
}
