package server_test

import (
	"strings"
	"testing"

	"github.com/qjoly/vitrine/internal/app"
)

func TestSpaceNotifications(t *testing.T) {
	t.Setenv("VITRINE_SIGNUP", "true")
	mails := &fakeMail{}
	base := setupWith(t, nil, func(s *app.Service) { s.Mail = mails })
	signup := func(email, name string) (*client, string) {
		c := newClient(t, base)
		_, me, _ := c.do("POST", "/api/auth/signup", map[string]any{"email": email, "name": name, "password": "correct horse battery"})
		return c, str(me, "id")
	}
	admin, _ := signup("adm@example.com", "Adm")
	bob, _ := signup("bob@example.com", "Bob")
	carol, _ := signup("carol@example.com", "Carol")
	dave, daveID := signup("dave@example.com", "Dave")
	member := func(space, typ, principal, role string) {
		t.Helper()
		if code, out, _ := bob.do("PUT", "/api/spaces/"+space+"/members", map[string]any{"type": typ, "principal": principal, "role": role}); code != 200 {
			t.Fatalf("member %s: %d %v", principal, code, out)
		}
	}
	_, sp, _ := bob.do("POST", "/api/spaces", map[string]any{"name": "Growth", "description": "Team pages"})
	space := str(sp, "id")
	mails.take()

	member(space, "user", "carol@example.com", "viewer")
	list, unread := inbox(t, carol)
	if len(list) != 1 || unread != 1 || list[0]["kind"] != "space" || str(list[0], "space", "id") != space ||
		str(list[0], "space", "name") != "Growth" || list[0]["artifact"] != nil || !strings.HasSuffix(str(list[0], "url"), "/s/"+space) {
		t.Fatalf("carol's inbox: %d %v", unread, list)
	}
	sent := mails.take()
	if len(sent) != 1 || sent[0].To != "carol@example.com" || !strings.Contains(sent[0].Subject, "Bob added you to Growth space") {
		t.Fatalf("mail: %+v", sent)
	}

	// A role change is not news, nor is being added through a group, nor one's own change.
	member(space, "user", "carol@example.com", "editor")
	admin.do("PATCH", "/api/admin/users/"+daveID, map[string]any{"groups": []string{"team"}})
	member(space, "group", "team", "viewer")
	member(space, "user", "bob@example.com", "manager")
	if list, _ := inbox(t, carol); len(list) != 1 {
		t.Fatalf("role change notified: %v", list)
	}
	for _, c := range []*client{dave, bob} {
		if list, _ := inbox(t, c); len(list) != 0 {
			t.Fatalf("unexpected notification: %v", list)
		}
	}
	if sent := mails.take(); len(sent) != 0 {
		t.Fatalf("unexpected mail: %+v", sent)
	}

	// Leaving hides it; deleting the space removes it.
	if code, _, _ := carol.do("DELETE", "/api/spaces/"+space+"/members/user/carol@example.com", nil); code != 204 {
		t.Fatalf("leave: %d", code)
	}
	if list, unread := inbox(t, carol); len(list) != 0 || unread != 0 {
		t.Fatalf("after leaving: %d %v", unread, list)
	}
	member(space, "user", "carol@example.com", "viewer")
	if list, _ := inbox(t, carol); len(list) != 2 {
		t.Fatalf("rejoin: %v", list)
	}
	if code, _, _ := bob.do("DELETE", "/api/spaces/"+space, nil); code != 204 {
		t.Fatalf("delete space: %d", code)
	}
	if list, _ := inbox(t, carol); len(list) != 0 {
		t.Fatalf("after delete: %v", list)
	}
}
