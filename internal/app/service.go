// Package app holds Vitrine's business logic, shared by the REST API and the
// MCP server: permissions, versioning, comments, storage, audit and events.
package app

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/qjoly/vitrine/internal/config"
	"github.com/qjoly/vitrine/internal/events"
	"github.com/qjoly/vitrine/internal/mail"
	"github.com/qjoly/vitrine/internal/store"
	"github.com/qjoly/vitrine/internal/webhook"
)

type Service struct {
	Cfg    *config.Config
	Store  *store.Store
	Events *events.Broker
	Mail   mail.Sender     // nil: no notification emails
	Hooks  *webhook.Sender // nil: no notification webhooks
	Log    *slog.Logger
	Secret []byte

	settingsMu sync.Mutex
	settings   *Settings
	settingsAt time.Time

	live liveHub
}

// Actor is whoever performs an operation.
type Actor struct {
	User   *store.User // nil when anonymous
	Via    string      // web | mcp | api | cli
	Client string      // e.g. "Claude Code"
	IP     string
}

func (a *Actor) UserID() string {
	if a == nil || a.User == nil {
		return ""
	}
	return a.User.ID
}

func rank(role string) int {
	switch role {
	case "owner":
		return 3
	case "editor":
		return 2
	case "viewer":
		return 1
	}
	return 0
}

// Role returns the actor's role on an artifact ("" when none).
func (s *Service) Role(ctx context.Context, a *store.Artifact, actor *Actor) (string, error) {
	u := actor.User
	if u != nil && a.OwnerID == u.ID {
		return "owner", nil
	}
	// Admins curate the built-in templates owned by the system user.
	if u != nil && u.Role == "admin" && a.IsTemplate {
		if sys, err := s.Store.SystemUser(ctx); err == nil && sys.ID == a.OwnerID {
			return "owner", nil
		}
	}
	if a.DeletedAt > 0 {
		return "", nil
	}
	if u != nil {
		roles, err := s.memberRoles(ctx, []string{a.ID}, u)
		if err != nil {
			return "", err
		}
		if r := roles[a.ID]; r != "" {
			return r, nil
		}
		if !u.IsGuest() && (a.Visibility == "org" || a.Visibility == "public") {
			return "viewer", nil
		}
	}
	if a.Visibility == "public" && s.publicOpen(ctx) {
		return "viewer", nil
	}
	return "", nil
}

// Load fetches an artifact the actor may access with at least the `need` role.
func (s *Service) Load(ctx context.Context, actor *Actor, id, need string) (*store.Artifact, string, error) {
	a, err := s.Store.Artifact(ctx, id)
	if err == store.ErrNotFound {
		// Signed out, unknown ids look like private ones.
		if actor.User == nil {
			return nil, "", Unauthorized()
		}
		return nil, "", NotFound("artifact")
	}
	if err != nil {
		return nil, "", err
	}
	role, err := s.Role(ctx, a, actor)
	if err != nil {
		return nil, "", err
	}
	if role == "" {
		if actor.User == nil {
			return nil, "", Unauthorized()
		}
		return nil, "", NotFound("artifact")
	}
	if rank(role) < rank(need) {
		return nil, role, Forbidden("this action needs %s access", need)
	}
	if rank(need) > rank("viewer") {
		if err := s.DemoPublic(a, actor.User); err != nil {
			return nil, role, err
		}
	}
	return a, role, nil
}

func (s *Service) ArtifactURL(id string) string { return s.Cfg.PublicURL.String() + "/a/" + id }

