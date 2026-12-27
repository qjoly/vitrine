package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"
)

func (s *Server) routes(m *http.ServeMux) {
	m.HandleFunc("GET /healthz", s.healthz)
	m.HandleFunc("GET /api/instance", s.api(s.instance))

	// Auth
	m.HandleFunc("POST /api/auth/login", s.api(s.login))
	m.HandleFunc("POST /api/auth/signup", s.api(s.signup))
	m.HandleFunc("POST /api/auth/logout", s.api(s.logout))
	m.HandleFunc("GET /auth/oidc/login", s.oidcLogin)
	m.HandleFunc("GET /auth/oidc/callback", s.oidcCallback)
	m.HandleFunc("GET /api/me", s.authed(s.me))
	m.HandleFunc("PATCH /api/me", s.authed(s.updateMe))
	m.HandleFunc("POST /api/me/password", s.authed(s.changePassword))
	m.HandleFunc("GET /api/tokens", s.authed(s.listTokens))
	m.HandleFunc("POST /api/tokens", s.authed(s.createToken))
	m.HandleFunc("DELETE /api/tokens/{id}", s.authed(s.deleteToken))

	// Artifacts
	m.HandleFunc("GET /api/artifacts", s.authed(s.listArtifacts))
	m.HandleFunc("POST /api/artifacts", s.authed(s.createArtifact))
	m.HandleFunc("POST /api/artifacts/import", s.authed(s.importArtifact))
	m.HandleFunc("GET /api/artifacts/{id}", s.api(s.getArtifact))
	m.HandleFunc("PATCH /api/artifacts/{id}", s.authed(s.patchArtifact))
	m.HandleFunc("DELETE /api/artifacts/{id}", s.authed(s.deleteArtifact))
	m.HandleFunc("POST /api/artifacts/{id}/restore", s.authed(s.restoreArtifact))
	m.HandleFunc("POST /api/artifacts/{id}/versions", s.authed(s.publishVersion))
	m.HandleFunc("POST /api/artifacts/{id}/import", s.authed(s.importVersion))
	m.HandleFunc("POST /api/artifacts/{id}/edit", s.authed(s.editArtifact))
	m.HandleFunc("POST /api/artifacts/{id}/visual-edit", s.authed(s.visualEdit))
	m.HandleFunc("GET /api/artifacts/{id}/versions", s.api(s.listVersions))
	m.HandleFunc("GET /api/artifacts/{id}/versions/{n}", s.api(s.getVersion))
	m.HandleFunc("GET /api/artifacts/{id}/versions/{n}/files/{path...}", s.api(s.getVersionFile))
	m.HandleFunc("POST /api/artifacts/{id}/versions/{n}/restore", s.authed(s.restoreVersion))
	m.HandleFunc("POST /api/artifacts/{id}/fork", s.authed(s.forkArtifact))
	m.HandleFunc("GET /api/artifacts/{id}/download", s.api(s.downloadArtifact))
	m.HandleFunc("POST /api/artifacts/{id}/view-token", s.api(s.viewToken))
	m.HandleFunc("PUT /api/artifacts/{id}/favorite", s.authed(s.favorite(true)))
	m.HandleFunc("DELETE /api/artifacts/{id}/favorite", s.authed(s.favorite(false)))
	m.HandleFunc("GET /api/artifacts/{id}/shares", s.authed(s.listShares))
	m.HandleFunc("POST /api/artifacts/{id}/shares", s.authed(s.addShare))
	m.HandleFunc("DELETE /api/artifacts/{id}/shares/{type}/{principal}", s.authed(s.removeShare))
	m.HandleFunc("GET /api/artifacts/{id}/events", s.api(s.artifactEvents))
	m.HandleFunc("GET /api/artifacts/{id}/comments", s.api(s.listComments))
	m.HandleFunc("POST /api/artifacts/{id}/comments", s.authed(s.addComment))
	m.HandleFunc("PATCH /api/comments/{id}", s.authed(s.patchComment))
	m.HandleFunc("DELETE /api/comments/{id}", s.authed(s.deleteComment))
	m.HandleFunc("GET /api/artifacts/{id}/data", s.authed(s.listData))
	m.HandleFunc("DELETE /api/artifacts/{id}/data", s.authed(s.deleteData))
	m.HandleFunc("GET /api/artifacts/{id}/db", s.authed(s.listDB))
	m.HandleFunc("GET /api/artifacts/{id}/db/rules", s.authed(s.getDBRules))
	m.HandleFunc("PUT /api/artifacts/{id}/db/rules", s.authed(s.putDBRules))
	m.HandleFunc("GET /api/artifacts/{id}/db/{action}", s.authed(s.apiDB))
	m.HandleFunc("POST /api/artifacts/{id}/db/{action}", s.authed(s.apiDB))
	m.HandleFunc("GET /api/artifacts/{id}/assets", s.authed(s.listAssets))
	m.HandleFunc("DELETE /api/artifacts/{id}/assets/{asset}", s.authed(s.deleteAsset))
	m.HandleFunc("POST /api/artifacts/{id}/assets/copy", s.authed(s.copyAssets))
	m.HandleFunc("POST /api/artifacts/{id}/files/copy", s.authed(s.copyFiles))
	m.HandleFunc("GET /api/artifacts/{id}/live", s.authed(s.liveEvents))
	m.HandleFunc("POST /api/artifacts/{id}/live/open", s.authed(s.liveOpen))
	m.HandleFunc("GET /api/artifacts/{id}/live/pull", s.authed(s.livePull))
	m.HandleFunc("POST /api/artifacts/{id}/live/push", s.authed(s.livePush))
	m.HandleFunc("POST /api/artifacts/{id}/live/cursor", s.authed(s.liveCursor))
	m.HandleFunc("POST /api/artifacts/{id}/live/save", s.authed(s.liveSave))
	m.HandleFunc("GET /api/artifacts/{id}/follow", s.authed(s.getFollow))
	m.HandleFunc("PUT /api/artifacts/{id}/follow", s.authed(s.setFollow))
	m.HandleFunc("GET /api/artifacts/{id}/viewers", s.authed(s.listViewers))
	m.HandleFunc("GET /api/notifications", s.authed(s.listNotifications))
	m.HandleFunc("GET /api/notifications/unread", s.authed(s.unreadNotifications))
	m.HandleFunc("POST /api/notifications/read", s.authed(s.readNotifications))
	m.HandleFunc("GET /api/notifications/prefs", s.authed(s.notifyPrefs))
	m.HandleFunc("PUT /api/notifications/prefs", s.authed(s.saveNotifyPrefs))
	m.HandleFunc("POST /api/notifications/webhook/test", s.authed(s.testWebhook))
	m.HandleFunc("POST /api/notifications/digest", s.authed(s.sendDigest))
	m.HandleFunc("PUT /api/artifacts/{id}/space", s.authed(s.moveArtifact))
	m.HandleFunc("GET /api/spaces", s.authed(s.listSpaces))
	m.HandleFunc("POST /api/spaces", s.authed(s.createSpace))
	m.HandleFunc("GET /api/spaces/{id}", s.authed(s.getSpace))
	m.HandleFunc("PATCH /api/spaces/{id}", s.authed(s.patchSpace))
	m.HandleFunc("DELETE /api/spaces/{id}", s.authed(s.deleteSpace))
	m.HandleFunc("PUT /api/spaces/{id}/members", s.authed(s.putSpaceMember))
	m.HandleFunc("DELETE /api/spaces/{id}/members/{type}/{principal}", s.authed(s.removeSpaceMember))
	m.HandleFunc("GET /api/spaces/{id}/webhook", s.authed(s.spaceWebhook))
	m.HandleFunc("PUT /api/spaces/{id}/webhook", s.authed(s.saveSpaceWebhook))
	m.HandleFunc("POST /api/spaces/{id}/webhook/test", s.authed(s.testSpaceWebhook))
	m.HandleFunc("GET /api/tags", s.authed(s.tags))
	m.HandleFunc("GET /api/users/search", s.authed(s.searchUsers))
	m.HandleFunc("GET /api/groups", s.authed(s.groups))
	m.HandleFunc("GET /api/skill.zip", s.skillZip)

	// Admin
	m.HandleFunc("GET /api/admin/users", s.admin(s.adminUsers))
	m.HandleFunc("POST /api/admin/users", s.admin(s.adminCreateUser))
	m.HandleFunc("PATCH /api/admin/users/{id}", s.admin(s.adminUpdateUser))
	m.HandleFunc("DELETE /api/admin/users/{id}", s.admin(s.adminDeleteUser))
	m.HandleFunc("GET /api/admin/audit", s.admin(s.adminAudit))
	m.HandleFunc("GET /api/admin/settings", s.admin(s.adminSettings))
	m.HandleFunc("PUT /api/admin/settings", s.admin(s.adminSaveSettings))
	m.HandleFunc("GET /api/admin/stats", s.admin(s.adminStats))

	// OAuth 2.1 for MCP clients
	m.HandleFunc("GET /.well-known/oauth-protected-resource", s.protectedResourceMetadata)
	m.HandleFunc("GET /.well-known/oauth-protected-resource/{rest...}", s.protectedResourceMetadata)
	m.HandleFunc("GET /.well-known/oauth-authorization-server", s.authServerMetadata)
	m.HandleFunc("GET /.well-known/oauth-authorization-server/{rest...}", s.authServerMetadata)
	m.HandleFunc("POST /oauth/register", s.oauthRegister)
	m.HandleFunc("GET /oauth/authorize", s.oauthAuthorize)
	m.HandleFunc("POST /oauth/token", s.oauthToken)
	m.HandleFunc("POST /oauth/revoke", s.oauthRevoke)
	m.HandleFunc("GET /api/oauth/authorize", s.authed(s.oauthConsentInfo))
	m.HandleFunc("POST /api/oauth/authorize", s.authed(s.oauthConsent))

	// MCP
	for _, method := range []string{"GET", "POST", "DELETE", "OPTIONS"} {
		m.HandleFunc(method+" /mcp", s.serveMCP)
	}

	m.HandleFunc("GET /embed/{id}", s.embed)
	m.HandleFunc("GET /og/{file}", s.ogImage)
	m.HandleFunc("GET /oembed", s.oembed)
	for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
		m.HandleFunc(method+" /api/", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "not_found", "message": "no such endpoint"}})
		})
	}
	m.HandleFunc("GET /", s.serveSPA)
}

