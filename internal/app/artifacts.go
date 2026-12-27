package app

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/qjoly/vitrine/internal/render"
	"github.com/qjoly/vitrine/internal/store"
)

type ListInput struct {
	Filter, Query, Tag, Sort, Cursor string
	Space                            string // "", "none" or a space id
	Limit                            int
}

func (s *Service) List(ctx context.Context, actor *Actor, in ListInput) ([]*ArtifactDTO, string, error) {
	if actor.User == nil {
		return nil, "", Unauthorized()
	}
	if in.Space != "" && in.Space != "none" {
		if _, _, err := s.loadSpace(ctx, actor, in.Space, false); err != nil {
			return nil, "", err
		}
	}
	offset, _ := strconv.Atoi(in.Cursor)
	arts, more, err := s.Store.ListArtifacts(ctx, store.ListParams{
		UserID: actor.User.ID, Groups: actor.User.Groups, Guest: actor.User.IsGuest(), Filter: in.Filter, Query: in.Query,
		Tag: in.Tag, Space: in.Space, Sort: in.Sort, Limit: in.Limit, Offset: offset,
	})
	if err != nil {
		return nil, "", err
	}
	items, err := s.Views(ctx, actor, arts)
	next := ""
	if more {
		next = strconv.Itoa(offset + len(arts))
	}
	return items, next, err
}

type CreateInput struct {
	// ID is chosen by the demo seed for stable links; REST and MCP never set it.
	ID          string `json:"-"`
	Title       string
	Description string
	Icon        string
	Tags        []string
	Visibility  string
	IsTemplate  bool
	Files       map[string][]byte
	Message     string
	Label       string
	Space       string    // space id, "" for none
	DBRules     *[]DBRule // page database rules of the first version
}

func (s *Service) checkVisibility(ctx context.Context, v string) error {
	switch v {
	case "private", "org":
		return nil
	case "public":
		if !s.Settings(ctx).AllowPublic {
			return Forbidden("public links are disabled on this instance")
		}
		return nil
	}
	return BadRequest("visibility must be private, org or public")
}

func validIcon(icon string) error {
	if utf8.RuneCountInString(icon) > 8 {
		return BadRequest("icon must be a single emoji")
	}
	return nil
}

func (s *Service) newVersion(actor *Actor, files map[string][]byte) *store.NewVersion {
	return &store.NewVersion{
		Files: files, AuthorID: actor.UserID(), Via: actor.Via, Client: actor.Client,
		MaxFile: s.Cfg.MaxFileSize, MaxTotal: s.Cfg.MaxArtifactSize,
	}
}

// canCreate keeps guests to the artifacts shared with them.
func canCreate(actor *Actor) error {
	if actor.User == nil {
		return Unauthorized()
	}
	if actor.User.IsGuest() {
		return Forbidden("guests cannot create artifacts")
	}
	return nil
}

func (s *Service) Create(ctx context.Context, actor *Actor, in CreateInput) (*ArtifactDTO, error) {
	if err := canCreate(actor); err != nil {
		return nil, err
	}
	if len(in.Files) == 0 {
		return nil, BadRequest("files are required")
	}
	if in.Visibility == "" {
		in.Visibility = "private"
	}
	if err := s.checkVisibility(ctx, in.Visibility); err != nil {
		return nil, err
	}
	if err := validIcon(in.Icon); err != nil {
		return nil, err
	}
	if in.Title = strings.TrimSpace(in.Title); in.Title == "" {
		in.Title = GuessTitle(in.Files)
	}
	if in.Space != "" {
		_, role, err := s.loadSpace(ctx, actor, in.Space, false)
		if err != nil {
			return nil, err
		}
		if spaceRank(role) < spaceRank("editor") && !actor.User.IsAdmin() {
			return nil, Forbidden("creating in this space needs editor access to it")
		}
	}
	a := &store.Artifact{
		ID: in.ID, OwnerID: actor.User.ID, SpaceID: in.Space, Title: clip(in.Title, 200), Description: clip(in.Description, 2000), Icon: in.Icon,
		Tags: normalizeTags(in.Tags), Visibility: in.Visibility, IsTemplate: in.IsTemplate,
	}
	nv := s.newVersion(actor, in.Files)
	nv.Message, nv.Label = in.Message, in.Label
	rules, err := encodeRules(in.DBRules)
	if err != nil {
		return nil, err
	}
	nv.DBRules = rules
	v, err := s.Store.CreateArtifact(ctx, a, nv)
	if err != nil {
		return nil, err
	}
	var details map[string]any
	if a.SpaceID != "" {
		details = map[string]any{"space": a.SpaceID}
	}
	s.Audit(ctx, actor, "artifact.create", "artifact", a.ID, a.Title, details)
	s.notifyVersion(ctx, actor, a, v)
	return s.View(ctx, actor, a)
}