// Views builds API representations for a batch of artifacts.
func (s *Service) Views(ctx context.Context, actor *Actor, arts []*store.Artifact) ([]*ArtifactDTO, error) {
	out := make([]*ArtifactDTO, 0, len(arts))
	if len(arts) == 0 {
		return out, nil
	}
	ids := make([]string, len(arts))
	var vids, uids []string
	for i, a := range arts {
		ids[i] = a.ID
		vids = append(vids, a.CurrentVersionID)
		uids = append(uids, a.OwnerID)
	}
	versions, err := s.Store.VersionsByIDs(ctx, vids)
	if err != nil {
		return nil, err
	}
	for _, v := range versions {
		uids = append(uids, v.AuthorID)
	}
	users, err := s.Store.UsersByIDs(ctx, uids)
	if err != nil {
		return nil, err
	}
	favs, err := s.Store.Favorites(ctx, actor.UserID(), ids)
	if err != nil {
		return nil, err
	}
	counts, err := s.Store.OpenCommentCounts(ctx, ids)
	if err != nil {
		return nil, err
	}
	viewers, err := s.Store.ViewerCounts(ctx, ids)
	if err != nil {
		return nil, err
	}
	roles := map[string]string{}
	if actor.User != nil {
		if roles, err = s.memberRoles(ctx, ids, actor.User); err != nil {
			return nil, err
		}
	}
	spaces, err := s.visibleSpaces(ctx, actor, arts)
	if err != nil {
		return nil, err
	}
	for _, a := range arts {
		role := roles[a.ID]
		switch {
		case actor.User != nil && a.OwnerID == actor.User.ID:
			role = "owner"
		case role == "" && !actor.User.IsGuest() && (a.Visibility == "org" || a.Visibility == "public"):
			role = "viewer"
		case role == "" && a.Visibility == "public":
			role = "viewer"
		}
		d := &ArtifactDTO{
			ID: a.ID, Title: a.Title, Description: a.Description, Icon: a.Icon, Tags: a.Tags,
			Visibility: a.Visibility, IsTemplate: a.IsTemplate, Kind: a.Kind, Owner: refFor(actor, users[a.OwnerID]), Role: role,
			VersionCount: a.VersionCount, Favorite: favs[a.ID], CommentCount: counts[a.ID],
			CreatedAt: ts(a.CreatedAt), UpdatedAt: ts(a.UpdatedAt), DeletedAt: tsPtr(a.DeletedAt), URL: s.ArtifactURL(a.ID),
			ReadOnly: s.DemoPublic(a, actor.User) != nil,
		}
		if sp := spaces[a.SpaceID]; sp != nil {
			d.Space = &SpaceRef{ID: sp.ID, Name: sp.Name}
		}
		if v := versions[a.CurrentVersionID]; v != nil {
			d.Version = versionView(v, refFor(actor, users[v.AuthorID]))
		}
		if rank(role) >= rank("editor") {
			n := viewers[a.ID]
			d.ViewerCount = &n
		}
		if a.ForkedFrom != "" {
			// The source's title only shows to those who may still open it.
			if src, err := s.Store.Artifact(ctx, a.ForkedFrom); err == nil {
				if r, _ := s.Role(ctx, src, actor); r != "" {
					d.ForkedFrom = &ArtifactRef{ID: src.ID, Title: src.Title}
				}
			}
		}
		out = append(out, d)
	}
	return out, nil
}

func (s *Service) View(ctx context.Context, actor *Actor, a *store.Artifact) (*ArtifactDTO, error) {
	v, err := s.Views(ctx, actor, []*store.Artifact{a})
	if err != nil {
		return nil, err
	}
	return v[0], nil
}

// Audit records an action; failures are logged, never returned.
func (s *Service) Audit(ctx context.Context, actor *Actor, action, targetType, targetID, label string, details map[string]any) {
	e := &store.AuditEntry{ActorID: actor.UserID(), Action: action, TargetType: targetType, TargetID: targetID, TargetLabel: label, Details: details}
	if actor != nil {
		e.IP = actor.IP
		if actor.Via != "" && actor.Via != "web" {
			if e.Details == nil {
				e.Details = map[string]any{}
			}
			e.Details["via"] = actor.Via
			if actor.Client != "" {
				e.Details["client"] = actor.Client
			}
		}
	}
	if err := s.Store.Audit(ctx, e); err != nil {
		s.Log.Error("audit", "err", err)
	}
}

func Topic(artifactID string) string { return "artifact:" + artifactID }

func (s *Service) publish(artifactID, typ string, data any) {
	s.Events.Publish(Topic(artifactID), events.Event{Type: typ, Data: data})
}

func normalizeTags(tags []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, t := range tags {
		t = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(t, "#")))
		if t == "" || len(t) > 32 || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
		if len(out) == 12 {
			break
		}
	}
	return out
}
