package server

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"net/http"
	"net/mail"
	"strconv"
	"strings"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/auth"
	"github.com/qjoly/vitrine/internal/store"
)

func (s *Server) adminUsers(w http.ResponseWriter, r *http.Request) error {
	users, err := s.store.ListUsers(r.Context(), r.URL.Query().Get("q"), 500)
	if err != nil {
		return err
	}
	counts, err := s.store.ArtifactCounts(r.Context())
	if err != nil {
		return err
	}
	out := make([]app.UserDTO, 0, len(users))
	for _, u := range users {
		v := app.UserView(u)
		n := counts[u.ID]
		v.ArtifactCount = &n
		out = append(out, v)
	}
	writeJSON(w, 200, out)
	return nil
}

func (s *Server) adminCreateUser(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Email, Name, Password, Role string }
	if err := readJSON(r, &in, 64<<10); err != nil {
		return err
	}
	if _, err := mail.ParseAddress(in.Email); err != nil {
		return app.BadRequest("invalid email address")
	}
	if in.Role == "" {
		in.Role = "member"
	}
	if !validRole(in.Role) {
		return app.BadRequest("role must be member, guest or admin")
	}
	u := &store.User{Email: in.Email, Name: strings.TrimSpace(in.Name), Role: in.Role}
	if in.Password != "" {
		if err := auth.ValidatePassword(in.Password); err != nil {
			return app.BadRequest("%s", err.Error())
		}
		h, err := auth.HashPassword(in.Password)
		if err != nil {
			return err
		}
		u.PasswordHash = h
	}
	if err := s.store.CreateUser(r.Context(), u); err != nil {
		if err == store.ErrExists {
			return &app.Error{Status: 409, Code: "conflict", Message: "a user with this email already exists"}
		}
		return err
	}
	s.svc.Audit(r.Context(), actorOf(r), "user.create", "user", u.ID, u.Email, map[string]any{"role": u.Role})
	writeJSON(w, 201, app.UserView(u))
	return nil
}

func (s *Server) adminUpdateUser(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name     *string   `json:"name"`
		Role     *string   `json:"role"`
		Disabled *bool     `json:"disabled"`
		Groups   *[]string `json:"groups"`
		Password *string   `json:"password"`
	}
	if err := readJSON(r, &in, 64<<10); err != nil {
		return err
	}
	u, err := s.store.User(r.Context(), r.PathValue("id"))
	if err != nil || u.System {
		return app.NotFound("user")
	}
	if s.svc.IsDemoAccount(u) {
		return app.DemoLocked()
	}
	me := actorOf(r).User
	details := map[string]any{}
	if in.Name != nil {
		u.Name = strings.TrimSpace(*in.Name)
	}
	if in.Role != nil {
		if !validRole(*in.Role) {
			return app.BadRequest("role must be member, guest or admin")
		}
		if u.ID == me.ID && *in.Role != "admin" {
			return app.BadRequest("you cannot remove your own admin role")
		}
		details["role"] = *in.Role
		u.Role = *in.Role
	}
	if in.Disabled != nil {
		if u.ID == me.ID && *in.Disabled {
			return app.BadRequest("you cannot disable yourself")
		}
		details["disabled"] = *in.Disabled
		u.Disabled = *in.Disabled
		if u.Disabled {
			_ = s.store.DeleteUserSessions(r.Context(), u.ID)
		}
	}
	if in.Groups != nil {
		u.Groups = *in.Groups
		details["groups"] = u.Groups
	}
	if in.Password != nil && *in.Password != "" {
		if err := auth.ValidatePassword(*in.Password); err != nil {
			return app.BadRequest("%s", err.Error())
		}
		h, err := auth.HashPassword(*in.Password)
		if err != nil {
			return err
		}
		u.PasswordHash = h
		details["password"] = "reset"
		_ = s.store.DeleteUserSessions(r.Context(), u.ID)
	}
	if err := s.store.UpdateUser(r.Context(), u); err != nil {
		return err
	}
	s.svc.Audit(r.Context(), actorOf(r), "user.update", "user", u.ID, u.Email, details)
	writeJSON(w, 200, app.UserView(u))
	return nil
}

