package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/auth"
	"github.com/qjoly/vitrine/internal/store"
)

const demoEmail, demoPassword = "demo@example.com", "vitrine-demo"

// setupDemo starts a demo-mode server with the shared account and an admin.
func setupDemo(t *testing.T) string {
	t.Setenv("VITRINE_DEMO", "true")
	t.Setenv("VITRINE_DEMO_NOTICE", "Resets every night.")
	t.Setenv("VITRINE_ALLOW_PUBLIC", "true")
	t.Setenv("VITRINE_WEBHOOKS", "true")
	return setupWith(t, nil, func(svc *app.Service) {
		ctx := context.Background()
		for _, u := range []*store.User{{Email: demoEmail, Name: "Demo", Role: "member"}, {Email: "root@example.com", Name: "Root", Role: "admin"}} {
			pw := demoPassword
			if u.Role == "admin" {
				pw = "root password 1"
			}
			u.PasswordHash, _ = auth.HashPassword(pw)
			if err := svc.Store.CreateUser(ctx, u); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestInstanceDemoInfo(t *testing.T) {
	_, plain, _ := newClient(t, setup(t)).do("GET", "/api/instance", nil)
	if _, ok := plain["demo"]; ok {
		t.Fatalf("demo info outside demo mode: %v", plain)
	}

	_, inst, _ := newClient(t, setupDemo(t)).do("GET", "/api/instance", nil)
	if str(inst, "demo", "email") != demoEmail || str(inst, "demo", "password") != demoPassword || str(inst, "demo", "notice") != "Resets every night." {
		t.Fatalf("demo info: %v", inst["demo"])
	}
	if inst["signup"] != false || inst["password_login"] != true || inst["allow_public"] != false || inst["ai_enabled"] != false || inst["email_enabled"] != false {
		t.Fatalf("demo mode must force sign-up, public links, AI and email off: %v", inst)
	}
}

func TestDemoAccountGuards(t *testing.T) {
	base := setupDemo(t)
	c := newClient(t, base)
	if code, out, _ := c.do("POST", "/api/auth/signup", map[string]any{"email": "eve@example.com", "name": "Eve", "password": "eve password 1"}); code < 400 {
		t.Fatalf("sign-up must be off in demo mode: %d %v", code, out)
	}
	if code, out, _ := c.do("POST", "/api/auth/login", map[string]any{"email": demoEmail, "password": demoPassword}); code != 200 {
		t.Fatalf("demo login: %d %v", code, out)
	}
	if code, _, _ := c.do("PATCH", "/api/me", map[string]any{"name": "Mallory"}); code != 403 {
		t.Fatalf("profile change: want 403, got %d", code)
	}
	if code, _, _ := c.do("POST", "/api/me/password", map[string]any{"current_password": demoPassword, "new_password": "locked out now"}); code != 403 {
		t.Fatalf("password change: want 403, got %d", code)
	}
	if code, _, _ := c.do("POST", "/api/notifications/webhook/test", nil); code != 403 {
		t.Fatalf("webhooks must be off: %d", code)
	}
	if code, out, _ := c.do("POST", "/api/tokens", map[string]any{"name": "mcp"}); code != 201 {
		t.Fatalf("tokens keep working: %d %v", code, out)
	}
	code, a, _ := c.do("POST", "/api/artifacts", map[string]any{"title": "Mine", "files": []map[string]string{{"path": "index.md", "content": "# Hi"}}})
	if code != 201 {
		t.Fatalf("create: %d %v", code, a)
	}
	if code, _, _ := c.do("PATCH", "/api/artifacts/"+str(a, "id"), map[string]any{"visibility": "public"}); code < 400 {
		t.Fatalf("public links must be off: %d", code)
	}

	// Not even an admin can lock visitors out.
	admin := newClient(t, base)
	admin.do("POST", "/api/auth/login", map[string]any{"email": "root@example.com", "password": "root password 1"})
	_, users, _ := admin.do("GET", "/api/admin/users", nil)
	var list []map[string]any
	_ = json.Unmarshal([]byte(str(users, "_raw")), &list)
	var id string
	for _, u := range list {
		if str(u, "email") == demoEmail {
			id = str(u, "id")
		}
	}
	if id == "" {
		t.Fatalf("demo account not listed: %v", users)
	}
	if code, _, _ := admin.do("PATCH", "/api/admin/users/"+id, map[string]any{"disabled": true}); code != 403 {
		t.Fatalf("admin update: want 403, got %d", code)
	}
	if code, _, _ := admin.do("DELETE", "/api/admin/users/"+id, nil); code != 403 {
		t.Fatalf("admin delete: want 403, got %d", code)
	}
}

// Failed logins on the public demo email must not lock every visitor out.
func TestDemoLoginIgnoresFailureLockout(t *testing.T) {
	base := setupDemo(t)
	login := func(i int, email, pw string) int {
		b, _ := json.Marshal(map[string]string{"email": email, "password": pw})
		req, _ := http.NewRequest("POST", base+"/api/auth/login", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", base)
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("203.0.113.%d", i%250+1))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	for i := range 60 {
		login(i, demoEmail, "wrong password")
		login(i, "root@example.com", "wrong password")
	}
	if code := login(100, demoEmail, demoPassword); code != 200 {
		t.Fatalf("demo login after failures: %d", code)
	}
	if code := login(101, "root@example.com", "root password 1"); code != 429 {
		t.Fatalf("other accounts keep the lockout: %d", code)
	}
}
