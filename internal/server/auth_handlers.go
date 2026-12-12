package server

import (
	"context"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/auth"
	"github.com/qjoly/vitrine/internal/store"
)

// dummyHash keeps failed logins as slow as real ones.
var dummyHash, _ = auth.HashPassword("vitrine-timing-equaliser")

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, u *store.User) error {
	secret := store.RandomToken("")
	if err := s.store.CreateSession(r.Context(), secret, u.ID, s.cfg.SessionTTL.Milliseconds(), r.UserAgent(), clientIP(r)); err != nil {
		return err
	}
	u.LastLoginAt = store.Now()
	if err := s.store.UpdateUser(r.Context(), u); err != nil {
		return err
	}
	s.setCookie(w, sessionCookie, secret, s.cfg.SessionTTL)
	return nil
}

// maxEmail is the longest valid address (RFC 5321).
const maxEmail = 254

func (s *Server) login(w http.ResponseWriter, r *http.Request) error {
	if !s.cfg.PasswordLogin {
		return app.Forbidden("password sign-in is disabled; use single sign-on")
	}
	var in struct{ Email, Password string }
	if err := readJSON(r, &in, 64<<10); err != nil {
		return err
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if len(email) > maxEmail {
		return app.BadRequest("invalid email address")
	}
	// The demo password is public: counting its failures would only let one visitor lock the others out.
	shared := s.cfg.Demo.Enabled && email == s.cfg.Demo.Email
	if !s.loginLimit.Allow(clientIP(r)) || (!shared && s.failLimit.Exceeded(email)) {
		return &app.Error{Status: 429, Code: "rate_limited", Message: "too many attempts, try again in a few minutes"}
	}
	actor := &app.Actor{IP: clientIP(r)}
	u, err := s.store.UserByEmail(r.Context(), email)
	if err != nil || u.PasswordHash == "" || u.System {
		auth.CheckPassword(dummyHash, in.Password)
		s.failLimit.Allow(email)
		s.svc.Audit(r.Context(), actor, "auth.login_failed", "user", "", email, nil)
		return &app.Error{Status: 401, Code: "unauthorized", Message: "wrong email or password"}
	}
	if !auth.CheckPassword(u.PasswordHash, in.Password) {
		actor.User = u
		if !shared {
			s.failLimit.Allow(email)
		}
		s.svc.Audit(r.Context(), actor, "auth.login_failed", "user", u.ID, email, nil)
		return &app.Error{Status: 401, Code: "unauthorized", Message: "wrong email or password"}
	}
	if u.Disabled {
		return app.Forbidden("this account is disabled")
	}
	if err := s.startSession(w, r, u); err != nil {
		return err
	}
	actor.User = u
	s.svc.Audit(r.Context(), actor, "auth.login", "user", u.ID, u.Email, map[string]any{"method": "password"})
	writeJSON(w, 200, app.UserView(u))
	return nil
}

func (s *Server) signup(w http.ResponseWriter, r *http.Request) error {
	count, err := s.store.CountUsers(r.Context())
	if err != nil {
		return err
	}
	if !s.cfg.PasswordLogin || s.cfg.Demo.Enabled || (!s.svc.Settings(r.Context()).Signup && count > 0) {
		return app.Forbidden("sign-up is disabled; ask an administrator for an account")
	}
	var in struct{ Email, Name, Password string }
	if err := readJSON(r, &in, 64<<10); err != nil {
		return err
	}
	if !s.loginLimit.Allow(clientIP(r)) {
		return &app.Error{Status: 429, Code: "rate_limited", Message: "too many attempts"}
	}
	if _, err := mail.ParseAddress(in.Email); err != nil || len(in.Email) > maxEmail {
		return app.BadRequest("invalid email address")
	}
	if err := auth.ValidatePassword(in.Password); err != nil {
		return app.BadRequest("%s", err.Error())
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return err
	}
	u := &store.User{Email: in.Email, Name: strings.TrimSpace(in.Name), PasswordHash: hash, Role: s.svc.Settings(r.Context()).DefaultRole}
	if count == 0 {
		u.Role = "admin"
	}
	if err := s.store.CreateUser(r.Context(), u); err != nil {
		if err == store.ErrExists {
			return &app.Error{Status: 409, Code: "conflict", Message: "an account with this email already exists"}
		}
		return err
	}
	if err := s.startSession(w, r, u); err != nil {
		return err
	}
	s.svc.Audit(r.Context(), &app.Actor{User: u, IP: clientIP(r)}, "user.signup", "user", u.ID, u.Email, map[string]any{"role": u.Role})
	writeJSON(w, 201, app.UserView(u))
	return nil
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_ = s.store.DeleteSession(r.Context(), c.Value)
	}
	if a := actorOf(r); a.User != nil {
		s.svc.Audit(r.Context(), a, "auth.logout", "user", a.User.ID, a.User.Email, nil)
	}
	s.clearCookie(w, sessionCookie)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, 200, app.UserView(actorOf(r).User))
	return nil
}

