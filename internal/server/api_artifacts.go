package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/render"
	"github.com/qjoly/vitrine/internal/visual"
)

type fileInput struct {
	Path     string `json:"path"`
	Content  string `json:"content"`
	Encoding string `json:"encoding"`
}

func decodeFiles(in []fileInput) (map[string][]byte, error) {
	out := make(map[string][]byte, len(in))
	for _, f := range in {
		if f.Path == "" {
			return nil, app.BadRequest("every file needs a path")
		}
		switch f.Encoding {
		case "", "utf8", "utf-8", "text":
			out[f.Path] = []byte(f.Content)
		case "base64":
			b, err := base64.StdEncoding.DecodeString(f.Content)
			if err != nil {
				return nil, app.BadRequest("%s: invalid base64", f.Path)
			}
			out[f.Path] = b
		default:
			return nil, app.BadRequest("%s: encoding must be utf8 or base64", f.Path)
		}
	}
	return out, nil
}

func (s *Server) bodyLimit() int64 { return s.cfg.MaxArtifactSize*4/3 + 1<<20 }

func (s *Server) listArtifacts(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	items, next, err := s.svc.List(r.Context(), actorOf(r), app.ListInput{
		Filter: q.Get("filter"), Query: q.Get("q"), Tag: q.Get("tag"), Space: q.Get("space"), Sort: q.Get("sort"), Cursor: q.Get("cursor"), Limit: limit,
	})
	if err != nil {
		return err
	}
	var nextCursor any
	if next != "" {
		nextCursor = next
	}
	writeJSON(w, 200, map[string]any{"items": items, "next_cursor": nextCursor})
	return nil
}

func (s *Server) createArtifact(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Title       string        `json:"title"`
		Description string        `json:"description"`
		Icon        string        `json:"icon"`
		Tags        []string      `json:"tags"`
		Visibility  string        `json:"visibility"`
		Files       []fileInput   `json:"files"`
		Message     string        `json:"message"`
		SpaceID     string        `json:"space_id"`
		DBRules     *[]app.DBRule `json:"db_rules"`
	}
	if err := readJSON(r, &in, s.bodyLimit()); err != nil {
		return err
	}
	files, err := decodeFiles(in.Files)
	if err != nil {
		return err
	}
	a, err := s.svc.Create(r.Context(), actorOf(r), app.CreateInput{Title: in.Title, Description: in.Description, Icon: in.Icon,
		Tags: in.Tags, Visibility: in.Visibility, Files: files, Message: in.Message, Space: in.SpaceID, DBRules: in.DBRules})
	if err != nil {
		return err
	}
	writeJSON(w, 201, a)
	return nil
}

func (s *Server) readUpload(r *http.Request) (string, []byte, error) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		return "", nil, app.BadRequest("expected a multipart form with a `file` field")
	}
	f, h, err := r.FormFile("file")
	if err != nil {
		return "", nil, app.BadRequest("missing `file`")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, s.cfg.MaxArtifactSize+1))
	if err != nil {
		return "", nil, err
	}
	if int64(len(data)) > s.cfg.MaxArtifactSize {
		return "", nil, &app.Error{Status: 413, Code: "too_large", Message: "upload is too large"}
	}
	return h.Filename, data, nil
}

func (s *Server) importArtifact(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxArtifactSize+1<<20)
	name, data, err := s.readUpload(r)
	if err != nil {
		return err
	}
	files, err := s.svc.ParseUpload(name, data)
	if err != nil {
		return err
	}
	title := r.FormValue("title")
	if title == "" {
		if t := app.GuessTitle(files); t != "Untitled" {
			title = t
		} else {
			title = strings.TrimSuffix(name, pathExt(name))
		}
	}
	a, err := s.svc.Create(r.Context(), actorOf(r), app.CreateInput{Title: title, Files: files, Message: "Imported " + name})
	if err != nil {
		return err
	}
	writeJSON(w, 201, a)
	return nil
}

func pathExt(name string) string {
	if i := strings.LastIndex(name, "."); i > 0 {
		return name[i:]
	}
	return ""
}

