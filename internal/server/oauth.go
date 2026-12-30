package server

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/store"
)

// OAuth 2.1 authorization server (with dynamic client registration and PKCE)
// so MCP clients such as Claude Desktop can connect through the user's SSO.

const (
	accessTTL  = time.Hour
	refreshTTL = 90 * 24 * time.Hour
	oauthScope = "vitrine"
)

func oauthCORS(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Mcp-Protocol-Version")
	h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
}

func (s *Server) protectedResourceMetadata(w http.ResponseWriter, r *http.Request) {
	oauthCORS(w)
	base := s.cfg.PublicURL.String()
	writeJSON(w, 200, map[string]any{
		"resource":                 base + "/mcp",
		"authorization_servers":    []string{base},
		"bearer_methods_supported": []string{"header"},
		"scopes_supported":         []string{oauthScope},
		"resource_name":            s.svc.Settings(r.Context()).InstanceName,
	})
}

func (s *Server) authServerMetadata(w http.ResponseWriter, r *http.Request) {
	oauthCORS(w)
	base := s.cfg.PublicURL.String()
	writeJSON(w, 200, map[string]any{
		"issuer":                                base,
		"authorization_endpoint":                base + "/oauth/authorize",
		"token_endpoint":                        base + "/oauth/token",
		"registration_endpoint":                 base + "/oauth/register",
		"revocation_endpoint":                   base + "/oauth/revoke",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
		"scopes_supported":                      []string{oauthScope},
	})
}

func oauthErr(w http.ResponseWriter, status int, code, desc string) {
	writeJSON(w, status, map[string]string{"error": code, "error_description": desc})
}

func validRedirectURI(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Fragment != "" {
		return false
	}
	switch u.Scheme {
	case "https":
		return u.Host != ""
	case "http":
		return isLoopback(u.Hostname())
	case "javascript", "data", "file", "vbscript", "":
		return false
	}
	return true // private-use schemes of native apps (cursor://, vscode://…)
}

func isLoopback(host string) bool { return host == "localhost" || host == "127.0.0.1" || host == "::1" }

