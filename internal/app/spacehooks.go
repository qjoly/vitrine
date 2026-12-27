package app

import (
	"context"
	"strconv"
	"strings"

	"github.com/qjoly/vitrine/internal/store"
	"github.com/qjoly/vitrine/internal/webhook"
)

// A space's webhook hears every version, comment and reply on the space's pages, whoever follows
// them and whoever acted, and "removed" when a page goes to the trash or leaves the space. Only
// its managers (and admins) see or change it: they can open every page of the space anyway.

// SpaceWebhookDTO is null in webhook when the space has none.
type SpaceWebhookDTO struct {
	Webhook   *WebhookPrefs `json:"webhook"`
	Available bool          `json:"available"`
}

func (s *Service) SpaceWebhook(ctx context.Context, actor *Actor, id string) (*SpaceWebhookDTO, error) {
	sp, _, err := s.loadSpace(ctx, actor, id, true)
	if err != nil {
		return nil, err
	}
	out := &SpaceWebhookDTO{Available: s.Hooks != nil}
	h, err := s.Store.SpaceWebhook(ctx, sp.ID)
	if err == store.ErrNotFound {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	out.Webhook = &WebhookPrefs{URL: h.URL, Format: h.Format, Secret: h.Secret, Status: h.Status, At: tsPtr(h.At)}
	return out, nil
}

// SetSpaceWebhook saves the space's webhook; an empty URL removes it. The secret is kept across changes.
func (s *Service) SetSpaceWebhook(ctx context.Context, actor *Actor, id, u, f string) (*SpaceWebhookDTO, error) {
	sp, _, err := s.loadSpace(ctx, actor, id, true)
	if err != nil {
		return nil, err
	}
	if s.Hooks == nil {
		return nil, Forbidden("webhooks are not available on this instance")
	}
	u = strings.TrimSpace(u)
	if u == "" {
		if err := s.Store.DeleteSpaceWebhook(ctx, sp.ID); err != nil {
			return nil, err
		}
	} else {
		if f == "" {
			f = webhook.JSON
		}
		if err := s.checkWebhook(u, f); err != nil {
			return nil, err
		}
		h, err := s.Store.SpaceWebhook(ctx, sp.ID)
		if err == store.ErrNotFound {
			h, err = &store.SpaceWebhook{Secret: store.NewID(32)}, nil
		}
		if err != nil {
			return nil, err
		}
		if u != h.URL {
			h.Status, h.At = "", 0
		}
		h.URL, h.Format = u, f
		if err := s.Store.SaveSpaceWebhook(ctx, sp.ID, h); err != nil {
			return nil, err
		}
	}
	s.Audit(ctx, actor, "space.webhook", "space", sp.ID, sp.Name, map[string]any{"set": u != ""})
	return s.SpaceWebhook(ctx, actor, sp.ID)
}

// TestSpaceWebhook sends a sample event now and records how it went.
func (s *Service) TestSpaceWebhook(ctx context.Context, actor *Actor, id string) (string, error) {
	sp, _, err := s.loadSpace(ctx, actor, id, true)
	if err != nil {
		return "", err
	}
	if s.Hooks == nil {
		return "", Forbidden("webhooks are not available on this instance")
	}
	h, err := s.Store.SpaceWebhook(ctx, sp.ID)
	if err == store.ErrNotFound {
		return "", BadRequest("set a webhook URL first")
	}
	if err != nil {
		return "", err
	}
	url := s.Cfg.PublicURL.String() + "/s/" + sp.ID
	e := webhook.Event{Kind: "test", Title: "Test from " + s.Settings(ctx).InstanceName + ": webhooks for " + sp.Name + " work",
		URL: url, Space: map[string]any{"id": sp.ID, "name": sp.Name, "url": url}, CreatedAt: ts(store.Now())}
	code, err := s.Hooks.Deliver(ctx, webhook.Target{SpaceID: sp.ID, URL: h.URL, Format: h.Format, Secret: h.Secret}, e)
	status := webhook.Status(code, err)
	if err := s.Store.SetSpaceWebhookStatus(ctx, sp.ID, status); err != nil {
		return "", err
	}
	return status, nil
}

// spaceHook posts n about artifact a to the webhook of spaceID, if it has one.
func (s *Service) spaceHook(ctx context.Context, actor *Actor, a *store.Artifact, spaceID string, n *store.Notification) {
	if s.Hooks == nil || spaceID == "" {
		return
	}
	h, err := s.Store.SpaceWebhook(ctx, spaceID)
	if err != nil {
		if err != store.ErrNotFound {
			s.Log.Warn("space webhook", "err", err)
		}
		return
	}
	sp, err := s.Store.Space(ctx, spaceID)
	if err != nil {
		s.Log.Warn("space webhook", "err", err)
		return
	}
	x := *n
	x.ArtifactID, x.CreatedAt = a.ID, store.Now()
	spaceURL := s.Cfg.PublicURL.String() + "/s/" + sp.ID
	e := webhook.Event{Kind: x.Kind, Title: headline(actor, a.Title, &x), Excerpt: x.Excerpt, URL: s.notificationURL(&x), CreatedAt: ts(x.CreatedAt),
		Artifact: map[string]any{"id": a.ID, "title": a.Title, "url": s.ArtifactURL(a.ID)},
		Space:    map[string]any{"id": sp.ID, "name": sp.Name, "url": spaceURL}}
	if actor.User != nil {
		e.Actor = map[string]any{"id": actor.User.ID, "name": actor.User.Name}
	}
	switch x.Kind {
	case "comment", "reply":
		e.CommentID = x.Ref
	case "version":
		e.Version, _ = strconv.Atoi(x.Ref)
	}
	s.Hooks.Send(webhook.Target{SpaceID: sp.ID, URL: h.URL, Format: h.Format, Secret: h.Secret}, e)
}