func (s *Server) instance(w http.ResponseWriter, r *http.Request) error {
	st := s.svc.Settings(r.Context())
	count, _ := s.store.CountUsers(r.Context())
	out := map[string]any{
		"name":           st.InstanceName,
		"version":        s.cfg.Version,
		"revision":       s.cfg.Revision,
		"public_url":     s.cfg.PublicURL.String(),
		"content_url":    s.cfg.ContentURL.String(),
		"mcp_url":        s.cfg.PublicURL.String() + "/mcp",
		"accent_color":   st.AccentColor,
		"logo_url":       st.LogoURL,
		"password_login": s.cfg.PasswordLogin,
		"signup":         s.cfg.PasswordLogin && !s.cfg.Demo.Enabled && (st.Signup || count == 0),
		"setup_required": count == 0,
		"oidc": map[string]any{
			"enabled":       s.oidc != nil,
			"name":          s.cfg.OIDC.Name,
			"auto_redirect": s.cfg.OIDC.AutoRedirect,
		},
		"ai_enabled":    s.ai != nil,
		"allow_public":  st.AllowPublic,
		"email_enabled": s.svc.Mail != nil,
	}
	if d := s.cfg.Demo; d.Enabled {
		out["demo"] = map[string]any{"email": d.Email, "password": d.Password, "notice": d.Notice}
	}
	writeJSON(w, 200, out)
	return nil
}

