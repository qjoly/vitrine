package app

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/qjoly/vitrine/internal/store"
)

type SpaceRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type SpaceMemberDTO struct {
	Type      string   `json:"type"`
	Principal string   `json:"principal"`
	Role      string   `json:"role"`
	User      *UserRef `json:"user,omitempty"`
}

type SpaceDTO struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Icon        string            `json:"icon"`
	Role        string            `json:"role"` // the caller's membership role, "" for admins outside it
	CanManage   bool              `json:"can_manage"`
	CreatedBy   UserRef           `json:"created_by"`
	CreatedAt   string            `json:"created_at"`
	UpdatedAt   string            `json:"updated_at"`
	Members     []*SpaceMemberDTO `json:"members,omitempty"`
}

func spaceRank(role string) int {
	switch role {
	case "manager":
		return 3
	case "editor":
		return 2
	case "viewer":
		return 1
	}
	return 0
}

// memberRoles is the best of explicit shares and space membership per artifact.
// Space managers get editor on artifacts: only owners decide sharing and visibility.
func (s *Service) memberRoles(ctx context.Context, ids []string, u *store.User) (map[string]string, error) {
	roles, err := s.Store.ShareRoles(ctx, ids, u.ID, u.Groups)
	if err != nil {
		return nil, err
	}
	sp, err := s.Store.ArtifactSpaceRoles(ctx, ids, u.ID, u.Groups)
	if err != nil {
		return nil, err
	}
	for id, r := range sp {
		if r == "manager" {
			r = "editor"
		}
		if rank(r) > rank(roles[id]) {
			roles[id] = r
		}
	}
	return roles, nil
}

// visibleSpaces returns the spaces of arts that the actor may see, by id.
func (s *Service) visibleSpaces(ctx context.Context, actor *Actor, arts []*store.Artifact) (map[string]*store.Space, error) {
	out := map[string]*store.Space{}
	if actor.User == nil {
		return out, nil
	}
	var ids []string
	for _, a := range arts {
		if a.SpaceID != "" {
			ids = append(ids, a.SpaceID)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	spaces, err := s.Store.SpacesByIDs(ctx, ids)
	if err != nil || actor.User.IsAdmin() {
		return spaces, err
	}
	roles, err := s.Store.SpaceRoles(ctx, ids, actor.User.ID, actor.User.Groups)
	if err != nil {
		return nil, err
	}
	for id, sp := range spaces {
		if roles[id] != "" {
			out[id] = sp
		}
	}
	return out, nil
}

// spaceRole is the actor's membership role; guests never manage a space.
func (s *Service) spaceRole(ctx context.Context, actor *Actor, spaceID string) (string, error) {
	u := actor.User
	if u == nil {
		return "", nil
	}
	roles, err := s.Store.SpaceRoles(ctx, []string{spaceID}, u.ID, u.Groups)
	if err != nil {
		return "", err
	}
	r := roles[spaceID]
	if r == "manager" && u.IsGuest() {
		r = "editor"
	}
	return r, nil
}

// loadSpace fetches a space visible to the actor (404 otherwise); manage requires a manager or an admin.
func (s *Service) loadSpace(ctx context.Context, actor *Actor, id string, manage bool) (*store.Space, string, error) {
	if actor.User == nil {
		return nil, "", Unauthorized()
	}
	sp, err := s.Store.Space(ctx, id)
	if err == store.ErrNotFound {
		return nil, "", NotFound("space")
	}
	if err != nil {
		return nil, "", err
	}
	role, err := s.spaceRole(ctx, actor, id)
	if err != nil {
		return nil, "", err
	}
	admin := actor.User.IsAdmin()
	if role == "" && !admin {
		return nil, "", NotFound("space")
	}
	if manage && role != "manager" && !admin {
		return nil, role, Forbidden("only the space's managers can do this")
	}
	return sp, role, nil
}

func (s *Service) spaceView(ctx context.Context, actor *Actor, sp *store.Space, role string) *SpaceDTO {
	d := &SpaceDTO{ID: sp.ID, Name: sp.Name, Description: sp.Description, Icon: sp.Icon, Role: role,
		CanManage: role == "manager" || actor.User.IsAdmin(), CreatedAt: ts(sp.CreatedAt), UpdatedAt: ts(sp.UpdatedAt)}
	u, _ := s.Store.User(ctx, sp.CreatedBy)
	d.CreatedBy = refFor(actor, u)
	return d
}

func (s *Service) Spaces(ctx context.Context, actor *Actor) ([]*SpaceDTO, error) {
	u := actor.User
	if u == nil {
		return nil, Unauthorized()
	}
	spaces, err := s.Store.Spaces(ctx, u.ID, u.Groups, u.IsAdmin())
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(spaces))
	for i, sp := range spaces {
		ids[i] = sp.ID
	}
	roles, err := s.Store.SpaceRoles(ctx, ids, u.ID, u.Groups)
	if err != nil {
		return nil, err
	}
	out := make([]*SpaceDTO, 0, len(spaces))
	for _, sp := range spaces {
		r := roles[sp.ID]
		if r == "manager" && u.IsGuest() {
			r = "editor"
		}
		out = append(out, s.spaceView(ctx, actor, sp, r))
	}
	return out, nil
}

type SpaceInput struct {
	Name        *string
	Description *string
	Icon        *string
}

func (in SpaceInput) apply(sp *store.Space) error {
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" {
			return BadRequest("name cannot be empty")
		}
		sp.Name = clip(n, 100)
	}
	if in.Description != nil {
		sp.Description = clip(strings.TrimSpace(*in.Description), 2000)
	}
	if in.Icon != nil {
		if err := validIcon(*in.Icon); err != nil {
			return err
		}
		sp.Icon = *in.Icon
	}
	return nil
}