func (s *Server) updateMe(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name      *string `json:"name"`
		AvatarURL *string `json:"avatar_url"`
	}
	if err := readJSON(r, &in, 64<<10); err != nil {
		return err
	}
	u := actorOf(r).User
	if s.svc.IsDemoAccount(u) {
		return app.DemoLocked()
	}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || len(n) > 100 {
			return app.BadRequest("name must be 1-100 characters")
		}
		u.Name = n
	}
	if in.AvatarURL != nil {
		a := strings.TrimSpace(*in.AvatarURL)
		if a != "" && !strings.HasPrefix(a, "https://") && !strings.HasPrefix(a, "data:image/") {
			return app.BadRequest("avatar_url must be an https URL")
		}
		if len(a) > 200<<10 {
			return app.BadRequest("avatar is too large")
		}
		u.AvatarURL = a
	}
	if err := s.store.UpdateUser(r.Context(), u); err != nil {
		return err
	}
	writeJSON(w, 200, app.UserView(u))
	return nil
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if err := readJSON(r, &in, 64<<10); err != nil {
		return err
	}
	u := actorOf(r).User
	if s.svc.IsDemoAccount(u) {
		return app.DemoLocked()
	}
	if u.PasswordHash == "" {
		return app.BadRequest("this account signs in with single sign-on")
	}
	if !s.loginLimit.Allow("password:" + u.ID) {
		return &app.Error{Status: 429, Code: "rate_limited", Message: "too many attempts, try again in a few minutes"}
	}
	if !auth.CheckPassword(u.PasswordHash, in.Current) {
		return &app.Error{Status: 401, Code: "unauthorized", Message: "current password is wrong"}
	}
	if err := auth.ValidatePassword(in.New); err != nil {
		return app.BadRequest("%s", err.Error())
	}
	hash, err := auth.HashPassword(in.New)
	if err != nil {
		return err
	}
	u.PasswordHash = hash
	if err := s.store.UpdateUser(r.Context(), u); err != nil {
		return err
	}
	// Sign out every other browser; this one gets a fresh session.
	if err := s.store.DeleteUserSessions(r.Context(), u.ID); err != nil {
		return err
	}
	if actorOf(r).Via == "web" {
		if err := s.startSession(w, r, u); err != nil {
			return err
		}
	}
	s.svc.Audit(r.Context(), actorOf(r), "user.password", "user", u.ID, u.Email, nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Personal access tokens

func (s *Server) listTokens(w http.ResponseWriter, r *http.Request) error {
	u := actorOf(r).User
	tokens, err := s.store.ListTokens(r.Context(), u.ID)
	if err != nil {
		return err
	}
	out := make([]app.TokenDTO, 0, len(tokens))
	for _, t := range tokens {
		name := ""
		if t.ClientID != "" {
			if c, err := s.store.OAuthClient(r.Context(), t.ClientID); err == nil {
				name = c.Name
			}
		}
		out = append(out, app.TokenView(t, name))
	}
	writeJSON(w, 200, out)
	return nil
}

func (s *Server) createToken(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name          string `json:"name"`
		ExpiresInDays int    `json:"expires_in_days"`
	}
	if err := readJSON(r, &in, 64<<10); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 80 {
		return app.BadRequest("name must be 1-80 characters")
	}
	t, secret, err := s.issuePAT(r.Context(), actorOf(r).User.ID, in.Name, in.ExpiresInDays)
	if err != nil {
		return err
	}
	s.svc.Audit(r.Context(), actorOf(r), "token.create", "token", t.ID, t.Name, nil)
	writeJSON(w, 201, map[string]any{"token": app.TokenView(t, ""), "secret": secret})
	return nil
}

