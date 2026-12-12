// Package server exposes Vitrine over HTTP: JSON API, auth flows, OAuth for MCP
// clients, the sandboxed content origin and the embedded web app.
package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/qjoly/vitrine/internal/ai"
	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/auth"
	"github.com/qjoly/vitrine/internal/config"
	"github.com/qjoly/vitrine/internal/mcp"
	"github.com/qjoly/vitrine/internal/render"
	"github.com/qjoly/vitrine/internal/room"
	"github.com/qjoly/vitrine/internal/store"
)

const sessionCookie = "vitrine_session"

type Server struct {
	cfg        *config.Config
	svc        *app.Service
	store      *store.Store
	oidc       *auth.OIDC
	ai         ai.Client
	aiLimit    *ai.Limiter
	loginLimit *ai.Limiter
	failLimit  *ai.Limiter // failed passwords per account
	render     *render.Renderer
	rooms      *room.Hub
	mcp        *mcp.Server
	log        *slog.Logger
	spa        fs.FS
	kit        fs.FS
	skill      fs.FS

	digestLimit *ai.Limiter // digests sent on request, per user
}

type Options struct {
	Service *app.Service
	AI      ai.Client
	SPA     fs.FS // built web app (dist)
	Kit     fs.FS // kit assets
	Skill   fs.FS // agent skill folder
}

func New(o Options) *Server {
	svc := o.Service
	s := &Server{
		cfg: svc.Cfg, svc: svc, store: svc.Store, ai: o.AI, log: svc.Log,
		aiLimit:    ai.NewLimiter(max(svc.Cfg.AI.RateLimit, 1), time.Minute),
		loginLimit: ai.NewLimiter(10, 5*time.Minute),
		// Above what one IP may send, so a single client cannot lock an account out.
		failLimit: ai.NewLimiter(50, 15*time.Minute),
		rooms:     room.New(),
		render:    render.New(svc.Cfg.ESMCDN, svc.Cfg.ReactVersion, "/_kit/runtime.js?v="+svc.Cfg.Version),
		spa:       o.SPA, kit: o.Kit, skill: o.Skill,
	}
	if svc.Cfg.OIDC.Enabled() {
		s.oidc = auth.NewOIDC(svc.Cfg.OIDC, svc.Cfg.PublicURL.String())
	}
	s.digestLimit = ai.NewLimiter(5, time.Hour)
	s.mcp = mcp.New(svc, svc.Cfg.Version)
	return s
}

// Handler routes requests to the app or the content origin by Host.
func (s *Server) Handler() http.Handler {
	appMux := http.NewServeMux()
	s.routes(appMux)
	if !s.cfg.SplitOrigins() {
		s.contentRoutes(appMux)
		return s.middleware(appMux)
	}
	contentMux := http.NewServeMux()
	s.contentRoutes(contentMux)
	contentMux.HandleFunc("GET /healthz", s.healthz)
	contentHost := s.cfg.ContentURL.Host
	appH, contentH := s.middleware(appMux), s.middleware(contentMux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host == contentHost {
			contentH.ServeHTTP(w, r)
			return
		}
		appH.ServeHTTP(w, r)
	})
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		defer func() {
			if rec := recover(); rec != nil {
				s.log.Error("panic", "err", rec, "path", r.URL.Path)
				if !sw.wrote {
					writeErr(sw, &app.Error{Status: 500, Code: "internal", Message: "internal error"})
				}
			}
			if r.URL.Path != "/healthz" && !strings.HasPrefix(r.URL.Path, "/assets/") {
				s.log.Debug("http", "method", r.Method, "path", redactPath(r.URL.Path), "status", sw.status, "dur", time.Since(start).Round(time.Millisecond))
			}
		}()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if s.cfg.SecureCookies() {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(sw, r)
	})
}

// redactPath hides view tokens from logs.
func redactPath(p string) string {
	if strings.HasPrefix(p, "/c/") {
		if i := strings.Index(p[3:], "/"); i > 0 {
			return "/c/…" + p[3+i:]
		}
	}
	return p
}

type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (w *statusWriter) WriteHeader(code int) {
	if !w.wrote {
		w.status, w.wrote = code, true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	w.wrote = true
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.store.DB.PingContext(ctx); err != nil {
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	_, _ = io.WriteString(w, "ok")
}

// JSON helpers

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	e := app.AsError(err)
	body := map[string]any{"code": e.Code, "message": e.Message}
	for k, v := range e.Extra {
		body[k] = v
	}
	writeJSON(w, e.Status, map[string]any{"error": body})
}

func readJSON(r *http.Request, v any, limit int64) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, limit))
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return app.BadRequest("request body is empty")
		}
		return app.BadRequest("invalid JSON: %s", err.Error())
	}
	return nil
}

type handler func(w http.ResponseWriter, r *http.Request) error