func (s *Server) oauthRegister(w http.ResponseWriter, r *http.Request) {
	oauthCORS(w)
	if !s.loginLimit.Allow("register:" + clientIP(r)) {
		oauthErr(w, 429, "invalid_request", "too many registrations")
		return
	}
	var in struct {
		ClientName   string   `json:"client_name"`
		RedirectURIs []string `json:"redirect_uris"`
	}
	if err := readJSON(r, &in, 64<<10); err != nil {
		oauthErr(w, 400, "invalid_client_metadata", "invalid JSON")
		return
	}
	if len(in.RedirectURIs) == 0 || len(in.RedirectURIs) > 10 {
		oauthErr(w, 400, "invalid_redirect_uri", "redirect_uris is required")
		return
	}
	for _, u := range in.RedirectURIs {
		if !validRedirectURI(u) {
			oauthErr(w, 400, "invalid_redirect_uri", "unsupported redirect URI: "+u)
			return
		}
	}
	name := strings.TrimSpace(in.ClientName)
	if name == "" {
		name = "MCP client"
	}
	c := &store.OAuthClient{Name: clip(name, 80), RedirectURIs: in.RedirectURIs}
	if err := s.store.CreateOAuthClient(r.Context(), c); err != nil {
		oauthErr(w, 500, "server_error", "could not register client")
		return
	}
	writeJSON(w, 201, map[string]any{
		"client_id": c.ID, "client_id_issued_at": c.CreatedAt / 1000, "client_name": c.Name, "redirect_uris": c.RedirectURIs,
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"},
		"token_endpoint_auth_method": "none",
	})
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

type authzRequest struct {
	client      *store.OAuthClient
	redirectURI string
	state       string
	challenge   string
	scope       string
}

// redirectMatches compares redirect URIs, ignoring the port of loopback ones (RFC 8252).
func redirectMatches(registered []string, got string) bool {
	g, err := url.Parse(got)
	if err != nil {
		return false
	}
	for _, reg := range registered {
		if reg == got {
			return true
		}
		ru, err := url.Parse(reg)
		if err == nil && ru.Scheme == "http" && isLoopback(ru.Hostname()) && g.Scheme == "http" &&
			ru.Hostname() == g.Hostname() && ru.Path == g.Path {
			return true
		}
	}
	return false
}

// parseAuthz validates an authorization request. A nil request with a message
// means the error cannot be sent back to the client.
func (s *Server) parseAuthz(r *http.Request, q url.Values) (*authzRequest, string, string) {
	c, err := s.store.OAuthClient(r.Context(), q.Get("client_id"))
	if err != nil {
		return nil, "", "unknown client_id"
	}
	ru := q.Get("redirect_uri")
	if ru == "" && len(c.RedirectURIs) == 1 {
		ru = c.RedirectURIs[0]
	}
	if !redirectMatches(c.RedirectURIs, ru) {
		return nil, "", "redirect_uri does not match the registered client"
	}
	a := &authzRequest{client: c, redirectURI: ru, state: q.Get("state"), challenge: q.Get("code_challenge"), scope: oauthScope}
	switch {
	case q.Get("response_type") != "code":
		return a, "unsupported_response_type", "response_type must be code"
	case a.challenge == "" || q.Get("code_challenge_method") != "S256":
		return a, "invalid_request", "PKCE with S256 is required"
	}
	return a, "", ""
}

func (a *authzRequest) redirect(params url.Values) string {
	if a.state != "" {
		params.Set("state", a.state)
	}
	sep := "?"
	if strings.Contains(a.redirectURI, "?") {
		sep = "&"
	}
	return a.redirectURI + sep + params.Encode()
}

func (s *Server) oauthAuthorize(w http.ResponseWriter, r *http.Request) {
	a, code, msg := s.parseAuthz(r, r.URL.Query())
	if a == nil {
		http.Error(w, "Authorization error: "+msg, http.StatusBadRequest)
		return
	}
	if code != "" {
		http.Redirect(w, r, a.redirect(url.Values{"error": {code}, "error_description": {msg}}), http.StatusFound)
		return
	}
	http.Redirect(w, r, "/oauth/consent?"+r.URL.RawQuery, http.StatusFound)
}

func (s *Server) oauthConsentInfo(w http.ResponseWriter, r *http.Request) error {
	a, code, msg := s.parseAuthz(r, r.URL.Query())
	if a == nil || code != "" {
		return app.BadRequest("%s", msg)
	}
	writeJSON(w, 200, map[string]any{"client_name": a.client.Name, "redirect_uri": a.redirectURI, "scope": a.scope})
	return nil
}

func (s *Server) oauthConsent(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Query   string `json:"query"`
		Approve bool   `json:"approve"`
	}
	if err := readJSON(r, &in, 64<<10); err != nil {
		return err
	}
	q, err := url.ParseQuery(strings.TrimPrefix(in.Query, "?"))
	if err != nil {
		return app.BadRequest("invalid query")
	}
	a, code, msg := s.parseAuthz(r, q)
	if a == nil || code != "" {
		return app.BadRequest("%s", msg)
	}
	if !in.Approve {
		writeJSON(w, 200, map[string]string{"redirect": a.redirect(url.Values{"error": {"access_denied"}})})
		return nil
	}
	codeSecret := store.RandomToken("")
	err = s.store.CreateOAuthCode(r.Context(), codeSecret, &store.OAuthCode{ClientID: a.client.ID, UserID: actorOf(r).User.ID,
		RedirectURI: a.redirectURI, Challenge: a.challenge, Scope: a.scope, ExpiresAt: time.Now().Add(5 * time.Minute).UnixMilli()})
	if err != nil {
		return err
	}
	s.svc.Audit(r.Context(), actorOf(r), "oauth.authorize", "oauth_client", a.client.ID, a.client.Name, nil)
	writeJSON(w, 200, map[string]string{"redirect": a.redirect(url.Values{"code": {codeSecret}})})
	return nil
}

// issueTokens rotates the grant's refresh secret, then mints an access token.
func (s *Server) issueTokens(w http.ResponseWriter, r *http.Request, grant *store.Token, refreshSecret string) {
	refresh := store.RandomToken("vtr_")
	switch err := s.store.RotateGrant(r.Context(), grant.ID, refreshSecret, refresh, time.Now().Add(refreshTTL).UnixMilli()); err {
	case nil:
	case store.ErrNotFound:
		oauthErr(w, 400, "invalid_grant", "invalid refresh token")
		return
	default:
		oauthErr(w, 500, "server_error", "could not issue token")
		return
	}
	access := store.RandomToken("vta_")
	at := &store.Token{UserID: grant.UserID, Name: grant.Name, Kind: "access", Prefix: access[:8], ClientID: grant.ClientID,
		GrantID: grant.ID, ExpiresAt: time.Now().Add(accessTTL).UnixMilli()}
	if err := s.store.CreateToken(r.Context(), at, access); err != nil {
		oauthErr(w, 500, "server_error", "could not issue token")
		return
	}
	writeJSON(w, 200, map[string]any{"access_token": access, "token_type": "Bearer", "expires_in": int(accessTTL.Seconds()),
		"refresh_token": refresh, "scope": oauthScope})
}