func (s *Service) Get(ctx context.Context, actor *Actor, id string) (*ArtifactDTO, error) {
	a, _, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return nil, err
	}
	d, err := s.View(ctx, actor, a)
	if err != nil {
		return nil, err
	}
	files, err := s.Store.Files(ctx, a.CurrentVersionID)
	d.Files = filesView(files)
	return d, err
}

type PatchInput struct {
	Title       *string
	Description *string
	Icon        *string
	Tags        *[]string
	Visibility  *string
	IsTemplate  *bool
}

// Empty reports a patch that changes nothing.
func (in PatchInput) Empty() bool {
	return in.Title == nil && in.Description == nil && in.Icon == nil && in.Tags == nil && in.Visibility == nil && in.IsTemplate == nil
}

func (s *Service) applyPatch(ctx context.Context, actor *Actor, a *store.Artifact, role string, in PatchInput) error {
	if in.Title != nil {
		t := strings.TrimSpace(*in.Title)
		if t == "" {
			return BadRequest("title cannot be empty")
		}
		a.Title = clip(t, 200)
	}
	if in.Description != nil {
		a.Description = clip(*in.Description, 2000)
	}
	if in.Icon != nil {
		if err := validIcon(*in.Icon); err != nil {
			return err
		}
		a.Icon = *in.Icon
	}
	if in.Tags != nil {
		a.Tags = normalizeTags(*in.Tags)
	}
	if in.Visibility != nil && *in.Visibility != a.Visibility {
		if role != "owner" {
			return Forbidden("only the owner can change visibility")
		}
		if err := s.checkVisibility(ctx, *in.Visibility); err != nil {
			return err
		}
		s.Audit(ctx, actor, "artifact.visibility", "artifact", a.ID, a.Title, map[string]any{"from": a.Visibility, "to": *in.Visibility})
		a.Visibility = *in.Visibility
	}
	if in.IsTemplate != nil {
		if role != "owner" {
			return Forbidden("only the owner can publish a template")
		}
		a.IsTemplate = *in.IsTemplate
	}
	return nil
}

func (s *Service) Update(ctx context.Context, actor *Actor, id string, in PatchInput) (*ArtifactDTO, error) {
	a, role, err := s.Load(ctx, actor, id, "editor")
	if err != nil {
		return nil, err
	}
	if err := s.applyPatch(ctx, actor, a, role, in); err != nil {
		return nil, err
	}
	if err := s.Store.UpdateArtifact(ctx, a); err != nil {
		return nil, err
	}
	d, err := s.View(ctx, actor, a)
	if err == nil {
		s.publish(a.ID, "meta", d.broadcast())
	}
	return d, err
}

// Delete moves an artifact to the trash, or purges it from the trash.
func (s *Service) Delete(ctx context.Context, actor *Actor, id string, purge bool) error {
	a, role, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return err
	}
	if role != "owner" && !actor.User.IsAdmin() {
		return Forbidden("only the owner can delete this artifact")
	}
	if purge {
		if a.DeletedAt == 0 {
			return BadRequest("move the artifact to the trash first")
		}
		s.Audit(ctx, actor, "artifact.purge", "artifact", a.ID, a.Title, nil)
		return s.Store.PurgeArtifact(ctx, a.ID)
	}
	if a.DeletedAt > 0 {
		return nil
	}
	if err := s.Store.SetDeleted(ctx, a.ID, true); err != nil {
		return err
	}
	s.Audit(ctx, actor, "artifact.delete", "artifact", a.ID, a.Title, nil)
	s.publish(a.ID, "deleted", map[string]string{"id": a.ID})
	s.spaceHook(ctx, actor, a, a.SpaceID, &store.Notification{Kind: "removed"})
	return nil
}