func (s *Service) CreateSpace(ctx context.Context, actor *Actor, in SpaceInput) (*SpaceDTO, error) {
	if actor.User == nil {
		return nil, Unauthorized()
	}
	if actor.User.IsGuest() {
		return nil, Forbidden("guests cannot create spaces")
	}
	if in.Name == nil {
		return nil, BadRequest("name is required")
	}
	sp := &store.Space{CreatedBy: actor.User.ID}
	if err := in.apply(sp); err != nil {
		return nil, err
	}
	if err := s.Store.CreateSpace(ctx, sp); err != nil {
		return nil, err
	}
	s.Audit(ctx, actor, "space.create", "space", sp.ID, sp.Name, nil)
	return s.GetSpace(ctx, actor, sp.ID)
}

// GetSpace returns the space with its members.
func (s *Service) GetSpace(ctx context.Context, actor *Actor, id string) (*SpaceDTO, error) {
	sp, role, err := s.loadSpace(ctx, actor, id, false)
	if err != nil {
		return nil, err
	}
	d := s.spaceView(ctx, actor, sp, role)
	members, err := s.Store.SpaceMembers(ctx, sp.ID)
	if err != nil {
		return nil, err
	}
	var uids []string
	for _, m := range members {
		if m.PrincipalType == "user" {
			uids = append(uids, m.Principal)
		}
	}
	users, err := s.Store.UsersByIDs(ctx, uids)
	if err != nil {
		return nil, err
	}
	d.Members = make([]*SpaceMemberDTO, 0, len(members))
	for _, m := range members {
		md := &SpaceMemberDTO{Type: m.PrincipalType, Principal: m.Principal, Role: m.Role}
		if u := users[m.Principal]; m.PrincipalType == "user" && u != nil {
			r := refFor(actor, u)
			md.User, md.Principal = &r, r.Email
			if r.Email == "" {
				md.Principal = u.ID
			}
		}
		d.Members = append(d.Members, md)
	}
	return d, nil
}

func (s *Service) UpdateSpace(ctx context.Context, actor *Actor, id string, in SpaceInput) (*SpaceDTO, error) {
	sp, _, err := s.loadSpace(ctx, actor, id, true)
	if err != nil {
		return nil, err
	}
	if err := in.apply(sp); err != nil {
		return nil, err
	}
	if err := s.Store.UpdateSpace(ctx, sp); err != nil {
		return nil, err
	}
	s.Audit(ctx, actor, "space.update", "space", sp.ID, sp.Name, nil)
	return s.GetSpace(ctx, actor, sp.ID)
}

func (s *Service) DeleteSpace(ctx context.Context, actor *Actor, id string) error {
	sp, _, err := s.loadSpace(ctx, actor, id, true)
	if err != nil {
		return err
	}
	if err := s.Store.DeleteSpace(ctx, sp.ID); err != nil {
		return err
	}
	s.Audit(ctx, actor, "space.delete", "space", sp.ID, sp.Name, nil)
	return nil
}

func lastManager() *Error {
	return errf(http.StatusConflict, "conflict", "a space needs at least one manager: add another manager first")
}