// api wraps a handler with actor resolution, CSRF protection and error rendering.
func (s *Server) api(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, err := s.resolveActor(r, "pat")
		if err != nil {
			writeErr(w, err)
			return
		}
		// Signed out too: a cross-site login would plant the attacker's session.
		if actor.Via == "web" && !safeMethod(r.Method) && !s.sameOrigin(r) {
			writeErr(w, app.Forbidden("cross-site request rejected"))
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
		if err := h(w, r); err != nil {
			if e := app.AsError(err); e.Status >= 500 {
				s.log.Error("api", "path", r.URL.Path, "err", err)
			}
			writeErr(w, err)
		}
	}
}

// authed is api() that also requires a signed-in user.
func (s *Server) authed(h handler) http.HandlerFunc {
	return s.api(func(w http.ResponseWriter, r *http.Request) error {
		if actorOf(r).User == nil {
			return app.Unauthorized()
		}
		return h(w, r)
	})
}

func (s *Server) admin(h handler) http.HandlerFunc {
	return s.authed(func(w http.ResponseWriter, r *http.Request) error {
		if !actorOf(r).User.IsAdmin() {
			return app.Forbidden("admins only")
		}
		return h(w, r)
	})
}

type actorKey struct{}

func actorOf(r *http.Request) *app.Actor {
	if a, ok := r.Context().Value(actorKey{}).(*app.Actor); ok {
		return a
	}
	return &app.Actor{}
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

func (s *Server) sameOrigin(r *http.Request) bool {
	if o := r.Header.Get("Origin"); o != "" {
		return o == s.cfg.PublicOrigin()
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
		return true
	}
	return false
}

// resolveActor authenticates with a bearer token of the given kinds or the session cookie.
func (s *Server) resolveActor(r *http.Request, kinds ...string) (*app.Actor, error) {
	actor := &app.Actor{Via: "web", IP: clientIP(r)}
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		secret := strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
		t, u, err := s.store.TokenBySecret(r.Context(), secret, kinds...)
		if err != nil {
			return nil, &app.Error{Status: 401, Code: "unauthorized", Message: "invalid or expired token"}
		}
		actor.User, actor.Via = u, "api"
		actor.Client = r.Header.Get("X-Vitrine-Client")
		if t.Kind == "access" {
			if c, err := s.store.OAuthClient(r.Context(), t.ClientID); err == nil {
				actor.Client = c.Name
			}
		}
		return actor, nil
	}
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		if u, err := s.store.SessionUser(r.Context(), c.Value); err == nil {
			actor.User = u
		}
	}
	return actor, nil
}

// clientIP trusts forwarding headers only from a private-network peer (the reverse proxy),
// and takes the nearest hop it did not add itself: clients control the leftmost entries.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if !internalIP(host) {
		return host
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		nearest := ""
		hops := strings.Split(xff, ",")
		for i := len(hops) - 1; i >= 0; i-- {
			ip := strings.TrimSpace(hops[i])
			if net.ParseIP(ip) == nil {
				break
			}
			if !internalIP(ip) {
				return ip
			}
			if nearest == "" {
				nearest = ip
			}
		}
		if nearest != "" {
			return nearest
		}
	}
	if ip := strings.TrimSpace(r.Header.Get("X-Real-Ip")); net.ParseIP(ip) != nil {
		return ip
	}
	return host
}

func internalIP(s string) bool {
	ip := net.ParseIP(s)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

// Signed cookies carry short-lived state (OIDC flow).

func (s *Server) seal(v any) string { return s.sealAs("cookie:", v) }

func (s *Server) unseal(raw string, v any) bool { return s.unsealAs("cookie:", raw, v) }

// sealAs signs v under a purpose prefix, so a value sealed for one use is refused by another.
func (s *Server) sealAs(purpose string, v any) string {
	b, _ := json.Marshal(v)
	mac := hmac.New(sha256.New, s.svc.Secret)
	mac.Write([]byte(purpose))
	mac.Write(b)
	enc := base64.RawURLEncoding
	return enc.EncodeToString(b) + "." + enc.EncodeToString(mac.Sum(nil))
}

func (s *Server) unsealAs(purpose, raw string, v any) bool {
	body, sig, ok := strings.Cut(raw, ".")
	if !ok {
		return false
	}
	enc := base64.RawURLEncoding
	b, err := enc.DecodeString(body)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, s.svc.Secret)
	mac.Write([]byte(purpose))
	mac.Write(b)
	if !hmac.Equal([]byte(sig), []byte(enc.EncodeToString(mac.Sum(nil)))) {
		return false
	}
	return json.Unmarshal(b, v) == nil
}

func (s *Server) setCookie(w http.ResponseWriter, name, value string, maxAge time.Duration) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: s.cfg.SecureCookies(),
		SameSite: http.SameSiteLaxMode, MaxAge: int(maxAge.Seconds())})
}

func (s *Server) clearCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/", HttpOnly: true, Secure: s.cfg.SecureCookies(),
		SameSite: http.SameSiteLaxMode, MaxAge: -1})
}