func (s *Service) Restore(ctx context.Context, actor *Actor, id string) (*ArtifactDTO, error) {
	a, role, err := s.Load(ctx, actor, id, "owner")
	if err != nil {
		return nil, err
	}
	_ = role
	if err := s.Store.SetDeleted(ctx, a.ID, false); err != nil {
		return nil, err
	}
	a.DeletedAt = 0
	s.Audit(ctx, actor, "artifact.restore", "artifact", a.ID, a.Title, nil)
	return s.View(ctx, actor, a)
}

type PublishInput struct {
	BaseVersion string
	Files       map[string][]byte
	Remove      []string
	Replace     bool
	Message     string
	Label       string
	Meta        PatchInput
	DBRules     *[]DBRule // nil keeps the live version's rules
}

// Publish creates a new version and optionally updates metadata.
func (s *Service) Publish(ctx context.Context, actor *Actor, id string, in PublishInput) (*ArtifactDTO, *VersionDTO, error) {
	a, role, err := s.Load(ctx, actor, id, "editor")
	if err != nil {
		return nil, nil, err
	}
	if a.DeletedAt > 0 {
		return nil, nil, BadRequest("the artifact is in the trash; restore it first")
	}
	if strings.TrimSpace(in.BaseVersion) == "" {
		cur, _ := s.Store.VersionByID(ctx, a.CurrentVersionID)
		if cur != nil {
			return nil, nil, &Error{Status: 400, Code: "bad_request",
				Message: fmt.Sprintf("base_version is required; the live version is %s (v%d)", cur.ID, cur.Number),
				Extra:   map[string]any{"current_version": map[string]any{"id": cur.ID, "number": cur.Number}}}
		}
	}
	if len(in.Files) == 0 && len(in.Remove) == 0 && in.DBRules == nil && !in.Meta.Empty() {
		return s.metaOnly(ctx, actor, a, role, in.Meta)
	}
	rules, err := encodeRules(in.DBRules)
	if err != nil {
		return nil, nil, err
	}
	done, err := s.liveHold(ctx, a)
	if err != nil {
		return nil, nil, err
	}
	defer done()
	nv := s.newVersion(actor, in.Files)
	nv.ArtifactID, nv.BaseVersion, nv.Remove, nv.Replace, nv.Message, nv.Label = a.ID, in.BaseVersion, in.Remove, in.Replace, in.Message, in.Label
	nv.DBRules = rules
	v, err := s.Store.CreateVersion(ctx, nv)
	if err != nil {
		return nil, nil, err
	}
	if !in.Meta.Empty() {
		fresh, err := s.Store.Artifact(ctx, a.ID)
		if err != nil {
			return nil, nil, err
		}
		if err := s.applyPatch(ctx, actor, fresh, role, in.Meta); err != nil {
			return nil, nil, err
		}
		if err := s.Store.UpdateArtifact(ctx, fresh); err != nil {
			return nil, nil, err
		}
	}
	return s.afterVersion(ctx, actor, a.ID, v)
}

func (s *Service) metaOnly(ctx context.Context, actor *Actor, a *store.Artifact, role string, meta PatchInput) (*ArtifactDTO, *VersionDTO, error) {
	if err := s.applyPatch(ctx, actor, a, role, meta); err != nil {
		return nil, nil, err
	}
	if err := s.Store.UpdateArtifact(ctx, a); err != nil {
		return nil, nil, err
	}
	d, err := s.View(ctx, actor, a)
	if err != nil {
		return nil, nil, err
	}
	s.publish(a.ID, "meta", d.broadcast())
	return d, d.Version, nil
}