func (s *Server) importVersion(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxArtifactSize+1<<20)
	name, data, err := s.readUpload(r)
	if err != nil {
		return err
	}
	files, err := s.svc.ParseUpload(name, data)
	if err != nil {
		return err
	}
	a, v, err := s.svc.Publish(r.Context(), actorOf(r), r.PathValue("id"), app.PublishInput{
		BaseVersion: r.FormValue("base_version"), Files: files, Replace: true, Message: "Imported " + name,
	})
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"artifact": a, "version": v})
	return nil
}

func (s *Server) getArtifact(w http.ResponseWriter, r *http.Request) error {
	a, err := s.svc.Get(r.Context(), actorOf(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, 200, a)
	return nil
}

type patchBody struct {
	Title       *string   `json:"title"`
	Description *string   `json:"description"`
	Icon        *string   `json:"icon"`
	Tags        *[]string `json:"tags"`
	Visibility  *string   `json:"visibility"`
	IsTemplate  *bool     `json:"is_template"`
}

func (p patchBody) input() app.PatchInput {
	return app.PatchInput{Title: p.Title, Description: p.Description, Icon: p.Icon, Tags: p.Tags, Visibility: p.Visibility, IsTemplate: p.IsTemplate}
}

func (s *Server) patchArtifact(w http.ResponseWriter, r *http.Request) error {
	var in patchBody
	if err := readJSON(r, &in, 64<<10); err != nil {
		return err
	}
	a, err := s.svc.Update(r.Context(), actorOf(r), r.PathValue("id"), in.input())
	if err != nil {
		return err
	}
	writeJSON(w, 200, a)
	return nil
}

func (s *Server) deleteArtifact(w http.ResponseWriter, r *http.Request) error {
	if err := s.svc.Delete(r.Context(), actorOf(r), r.PathValue("id"), r.URL.Query().Get("purge") == "true"); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) restoreArtifact(w http.ResponseWriter, r *http.Request) error {
	a, err := s.svc.Restore(r.Context(), actorOf(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, 200, a)
	return nil
}

func (s *Server) publishVersion(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		BaseVersion json.RawMessage `json:"base_version"`
		Files       []fileInput     `json:"files"`
		Remove      []string        `json:"remove"`
		Mode        string          `json:"mode"`
		Message     string          `json:"message"`
		Label       string          `json:"label"`
		DBRules     *[]app.DBRule   `json:"db_rules"`
	}
	if err := readJSON(r, &in, s.bodyLimit()); err != nil {
		return err
	}
	files, err := decodeFiles(in.Files)
	if err != nil {
		return err
	}
	if in.Mode != "" && in.Mode != "patch" && in.Mode != "replace" {
		return app.BadRequest("mode must be patch or replace")
	}
	a, v, err := s.svc.Publish(r.Context(), actorOf(r), r.PathValue("id"), app.PublishInput{
		BaseVersion: rawString(in.BaseVersion), Files: files, Remove: in.Remove, Replace: in.Mode == "replace",
		Message: in.Message, Label: in.Label, DBRules: in.DBRules,
	})
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"artifact": a, "version": v})
	return nil
}

// rawString accepts a JSON string or number.
func rawString(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return n.String()
	}
	return ""
}

func (s *Server) editArtifact(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		BaseVersion json.RawMessage `json:"base_version"`
		Path        string          `json:"path"`
		Edits       []app.TextEdit  `json:"edits"`
		Message     string          `json:"message"`
		DBRules     *[]app.DBRule   `json:"db_rules"`
	}
	if err := readJSON(r, &in, s.bodyLimit()); err != nil {
		return err
	}
	a, v, err := s.svc.Edit(r.Context(), actorOf(r), r.PathValue("id"), rawString(in.BaseVersion), in.Path, in.Edits, in.Message, in.DBRules)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"artifact": a, "version": v})
	return nil
}

func (s *Server) visualEdit(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		BaseVersion json.RawMessage `json:"base_version"`
		Ops         []visual.Op     `json:"ops"`
		Message     string          `json:"message"`
	}
	if err := readJSON(r, &in, s.bodyLimit()); err != nil {
		return err
	}
	a, v, err := s.svc.VisualEdit(r.Context(), actorOf(r), r.PathValue("id"), rawString(in.BaseVersion), in.Ops, in.Message)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"artifact": a, "version": v})
	return nil
}