func (s *Server) oauthToken(w http.ResponseWriter, r *http.Request) {
	oauthCORS(w)
	if err := r.ParseForm(); err != nil {
		oauthErr(w, 400, "invalid_request", "expected a form body")
		return
	}
	f := r.PostForm
	clientID := f.Get("client_id")
	if u, _, ok := r.BasicAuth(); ok && clientID == "" {
		clientID = u
	}
	switch f.Get("grant_type") {
	case "authorization_code":
		c, err := s.store.ConsumeOAuthCode(r.Context(), f.Get("code"))
		if err != nil || c.ClientID != clientID || (f.Get("redirect_uri") != "" && f.Get("redirect_uri") != c.RedirectURI) {
			oauthErr(w, 400, "invalid_grant", "invalid or expired authorization code")
			return
		}
		sum := sha256.Sum256([]byte(f.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != c.Challenge {
			oauthErr(w, 400, "invalid_grant", "PKCE verification failed")
			return
		}
		client, err := s.store.OAuthClient(r.Context(), c.ClientID)
		if err != nil {
			oauthErr(w, 400, "invalid_client", "unknown client")
			return
		}
		grant := &store.Token{UserID: c.UserID, Name: client.Name, Kind: "grant", Prefix: "oauth", ClientID: client.ID,
			ExpiresAt: time.Now().Add(refreshTTL).UnixMilli()}
		secret := store.RandomToken("vtr_")
		if err := s.store.CreateToken(r.Context(), grant, secret); err != nil {
			oauthErr(w, 500, "server_error", "could not issue token")
			return
		}
		s.issueTokens(w, r, grant, secret)
	case "refresh_token":
		grant, _, err := s.store.TokenBySecret(r.Context(), f.Get("refresh_token"), "grant")
		if err != nil || (clientID != "" && grant.ClientID != clientID) {
			oauthErr(w, 400, "invalid_grant", "invalid refresh token")
			return
		}
		s.issueTokens(w, r, grant, f.Get("refresh_token"))
	default:
		oauthErr(w, 400, "unsupported_grant_type", fmt.Sprintf("grant_type %q is not supported", f.Get("grant_type")))
	}
}

func (s *Server) oauthRevoke(w http.ResponseWriter, r *http.Request) {
	oauthCORS(w)
	_ = r.ParseForm()
	if t, _, err := s.store.TokenBySecret(r.Context(), r.PostForm.Get("token"), "grant", "access"); err == nil {
		id := t.ID
		if t.GrantID != "" {
			id = t.GrantID
		}
		_ = s.store.DeleteToken(r.Context(), t.UserID, id)
	}
	w.WriteHeader(http.StatusOK)
}

// serveMCP authenticates the bearer token and hands the request to the MCP server.
func (s *Server) serveMCP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Mcp-Session-Id, Mcp-Protocol-Version, Mcp-Method, Mcp-Name, Last-Event-ID")
	h.Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
	h.Set("Access-Control-Expose-Headers", "Mcp-Session-Id, WWW-Authenticate")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	unauthorized := func(msg string) {
		h.Set("WWW-Authenticate", fmt.Sprintf(`Bearer resource_metadata="%s/.well-known/oauth-protected-resource", scope="%s"`, s.cfg.PublicURL, oauthScope))
		oauthErr(w, http.StatusUnauthorized, "invalid_token", msg)
	}
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		unauthorized("authentication required")
		return
	}
	// OAuth access tokens are scoped to MCP; the REST API takes PATs only.
	actor, err := s.resolveActor(r, "pat", "access")
	if err != nil || actor.User == nil {
		unauthorized("invalid or expired token")
		return
	}
	actor.Via = "mcp"
	s.mcp.ServeHTTP(w, r, actor, func() (*app.Actor, error) { return s.resolveActor(r, "pat", "access") })
}

var _ = json.Marshal