func (s *Service) afterVersion(ctx context.Context, actor *Actor, id string, v *store.Version) (*ArtifactDTO, *VersionDTO, error) {
	a, err := s.Store.Artifact(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	d, err := s.View(ctx, actor, a)
	if err != nil {
		return nil, nil, err
	}
	s.Audit(ctx, actor, "artifact.version", "artifact", a.ID, a.Title, map[string]any{"version": v.Number})
	s.publish(a.ID, "version", map[string]any{"artifact": d.broadcast(), "version": d.Version})
	// The live version's rules may have changed; each stream tells its viewer only if theirs did.
	s.publish(a.ID, "dbrules", nil)
	s.notifyVersion(ctx, actor, a, v)
	return d, d.Version, nil
}

type TextEdit struct {
	OldText string `json:"old_text"`
	NewText string `json:"new_text"`
}

// Edit applies exact string replacements to one file and publishes the result.
// dbRules, when given, replaces the page database rules in the same version.
func (s *Service) Edit(ctx context.Context, actor *Actor, id, base, path string, edits []TextEdit, message string, dbRules *[]DBRule) (*ArtifactDTO, *VersionDTO, error) {
	a, _, err := s.Load(ctx, actor, id, "editor")
	if err != nil {
		return nil, nil, err
	}
	if len(edits) == 0 {
		return nil, nil, BadRequest("edits are required")
	}
	rules, err := encodeRules(dbRules)
	if err != nil {
		return nil, nil, err
	}
	done, err := s.liveHold(ctx, a)
	if err != nil {
		return nil, nil, err
	}
	defer done()
	cur, err := s.Store.VersionByID(ctx, a.CurrentVersionID)
	if err != nil {
		return nil, nil, err
	}
	if base != cur.ID && base != strconv.Itoa(cur.Number) {
		return nil, nil, &store.ConflictError{CurrentID: cur.ID, CurrentNumber: cur.Number}
	}
	if path == "" {
		path = cur.Entry
	}
	if path == "" {
		return nil, nil, BadRequest("path is required: this artifact has no entry document")
	}
	f, data, err := s.Store.ReadFile(ctx, cur.ID, path)
	if err == store.ErrNotFound {
		return nil, nil, NotFound("file " + path)
	}
	if err != nil {
		return nil, nil, err
	}
	if !render.IsText(f.ContentType) {
		return nil, nil, BadRequest("%s is not a text file", path)
	}
	text := string(data)
	for i, e := range edits {
		if e.OldText == "" {
			return nil, nil, BadRequest("edit %d: old_text is empty", i+1)
		}
		switch n := strings.Count(text, e.OldText); n {
		case 0:
			return nil, nil, BadRequest("edit %d: old_text was not found in %s; read the file again and copy the text exactly (whitespace included)", i+1, path)
		case 1:
			text = strings.Replace(text, e.OldText, e.NewText, 1)
		default:
			return nil, nil, BadRequest("edit %d: old_text matches %d places in %s; include more surrounding text so it is unique", i+1, n, path)
		}
	}
	nv := s.newVersion(actor, map[string][]byte{path: []byte(text)})
	nv.ArtifactID, nv.BaseVersion, nv.Message, nv.DBRules = a.ID, cur.ID, message, rules
	v, err := s.Store.CreateVersion(ctx, nv)
	if err != nil {
		return nil, nil, err
	}
	return s.afterVersion(ctx, actor, a.ID, v)
}

func (s *Service) Versions(ctx context.Context, actor *Actor, id string) ([]*VersionDTO, error) {
	a, _, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return nil, err
	}
	vs, err := s.Store.Versions(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	var uids []string
	for _, v := range vs {
		uids = append(uids, v.AuthorID)
	}
	users, err := s.Store.UsersByIDs(ctx, uids)
	if err != nil {
		return nil, err
	}
	out := make([]*VersionDTO, 0, len(vs))
	for _, v := range vs {
		out = append(out, versionView(v, refFor(actor, users[v.AuthorID])))
	}
	return out, nil
}

// ResolveVersion returns the artifact and version `ref` (current when empty).
func (s *Service) ResolveVersion(ctx context.Context, actor *Actor, id, ref string) (*store.Artifact, *store.Version, error) {
	a, _, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return nil, nil, err
	}
	var v *store.Version
	if ref == "" || ref == "latest" {
		v, err = s.Store.VersionByID(ctx, a.CurrentVersionID)
	} else {
		v, err = s.Store.Version(ctx, a.ID, ref)
	}
	if err == store.ErrNotFound {
		return nil, nil, NotFound("version")
	}
	return a, v, err
}