func (s *Server) issuePAT(ctx context.Context, userID, name string, days int) (*store.Token, string, error) {
	secret := store.RandomToken("vt_")
	t := &store.Token{UserID: userID, Name: name, Kind: "pat", Prefix: secret[:9]}
	if days > 0 {
		t.ExpiresAt = time.Now().AddDate(0, 0, days).UnixMilli()
	}
	return t, secret, s.store.CreateToken(ctx, t, secret)
}

func (s *Server) deleteToken(w http.ResponseWriter, r *http.Request) error {
	if err := s.store.DeleteToken(r.Context(), actorOf(r).User.ID, r.PathValue("id")); err != nil {
		return app.NotFound("token")
	}
	s.svc.Audit(r.Context(), actorOf(r), "token.revoke", "token", r.PathValue("id"), "", nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// OIDC

type oidcState struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	Next     string `json:"x"`
	Exp      int64  `json:"e"`
}

// safeNext keeps same-site paths only; browsers drop tabs and newlines, so "/\t/evil" would leave the site.
func safeNext(next string) string {
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") ||
		strings.IndexFunc(next, func(r rune) bool { return r < 0x20 || r == 0x7f || r == '\\' }) >= 0 {
		return "/"
	}
	return next
}

func (s *Server) loginError(w http.ResponseWriter, r *http.Request, msg string) {
	http.Redirect(w, r, "/login?local=1&error="+url.QueryEscape(msg), http.StatusFound)
}

func (s *Server) oidcLogin(w http.ResponseWriter, r *http.Request) {
	if s.oidc == nil {
		http.NotFound(w, r)
		return
	}
	st := oidcState{State: store.NewID(24), Nonce: store.NewID(24), Verifier: store.NewID(64),
		Next: safeNext(r.URL.Query().Get("next")), Exp: time.Now().Add(10 * time.Minute).Unix()}
	u, err := s.oidc.AuthURL(r.Context(), st.State, st.Nonce, st.Verifier)
	if err != nil {
		s.log.Error("oidc", "err", err)
		s.loginError(w, r, "The identity provider is unreachable.")
		return
	}
	s.setCookie(w, "vitrine_oidc", s.seal(st), 10*time.Minute)
	http.Redirect(w, r, u, http.StatusFound)
}

func (s *Server) oidcCallback(w http.ResponseWriter, r *http.Request) {
	if s.oidc == nil {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		s.loginError(w, r, "Sign-in was cancelled ("+e+").")
		return
	}
	var st oidcState
	c, err := r.Cookie("vitrine_oidc")
	if err != nil || !s.unseal(c.Value, &st) || st.Exp < time.Now().Unix() || st.State != q.Get("state") {
		s.loginError(w, r, "Your sign-in session expired, please try again.")
		return
	}
	s.clearCookie(w, "vitrine_oidc")
	id, err := s.oidc.Exchange(r.Context(), q.Get("code"), st.Nonce, st.Verifier)
	if err != nil {
		s.log.Error("oidc exchange", "err", err)
		s.loginError(w, r, "Sign-in failed. Ask an administrator to check the logs.")
		return
	}
	if len(s.cfg.OIDC.AllowedGroups) > 0 && !auth.Intersects(id.Groups, s.cfg.OIDC.AllowedGroups) {
		s.svc.Audit(r.Context(), &app.Actor{IP: clientIP(r)}, "auth.login_denied", "user", "", id.Email, map[string]any{"groups": id.Groups})
		s.loginError(w, r, "Your account is not allowed to use this instance.")
		return
	}
	u, err := s.upsertOIDCUser(r.Context(), id)
	if err != nil {
		s.loginError(w, r, err.Error())
		return
	}
	if u.Disabled {
		s.loginError(w, r, "This account is disabled.")
		return
	}
	if err := s.startSession(w, r, u); err != nil {
		s.loginError(w, r, "Could not start a session.")
		return
	}
	s.svc.Audit(r.Context(), &app.Actor{User: u, IP: clientIP(r)}, "auth.login", "user", u.ID, u.Email, map[string]any{"method": "oidc"})
	http.Redirect(w, r, st.Next, http.StatusFound)
}

func (s *Server) upsertOIDCUser(ctx context.Context, id *auth.Identity) (*store.User, error) {
	// Linking would drop the shared demo password.
	if s.cfg.Demo.Enabled && strings.EqualFold(id.Email, s.cfg.Demo.Email) {
		return nil, errString("This email belongs to the shared demo account.")
	}
	u, err := s.store.UserByOIDC(ctx, id.Issuer, id.Subject)
	created, revoke := false, false
	if err == store.ErrNotFound {
		if !id.EmailVerified {
			return nil, errString("Your email address is not verified by the identity provider.")
		}
		u, err = s.store.UserByEmail(ctx, id.Email)
		switch err {
		case nil:
			// A link to another issuer moves by verified email, so changing IdPs keeps accounts.
			if u.OIDCSubject != "" && u.OIDCIssuer == id.Issuer {
				return nil, errString("This email is already linked to another identity.")
			}
			// Sign-up does not verify emails: whoever registered this address must not keep access.
			revoke = u.PasswordHash != ""
			u.OIDCIssuer, u.OIDCSubject, u.PasswordHash = id.Issuer, id.Subject, ""
		case store.ErrNotFound:
			u = &store.User{Email: id.Email, OIDCIssuer: id.Issuer, OIDCSubject: id.Subject, Role: s.svc.Settings(ctx).DefaultRole}
			created = true
		default:
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if id.Name != "" {
		u.Name = id.Name
	}
	if id.Picture != "" {
		u.AvatarURL = id.Picture
	}
	u.Groups = id.Groups
	if id.EmailVerified {
		if other, err := s.store.UserByEmail(ctx, id.Email); err == store.ErrNotFound || (err == nil && other.ID == u.ID) {
			u.Email = id.Email
		}
	}
	if len(s.cfg.OIDC.AdminGroups) > 0 {
		// Admin groups grant and revoke admin; a guest stays a guest otherwise.
		if auth.Intersects(id.Groups, s.cfg.OIDC.AdminGroups) {
			u.Role = "admin"
		} else if u.Role == "admin" || u.Role == "" {
			u.Role = "member"
		}
	} else if admins, _ := s.store.CountAdmins(ctx); admins == 0 {
		u.Role = "admin" // first user of a fresh instance
	}
	if created {
		if err := s.store.CreateUser(ctx, u); err != nil {
			return nil, err
		}
		s.svc.Audit(ctx, &app.Actor{User: u}, "user.create", "user", u.ID, u.Email, map[string]any{"method": "oidc"})
		return u, nil
	}
	if err := s.store.UpdateUser(ctx, u); err != nil {
		return nil, err
	}
	if revoke {
		if err := s.store.DeleteUserSessions(ctx, u.ID); err != nil {
			return nil, err
		}
		if err := s.store.DeleteUserTokens(ctx, u.ID); err != nil {
			return nil, err
		}
	}
	return u, nil
}

type errString string

func (e errString) Error() string { return string(e) }