func (s *Server) listVersions(w http.ResponseWriter, r *http.Request) error {
	vs, err := s.svc.Versions(r.Context(), actorOf(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, 200, vs)
	return nil
}

func (s *Server) getVersion(w http.ResponseWriter, r *http.Request) error {
	v, err := s.svc.Version(r.Context(), actorOf(r), r.PathValue("id"), r.PathValue("n"))
	if err != nil {
		return err
	}
	writeJSON(w, 200, v)
	return nil
}

func (s *Server) getVersionFile(w http.ResponseWriter, r *http.Request) error {
	f, data, v, err := s.svc.ReadFile(r.Context(), actorOf(r), r.PathValue("id"), r.PathValue("n"), r.PathValue("path"))
	if err != nil {
		return err
	}
	cache := "private, max-age=3600"
	// draft=1: the unsaved live edit of the file, for editors previewing it (as the content origin does).
	if r.URL.Query().Get("draft") != "" {
		cache = "no-store"
		if a, err := s.store.Artifact(r.Context(), v.ArtifactID); err == nil {
			draft, _ := s.svc.LiveDraft(r.Context(), a, actorOf(r).User, v.ID)
			if d, ok := draft[f.Path]; ok {
				data = d
			}
		}
	}
	ct := f.ContentType
	if strings.HasPrefix(ct, "text/html") || strings.HasPrefix(ct, "image/svg") {
		// Raw source on the app origin must never render.
		ct = "text/plain; charset=utf-8"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", cache)
	_, err = w.Write(data)
	return err
}

func (s *Server) restoreVersion(w http.ResponseWriter, r *http.Request) error {
	a, v, err := s.svc.RestoreVersion(r.Context(), actorOf(r), r.PathValue("id"), r.PathValue("n"))
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"artifact": a, "version": v})
	return nil
}

func (s *Server) forkArtifact(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Title string `json:"title"`
	}
	if r.ContentLength != 0 {
		if err := readJSON(r, &in, 64<<10); err != nil {
			return err
		}
	}
	a, err := s.svc.Fork(r.Context(), actorOf(r), r.PathValue("id"), in.Title)
	if err != nil {
		return err
	}
	writeJSON(w, 201, a)
	return nil
}

func (s *Server) downloadArtifact(w http.ResponseWriter, r *http.Request) error {
	a, v, err := s.svc.ResolveVersion(r.Context(), actorOf(r), r.PathValue("id"), r.URL.Query().Get("version"))
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := s.svc.WriteZip(r.Context(), v, &buf); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-v%d.zip"`, app.Slug(a.Title), v.Number))
	_, err = w.Write(buf.Bytes())
	return err
}

func (s *Server) viewToken(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Version json.RawMessage `json:"version"`
		Embed   bool            `json:"embed"`
		Draft   bool            `json:"draft"`
		Edit    bool            `json:"edit"`
		Preview bool            `json:"preview"`
	}
	if r.ContentLength != 0 {
		if err := readJSON(r, &in, 64<<10); err != nil {
			return err
		}
	}
	if in.Edit {
		u, exp, v, err := s.svc.EditViewURL(r.Context(), actorOf(r), r.PathValue("id"), rawString(in.Version))
		if err != nil {
			return err
		}
		writeJSON(w, 200, map[string]any{"url": u, "expires_at": exp.UTC().Format(time.RFC3339), "version": map[string]any{"id": v.ID, "number": v.Number}})
		return nil
	}
	var u string
	var exp time.Time
	var err error
	if in.Preview {
		u, exp, err = s.svc.PreviewURL(r.Context(), actorOf(r), r.PathValue("id"))
	} else {
		u, exp, err = s.svc.ViewURL(r.Context(), actorOf(r), r.PathValue("id"), rawString(in.Version), in.Embed, in.Draft)
	}
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"url": u, "expires_at": exp.UTC().Format(time.RFC3339)})
	return nil
}

func (s *Server) favorite(on bool) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := s.svc.SetFavorite(r.Context(), actorOf(r), r.PathValue("id"), on); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}

