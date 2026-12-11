package server_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestSecurity(t *testing.T) {
	base := setup(t)
	alice := newClient(t, base)
	alice.do("POST", "/api/auth/signup", map[string]any{"email": "alice@example.com", "name": "", "password": "correct horse battery"})

	t.Run("cross-site login is rejected", func(t *testing.T) {
		req, _ := http.NewRequest("POST", base+"/api/auth/login", strings.NewReader(`{"email":"alice@example.com","password":"correct horse battery"}`))
		req.Header.Set("Origin", "https://evil.example")
		res, err := http.DefaultClient.Do(req)
		if err != nil || res.StatusCode != 403 {
			t.Fatalf("want 403, got %v %v", res.StatusCode, err)
		}
	})

	t.Run("anonymous visitors do not see emails", func(t *testing.T) {
		_, a, _ := alice.do("POST", "/api/artifacts", map[string]any{"title": "Pub", "files": []map[string]string{{"path": "index.html", "content": "<p>hi</p>"}}})
		id := str(a, "id")
		if code, _, _ := alice.do("PATCH", "/api/artifacts/"+id, map[string]any{"visibility": "public"}); code != 200 {
			t.Fatalf("make public: %d", code)
		}
		_, anon, _ := newClient(t, base).do("GET", "/api/artifacts/"+id, nil)
		if str(anon, "owner", "email") != "" || str(anon, "version", "author", "email") != "" || strings.Contains(str(anon, "owner", "name"), "@") {
			t.Fatalf("anonymous view leaks an email: %v", anon["owner"])
		}
		if _, own, _ := alice.do("GET", "/api/artifacts/"+id, nil); str(own, "owner", "email") != "alice@example.com" {
			t.Fatalf("signed-in view must keep the email: %v", own["owner"])
		}
	})

	t.Run("OAuth access tokens only work on MCP", func(t *testing.T) {
		redirect := "http://127.0.0.1:9/cb"
		_, reg, _ := newClient(t, base).do("POST", "/oauth/register", map[string]any{"client_name": "test", "redirect_uris": []string{redirect}})
		verifier := strings.Repeat("v", 50)
		sum := sha256.Sum256([]byte(verifier))
		q := url.Values{"client_id": {str(reg, "client_id")}, "redirect_uri": {redirect}, "response_type": {"code"},
			"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}}
		_, consent, _ := alice.do("POST", "/api/oauth/authorize", map[string]any{"query": q.Encode(), "approve": true})
		loc, _ := url.Parse(str(consent, "redirect"))
		token := func(form url.Values) (int, string, string) {
			res, err := http.PostForm(base+"/oauth/token", form)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			var out map[string]any
			_ = json.NewDecoder(res.Body).Decode(&out)
			return res.StatusCode, str(out, "access_token"), str(out, "refresh_token")
		}
		code, access, refresh := token(url.Values{"grant_type": {"authorization_code"}, "code": {loc.Query().Get("code")},
			"code_verifier": {verifier}, "redirect_uri": {redirect}, "client_id": {str(reg, "client_id")}})
		if code != 200 || access == "" {
			t.Fatalf("token exchange: %d", code)
		}
		m := &client{t: t, base: base, http: http.DefaultClient, token: access}
		if code, _, _ := m.do("GET", "/api/me", nil); code != 401 {
			t.Fatalf("REST with an OAuth token: want 401, got %d", code)
		}
		if code, _, _ := m.do("POST", "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "ping"}); code != 200 {
			t.Fatalf("MCP with an OAuth token: want 200, got %d", code)
		}
		if code, _, _ := token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}}); code != 200 {
			t.Fatalf("refresh: %d", code)
		}
		if code, _, _ := token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}}); code != 400 {
			t.Fatalf("replayed refresh token: want 400, got %d", code)
		}
	})

	t.Run("password change signs out other sessions", func(t *testing.T) {
		other := newClient(t, base)
		if code, _, _ := other.do("POST", "/api/auth/login", map[string]any{"email": "alice@example.com", "password": "correct horse battery"}); code != 200 {
			t.Fatalf("login: %d", code)
		}
		if code, _, _ := alice.do("POST", "/api/me/password", map[string]any{"current_password": "correct horse battery", "new_password": "another long passphrase"}); code != 204 {
			t.Fatalf("change password: %d", code)
		}
		if code, _, _ := other.do("GET", "/api/me", nil); code != 401 {
			t.Fatalf("other session: want 401, got %d", code)
		}
		if code, _, _ := alice.do("GET", "/api/me", nil); code != 200 {
			t.Fatalf("current session: want 200, got %d", code)
		}
	})
}