func (s *Server) adminDeleteUser(w http.ResponseWriter, r *http.Request) error {
	u, err := s.store.User(r.Context(), r.PathValue("id"))
	if err != nil || u.System {
		return app.NotFound("user")
	}
	if s.svc.IsDemoAccount(u) {
		return app.DemoLocked()
	}
	me := actorOf(r).User
	if u.ID == me.ID {
		return app.BadRequest("you cannot delete yourself")
	}
	// Their artifacts are handed over to the admin who deletes the account.
	if err := s.store.DeleteUser(r.Context(), u.ID, me.ID); err != nil {
		return err
	}
	s.svc.Audit(r.Context(), actorOf(r), "user.delete", "user", u.ID, u.Email, nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) adminAudit(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	before, _ := strconv.ParseInt(q.Get("cursor"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	entries, err := s.store.AuditLog(r.Context(), store.AuditQuery{Before: before, Action: q.Get("action"), Actor: q.Get("actor"), Limit: limit})
	if err != nil {
		return err
	}
	var ids []string
	for _, e := range entries {
		ids = append(ids, e.ActorID)
	}
	users, err := s.store.UsersByIDs(r.Context(), ids)
	if err != nil {
		return err
	}
	items := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		var actor any
		if u := users[e.ActorID]; u != nil {
			actor = app.Ref(u)
		}
		details := e.Details
		if details == nil {
			details = map[string]any{}
		}
		items = append(items, map[string]any{"id": e.ID, "at": app.TS(e.At), "actor": actor,
			"action": e.Action, "target_type": e.TargetType, "target_id": e.TargetID, "target_label": e.TargetLabel, "ip": e.IP, "details": details})
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var next any
	if len(entries) == limit {
		next = strconv.FormatInt(entries[len(entries)-1].ID, 10)
	}
	writeJSON(w, 200, map[string]any{"items": items, "next_cursor": next})
	return nil
}

func (s *Server) adminSettings(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, 200, s.svc.Settings(r.Context()))
	return nil
}

func (s *Server) adminSaveSettings(w http.ResponseWriter, r *http.Request) error {
	var in app.Settings
	if err := readJSON(r, &in, 64<<10); err != nil {
		return err
	}
	st, err := s.svc.SaveSettings(r.Context(), actorOf(r), in)
	if err != nil {
		return err
	}
	writeJSON(w, 200, st)
	return nil
}

func (s *Server) adminStats(w http.ResponseWriter, r *http.Request) error {
	st, err := s.store.Stats(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"users": st.Users, "artifacts": st.Artifacts, "versions": st.Versions,
		"comments": st.Comments, "storage_bytes": st.StorageBytes})
	return nil
}

// skillZip serves the agent skill with this instance's URLs filled in.
func (s *Server) skillZip(w http.ResponseWriter, r *http.Request) {
	repl := strings.NewReplacer("{{PUBLIC_URL}}", s.cfg.PublicURL.String(), "{{MCP_URL}}", s.cfg.PublicURL.String()+"/mcp",
		"{{CONTENT_URL}}", s.cfg.ContentURL.String())
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	err := fs.WalkDir(s.skill, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			return err
		}
		b, err := fs.ReadFile(s.skill, p)
		if err != nil {
			return err
		}
		if strings.HasSuffix(p, ".md") {
			b = []byte(repl.Replace(string(b)))
		}
		f, err := zw.Create("vitrine/" + p)
		if err != nil {
			return err
		}
		_, err = f.Write(b)
		return err
	})
	if err == nil {
		err = zw.Close()
	}
	if err != nil {
		http.Error(w, "skill unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="vitrine-skill.zip"`)
	_, _ = w.Write(buf.Bytes())
}

func validRole(r string) bool { return r == "member" || r == "guest" || r == "admin" }