var inlineScript = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// inlineScriptHashes allows the index's inline scripts (theme bootstrap) by hash.
func inlineScriptHashes(index []byte) string {
	var b strings.Builder
	for _, m := range inlineScript.FindAllSubmatch(index, -1) {
		sum := sha256.Sum256(m[1])
		b.WriteString(" 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'")
	}
	return b.String()
}

// serveSPA serves the built web app with an index.html fallback for client routes.
func (s *Server) serveSPA(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if p != "" && p != "index.html" {
		if f, err := fs.Stat(s.spa, p); err == nil && !f.IsDir() {
			if strings.HasPrefix(p, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeFileFS(w, r, s.spa, p)
			return
		}
		if path.Ext(p) != "" && !strings.HasPrefix(p, "a/") {
			http.NotFound(w, r)
			return
		}
	}
	index, err := fs.ReadFile(s.spa, "index.html")
	if err != nil {
		http.Error(w, "web app not built: run `make web`", http.StatusServiceUnavailable)
		return
	}
	if id, ok := artifactRoute(p); ok {
		index = s.withPreview(r, index, id)
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	h.Set("X-Frame-Options", "DENY")
	frames := "'self'"
	if s.cfg.SplitOrigins() {
		frames += " " + s.cfg.ContentOrigin()
	}
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'"+inlineScriptHashes(index)+"; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https:; "+
		"font-src 'self' data:; connect-src 'self'; frame-src "+frames+"; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(index))
}