type VersionDetail struct {
	*VersionDTO
	Files []FileDTO `json:"files"`
}

func (s *Service) Version(ctx context.Context, actor *Actor, id, ref string) (*VersionDetail, error) {
	_, v, err := s.ResolveVersion(ctx, actor, id, ref)
	if err != nil {
		return nil, err
	}
	author, _ := s.Store.User(ctx, v.AuthorID)
	files, err := s.Store.Files(ctx, v.ID)
	return &VersionDetail{VersionDTO: versionView(v, refFor(actor, author)), Files: filesView(files)}, err
}

func (s *Service) ReadFile(ctx context.Context, actor *Actor, id, ref, path string) (*store.File, []byte, *store.Version, error) {
	_, v, err := s.ResolveVersion(ctx, actor, id, ref)
	if err != nil {
		return nil, nil, nil, err
	}
	if path == "" {
		path = v.Entry
	}
	f, data, err := s.Store.ReadFile(ctx, v.ID, path)
	if err == store.ErrNotFound {
		return nil, nil, nil, NotFound("file " + path)
	}
	return f, data, v, err
}

func (s *Service) RestoreVersion(ctx context.Context, actor *Actor, id, ref string) (*ArtifactDTO, *VersionDTO, error) {
	a, _, err := s.Load(ctx, actor, id, "editor")
	if err != nil {
		return nil, nil, err
	}
	done, err := s.liveHold(ctx, a)
	if err != nil {
		return nil, nil, err
	}
	defer done()
	v, err := s.Store.Version(ctx, a.ID, ref)
	if err == store.ErrNotFound {
		return nil, nil, NotFound("version")
	}
	if err != nil {
		return nil, nil, err
	}
	if v.ID == a.CurrentVersionID {
		return nil, nil, BadRequest("v%d is already the live version", v.Number)
	}
	nv := s.newVersion(actor, nil)
	nv.ArtifactID, nv.BaseVersion, nv.CopyFrom = a.ID, a.CurrentVersionID, v.ID
	nv.Message = fmt.Sprintf("Restored v%d", v.Number)
	nv2, err := s.Store.CreateVersion(ctx, nv)
	if err != nil {
		return nil, nil, err
	}
	return s.afterVersion(ctx, actor, a.ID, nv2)
}

// Fork copies the live version of an artifact into a new private artifact.
func (s *Service) Fork(ctx context.Context, actor *Actor, id, title string) (*ArtifactDTO, error) {
	if err := canCreate(actor); err != nil {
		return nil, err
	}
	src, _, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return nil, err
	}
	if title = strings.TrimSpace(title); title == "" {
		title = src.Title
		if !src.IsTemplate {
			title = "Copy of " + src.Title
		}
	}
	a := &store.Artifact{OwnerID: actor.User.ID, Title: clip(title, 200), Description: src.Description, Icon: src.Icon,
		Tags: src.Tags, Visibility: "private", ForkedFrom: src.ID}
	nv := s.newVersion(actor, nil)
	nv.CopyFrom = src.CurrentVersionID
	nv.Message = "Created from " + src.Title
	if _, err := s.Store.CreateArtifact(ctx, a, nv); err != nil {
		return nil, err
	}
	s.Audit(ctx, actor, "artifact.fork", "artifact", a.ID, a.Title, map[string]any{"source": src.ID})
	return s.View(ctx, actor, a)
}

func (s *Service) SetFavorite(ctx context.Context, actor *Actor, id string, on bool) error {
	a, _, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return err
	}
	return s.Store.SetFavorite(ctx, actor.UserID(), a.ID, on)
}