func (s *Server) listShares(w http.ResponseWriter, r *http.Request) error {
	sh, err := s.svc.Shares(r.Context(), actorOf(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, 200, sh)
	return nil
}

func (s *Server) addShare(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Type, Principal, Role string }
	if err := readJSON(r, &in, 64<<10); err != nil {
		return err
	}
	sh, err := s.svc.AddShare(r.Context(), actorOf(r), r.PathValue("id"), in.Type, in.Principal, in.Role)
	if err != nil {
		return err
	}
	writeJSON(w, 201, sh)
	return nil
}

func (s *Server) removeShare(w http.ResponseWriter, r *http.Request) error {
	if err := s.svc.RemoveShare(r.Context(), actorOf(r), r.PathValue("id"), r.PathValue("type"), r.PathValue("principal")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) listComments(w http.ResponseWriter, r *http.Request) error {
	c, err := s.svc.Comments(r.Context(), actorOf(r), r.PathValue("id"), r.URL.Query().Get("resolved") == "true")
	if err != nil {
		return err
	}
	writeJSON(w, 200, c)
	return nil
}

func (s *Server) addComment(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Body     string          `json:"body"`
		ParentID string          `json:"parent_id"`
		Anchor   *app.Anchor     `json:"anchor"`
		Version  json.RawMessage `json:"version"`
	}
	if err := readJSON(r, &in, 128<<10); err != nil {
		return err
	}
	c, err := s.svc.AddComment(r.Context(), actorOf(r), r.PathValue("id"), app.CommentInput{
		Body: in.Body, ParentID: in.ParentID, Anchor: in.Anchor, Version: rawString(in.Version),
	})
	if err != nil {
		return err
	}
	writeJSON(w, 201, c)
	return nil
}

func (s *Server) patchComment(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Body     *string `json:"body"`
		Resolved *bool   `json:"resolved"`
	}
	if err := readJSON(r, &in, 128<<10); err != nil {
		return err
	}
	c, err := s.svc.UpdateComment(r.Context(), actorOf(r), r.PathValue("id"), in.Body, in.Resolved)
	if err != nil {
		return err
	}
	writeJSON(w, 200, c)
	return nil
}

func (s *Server) deleteComment(w http.ResponseWriter, r *http.Request) error {
	if err := s.svc.DeleteComment(r.Context(), actorOf(r), r.PathValue("id")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) listData(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	d, err := s.svc.DataList(r.Context(), actorOf(r), r.PathValue("id"), q.Get("scope"), q.Get("prefix"))
	if err != nil {
		return err
	}
	writeJSON(w, 200, d)
	return nil
}

func (s *Server) deleteData(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	if err := s.svc.DataDelete(r.Context(), actorOf(r), r.PathValue("id"), q.Get("scope"), q.Get("key")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) tags(w http.ResponseWriter, r *http.Request) error {
	u := actorOf(r).User
	counts, err := s.store.Tags(r.Context(), u.ID, u.Groups)
	if err != nil {
		return err
	}
	type tc struct {
		Tag   string `json:"tag"`
		Count int    `json:"count"`
	}
	out := make([]tc, 0, len(counts))
	for t, n := range counts {
		out = append(out, tc{t, n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Tag < out[j].Tag
	})
	writeJSON(w, 200, out)
	return nil
}

func (s *Server) searchUsers(w http.ResponseWriter, r *http.Request) error {
	if actorOf(r).User.IsGuest() {
		return app.Forbidden("guests cannot browse the directory")
	}
	users, err := s.store.SearchUsers(r.Context(), r.URL.Query().Get("q"), 10)
	if err != nil {
		return err
	}
	out := make([]app.UserRef, 0, len(users))
	for _, u := range users {
		out = append(out, app.Ref(u))
	}
	writeJSON(w, 200, out)
	return nil
}

func (s *Server) groups(w http.ResponseWriter, r *http.Request) error {
	if actorOf(r).User.IsGuest() {
		return app.Forbidden("guests cannot browse the directory")
	}
	g, err := s.store.Groups(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, 200, g)
	return nil
}

var _ = render.KindHTML