// PutSpaceMember adds or updates a user (by email) or a group.
func (s *Service) PutSpaceMember(ctx context.Context, actor *Actor, id, typ, principal, role string) (*SpaceMemberDTO, error) {
	sp, _, err := s.loadSpace(ctx, actor, id, true)
	if err != nil {
		return nil, err
	}
	if role == "" {
		role = "viewer"
	}
	if spaceRank(role) == 0 {
		return nil, BadRequest("role must be viewer, editor or manager")
	}
	principal = strings.TrimSpace(principal)
	m := &store.SpaceMember{SpaceID: sp.ID, PrincipalType: typ, Role: role}
	out := &SpaceMemberDTO{Type: typ, Role: role, Principal: principal}
	var added *store.User
	switch typ {
	case "user":
		u, err := s.Store.UserByEmail(ctx, principal)
		if err != nil || u.System {
			return nil, BadRequest("no user with email %s", principal)
		}
		m.Principal = u.ID
		// Groups are left out: only a direct, new membership is news to the user.
		if had, err := s.Store.SpaceRoles(ctx, []string{sp.ID}, u.ID, nil); err == nil && had[sp.ID] == "" {
			added = u
		}
		r := refFor(actor, u)
		out.User, out.Principal = &r, u.Email
	case "group":
		if principal == "" || len(principal) > 128 {
			return nil, BadRequest("invalid group name")
		}
		m.Principal = principal
	default:
		return nil, BadRequest("type must be user or group")
	}
	if err := s.Store.PutSpaceMember(ctx, m); err != nil {
		if errors.Is(err, store.ErrLastManager) {
			return nil, lastManager()
		}
		return nil, err
	}
	s.Audit(ctx, actor, "space.member", "space", sp.ID, sp.Name, map[string]any{"type": typ, "principal": out.Principal, "role": role})
	if added != nil {
		s.notifySpaceMember(ctx, actor, sp, added)
	}
	return out, nil
}

// RemoveSpaceMember removes a member; anyone may also leave a space themselves.
func (s *Service) RemoveSpaceMember(ctx context.Context, actor *Actor, id, typ, principal string) error {
	sp, role, err := s.loadSpace(ctx, actor, id, false)
	if err != nil {
		return err
	}
	if typ == "user" {
		u, err := s.Store.UserByEmail(ctx, principal)
		if err != nil {
			if u, err = s.Store.User(ctx, principal); err != nil {
				return NotFound("member")
			}
		}
		principal = u.ID
	}
	self := typ == "user" && principal == actor.UserID()
	if !self && role != "manager" && !actor.User.IsAdmin() {
		return Forbidden("only the space's managers can do this")
	}
	if err := s.Store.DeleteSpaceMember(ctx, sp.ID, typ, principal); err != nil {
		switch {
		case errors.Is(err, store.ErrLastManager):
			return lastManager()
		case errors.Is(err, store.ErrNotFound):
			return NotFound("member")
		}
		return err
	}
	s.Audit(ctx, actor, "space.unmember", "space", sp.ID, sp.Name, map[string]any{"type": typ, "principal": principal})
	return nil
}

// MoveToSpace puts an artifact in a space ("" takes it out). Moving in needs the artifact's
// owner and an editor of the space; moving out, the owner, a manager of the current space or an admin.
func (s *Service) MoveToSpace(ctx context.Context, actor *Actor, artifactID, spaceID string) (*ArtifactDTO, error) {
	if actor.User == nil {
		return nil, Unauthorized()
	}
	a, err := s.Store.Artifact(ctx, artifactID)
	if err == store.ErrNotFound {
		return nil, NotFound("artifact")
	}
	if err != nil {
		return nil, err
	}
	role, err := s.Role(ctx, a, actor)
	if err != nil {
		return nil, err
	}
	admin := actor.User.IsAdmin()
	if role == "" && !admin {
		return nil, NotFound("artifact")
	}
	if a.DeletedAt > 0 {
		return nil, BadRequest("the artifact is in the trash; restore it first")
	}
	if a.SpaceID == spaceID {
		return s.View(ctx, actor, a)
	}
	if err := s.DemoPublic(a, actor.User); err != nil {
		return nil, err
	}
	owner := role == "owner" || admin
	var to *store.Space
	if spaceID != "" {
		sp, spRole, err := s.loadSpace(ctx, actor, spaceID, false)
		if err != nil {
			return nil, err
		}
		// Admins included: moving in grants the space's members access, so only the owner may.
		if role != "owner" {
			return nil, Forbidden("only the artifact's owner can move it into a space")
		}
		if spaceRank(spRole) < spaceRank("editor") && !admin {
			return nil, Forbidden("moving into this space needs editor access to it")
		}
		to = sp
	} else if !owner {
		if r, err := s.spaceRole(ctx, actor, a.SpaceID); err != nil {
			return nil, err
		} else if r != "manager" {
			return nil, Forbidden("only the owner or a manager of its space can take this artifact out")
		}
	}
	if err := s.Store.SetArtifactSpace(ctx, a.ID, spaceID); err != nil {
		return nil, err
	}
	details := map[string]any{"from": a.SpaceID, "to": spaceID}
	if to != nil {
		details["space"] = to.Name
	}
	s.Audit(ctx, actor, "artifact.space", "artifact", a.ID, a.Title, details)
	s.spaceHook(ctx, actor, a, a.SpaceID, &store.Notification{Kind: "removed"})
	a.SpaceID = spaceID
	d, err := s.View(ctx, actor, a)
	if err == nil {
		s.publish(a.ID, "meta", d.broadcast())
	}
	return d, err
}