func (s *Service) Shares(ctx context.Context, actor *Actor, id string) ([]*ShareDTO, error) {
	a, _, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return nil, err
	}
	shares, err := s.Store.Shares(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	var uids []string
	for _, sh := range shares {
		if sh.PrincipalType == "user" {
			uids = append(uids, sh.Principal)
		}
	}
	users, err := s.Store.UsersByIDs(ctx, uids)
	if err != nil {
		return nil, err
	}
	out := make([]*ShareDTO, 0, len(shares))
	for _, sh := range shares {
		d := &ShareDTO{Type: sh.PrincipalType, Principal: sh.Principal, Role: sh.Role}
		if u := users[sh.Principal]; sh.PrincipalType == "user" && u != nil {
			r := refFor(actor, u)
			d.User, d.Principal = &r, r.Email
			if r.Email == "" {
				d.Principal = u.ID
			}
		}
		out = append(out, d)
	}
	return out, nil
}

// AddShare grants a user (by email) or a group a role.
func (s *Service) AddShare(ctx context.Context, actor *Actor, id, typ, principal, role string) (*ShareDTO, error) {
	a, _, err := s.Load(ctx, actor, id, "owner")
	if err != nil {
		return nil, err
	}
	if role == "" {
		role = "viewer"
	}
	if role != "viewer" && role != "editor" {
		return nil, BadRequest("role must be viewer or editor")
	}
	principal = strings.TrimSpace(principal)
	sh := &store.Share{ArtifactID: a.ID, PrincipalType: typ, Role: role}
	out := &ShareDTO{Type: typ, Role: role, Principal: principal}
	newUser := ""
	switch typ {
	case "user":
		u, err := s.Store.UserByEmail(ctx, principal)
		if err != nil || u.System {
			return nil, BadRequest("no user with email %s", principal)
		}
		if u.ID == a.OwnerID {
			return nil, BadRequest("the owner already has full access")
		}
		sh.Principal = u.ID
		r := Ref(u)
		out.User, out.Principal = &r, u.Email
		if had, err := s.Store.ShareRoles(ctx, []string{a.ID}, u.ID, nil); err == nil && had[a.ID] == "" {
			newUser = u.ID
		}
	case "group":
		if principal == "" || len(principal) > 128 {
			return nil, BadRequest("invalid group name")
		}
		sh.Principal = principal
	default:
		return nil, BadRequest("type must be user or group")
	}
	if err := s.Store.PutShare(ctx, sh); err != nil {
		return nil, err
	}
	s.Audit(ctx, actor, "artifact.share", "artifact", a.ID, a.Title, map[string]any{"type": typ, "principal": out.Principal, "role": role})
	if newUser != "" {
		s.notifyShare(ctx, actor, a, newUser)
	}
	return out, nil
}

func (s *Service) RemoveShare(ctx context.Context, actor *Actor, id, typ, principal string) error {
	a, _, err := s.Load(ctx, actor, id, "owner")
	if err != nil {
		return err
	}
	if typ == "user" {
		u, err := s.Store.UserByEmail(ctx, principal)
		if err != nil {
			if u, err = s.Store.User(ctx, principal); err != nil {
				return NotFound("share")
			}
		}
		principal = u.ID
	}
	if err := s.Store.DeleteShare(ctx, a.ID, typ, principal); err != nil {
		return NotFound("share")
	}
	s.Audit(ctx, actor, "artifact.unshare", "artifact", a.ID, a.Title, map[string]any{"type": typ, "principal": principal})
	return nil
}

var (
	titleTag = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	mdTitle  = regexp.MustCompile(`(?m)^(?:title:\s*(.+)|#\s+(.+))$`)
)

// GuessTitle derives a title from <title> or the first Markdown heading.
func GuessTitle(files map[string][]byte) string {
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	entry, _ := render.DetectEntry(paths)
	data := string(files[entry])
	if m := titleTag.FindStringSubmatch(data); m != nil {
		if t := strings.TrimSpace(m[1]); t != "" {
			return clip(t, 200)
		}
	}
	if m := mdTitle.FindStringSubmatch(data); m != nil {
		return clip(strings.Trim(strings.TrimSpace(m[1]+m[2]), `"'`), 200)
	}
	return "Untitled"
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
