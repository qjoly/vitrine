package app

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/qjoly/vitrine/internal/mail"
	"github.com/qjoly/vitrine/internal/store"
	"github.com/qjoly/vitrine/internal/webhook"
)

// Who hears about what: followers get new threads and versions, thread participants get replies,
// a user added to an artifact or a space gets a notice. The owner follows by default; anyone can
// follow or mute. Nobody is told about their own actions or about what they cannot open.

// NotificationTTL is how long notifications are kept.
const NotificationTTL = 90 * 24 * time.Hour

type NotificationDTO struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Artifact  *NoteRef  `json:"artifact,omitempty"`
	Space     *SpaceRef `json:"space,omitempty"`
	Actor     *UserRef  `json:"actor"`
	CommentID string    `json:"comment_id,omitempty"`
	Version   int       `json:"version,omitempty"`
	Excerpt   string    `json:"excerpt"`
	URL       string    `json:"url"`
	CreatedAt string    `json:"created_at"`
	Read      bool      `json:"read"`
}

type NoteRef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Icon  string `json:"icon"`
}

type NotifyPrefs struct {
	Email            bool          `json:"email"`
	EmailAvailable   bool          `json:"email_available"`
	Digest           bool          `json:"digest"`
	DigestAvailable  bool          `json:"digest_available"`
	DigestSchedule   string        `json:"digest_schedule"`
	Webhook          *WebhookPrefs `json:"webhook"` // null when none is set
	WebhookAvailable bool          `json:"webhook_available"`
}

type WebhookPrefs struct {
	URL    string  `json:"url"`
	Format string  `json:"format"`
	Secret string  `json:"secret"` // signs each body: X-Vitrine-Signature
	Status string  `json:"status"` // last delivery
	At     *string `json:"at"`
}

// PrefsInput changes only the fields given; an empty webhook_url removes the webhook.
type PrefsInput struct {
	Email         *bool   `json:"email"`
	Digest        *bool   `json:"digest"`
	WebhookURL    *string `json:"webhook_url"`
	WebhookFormat *string `json:"webhook_format"`
}

// UseWebhooks enables notification webhooks and records each delivery's result.
func (s *Service) UseWebhooks(h *webhook.Sender) {
	h.OnResult = func(t webhook.Target, status string) {
		var err error
		if t.SpaceID != "" {
			err = s.Store.SetSpaceWebhookStatus(context.Background(), t.SpaceID, status)
		} else {
			err = s.Store.SetWebhookStatus(context.Background(), t.UserID, status)
		}
		if err != nil {
			s.Log.Warn("webhook status", "err", err)
		}
	}
	s.Hooks = h
}

func (s *Service) webhooksFor(u *store.User) bool { return s.Hooks != nil && !u.IsGuest() }

// following resolves a user's follow state from their explicit choice.
func following(a *store.Artifact, userID string, on, set bool) bool {
	if set {
		return on
	}
	return a.OwnerID == userID
}

func (s *Service) Following(ctx context.Context, actor *Actor, id string) (bool, error) {
	if actor.User == nil {
		return false, Unauthorized()
	}
	a, _, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return false, err
	}
	on, set, err := s.Store.Follow(ctx, actor.User.ID, a.ID)
	return following(a, actor.User.ID, on, set), err
}

func (s *Service) SetFollowing(ctx context.Context, actor *Actor, id string, on bool) error {
	if actor.User == nil {
		return Unauthorized()
	}
	a, _, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return err
	}
	return s.Store.SetFollow(ctx, actor.User.ID, a.ID, on)
}

func (s *Service) NotifyPrefs(ctx context.Context, actor *Actor) (*NotifyPrefs, error) {
	if actor.User == nil {
		return nil, Unauthorized()
	}
	p, err := s.Store.NotifyPrefs(ctx, actor.User.ID)
	if err != nil {
		return nil, err
	}
	out := &NotifyPrefs{Email: p.Email, EmailAvailable: s.Mail != nil, Digest: p.Digest, DigestAvailable: s.DigestAvailable(),
		WebhookAvailable: s.webhooksFor(actor.User)}
	if out.DigestAvailable {
		out.DigestSchedule = s.Cfg.Digest.String()
	}
	if p.WebhookURL != "" {
		out.Webhook = &WebhookPrefs{URL: p.WebhookURL, Format: p.WebhookFormat, Secret: p.WebhookSecret, Status: p.WebhookStatus, At: tsPtr(p.WebhookAt)}
	}
	return out, nil
}

func (s *Service) SetNotifyPrefs(ctx context.Context, actor *Actor, in PrefsInput) (*NotifyPrefs, error) {
	if actor.User == nil {
		return nil, Unauthorized()
	}
	p, err := s.Store.NotifyPrefs(ctx, actor.User.ID)
	if err != nil {
		return nil, err
	}
	if in.Email != nil {
		p.Email = *in.Email
	}
	if in.Digest != nil {
		p.Digest = *in.Digest
	}
	if in.WebhookURL != nil || in.WebhookFormat != nil {
		if !s.webhooksFor(actor.User) {
			return nil, Forbidden("webhooks are not available on this account")
		}
		u, f := p.WebhookURL, p.WebhookFormat
		if in.WebhookURL != nil {
			u = strings.TrimSpace(*in.WebhookURL)
		}
		if in.WebhookFormat != nil {
			f = *in.WebhookFormat
		}
		if f == "" {
			f = webhook.JSON
		}
		if u == "" {
			p.WebhookURL, p.WebhookFormat, p.WebhookSecret, p.WebhookStatus, p.WebhookAt = "", "", "", "", 0
		} else {
			if err := s.checkWebhook(u, f); err != nil {
				return nil, err
			}
			if u != p.WebhookURL {
				p.WebhookStatus, p.WebhookAt = "", 0
			}
			p.WebhookURL, p.WebhookFormat = u, f
			if p.WebhookSecret == "" {
				p.WebhookSecret = store.NewID(32)
			}
		}
	}
	if err := s.Store.SaveNotifyPrefs(ctx, actor.User.ID, p); err != nil {
		return nil, err
	}
	if in.WebhookURL != nil {
		s.Audit(ctx, actor, "user.webhook", "user", actor.User.ID, actor.User.Email, map[string]any{"set": p.WebhookURL != ""})
	}
	return s.NotifyPrefs(ctx, actor)
}

// checkWebhook validates a webhook URL and format before they are saved.
func (s *Service) checkWebhook(u, f string) error {
	switch {
	case len(u) > 2000:
		return BadRequest("the webhook URL is too long")
	case !webhook.ValidFormat(f):
		return BadRequest("format must be chat, discord, text or json")
	}
	if err := webhook.CheckURL(u, s.Hooks.AllowsPrivate()); err != nil {
		return BadRequest("%v", err)
	}
	return nil
}

// TestWebhook sends a sample event now and records how it went.
func (s *Service) TestWebhook(ctx context.Context, actor *Actor) (string, error) {
	if actor.User == nil {
		return "", Unauthorized()
	}
	if !s.webhooksFor(actor.User) {
		return "", Forbidden("webhooks are not available on this account")
	}
	p, err := s.Store.NotifyPrefs(ctx, actor.User.ID)
	if err != nil {
		return "", err
	}
	if p.WebhookURL == "" {
		return "", BadRequest("set a webhook URL first")
	}
	e := webhook.Event{Kind: "test", Title: "Test from " + s.Settings(ctx).InstanceName + ": webhooks work",
		URL: s.Cfg.PublicURL.String() + "/settings/notifications", Artifact: map[string]any{}, CreatedAt: ts(store.Now())}
	code, err := s.Hooks.Deliver(ctx, webhook.Target{UserID: actor.User.ID, URL: p.WebhookURL, Format: p.WebhookFormat, Secret: p.WebhookSecret}, e)
	status := webhook.Status(code, err)
	if err := s.Store.SetWebhookStatus(ctx, actor.User.ID, status); err != nil {
		return "", err
	}
	return status, nil
}

// Notifications lists the actor's latest notifications on artifacts they can still open.
func (s *Service) Notifications(ctx context.Context, actor *Actor, unread bool, limit int) ([]*NotificationDTO, int, error) {
	if actor.User == nil {
		return nil, 0, Unauthorized()
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	list, err := s.visibleNotifications(ctx, actor, unread, limit)
	if err != nil {
		return nil, 0, err
	}
	count, err := s.UnreadNotifications(ctx, actor)
	if err != nil {
		return nil, 0, err
	}
	var uids, sids []string
	arts := map[string]*store.Artifact{}
	for _, n := range list {
		uids = append(uids, n.ActorID)
		if n.SpaceID != "" {
			sids = append(sids, n.SpaceID)
			continue
		}
		if arts[n.ArtifactID] == nil {
			if a, err := s.Store.Artifact(ctx, n.ArtifactID); err == nil {
				arts[n.ArtifactID] = a
			}
		}
	}
	users, err := s.Store.UsersByIDs(ctx, uids)
	if err != nil {
		return nil, 0, err
	}
	spaces, err := s.Store.SpacesByIDs(ctx, sids)
	if err != nil {
		return nil, 0, err
	}
	out := make([]*NotificationDTO, 0, len(list))
	for _, n := range list {
		d := &NotificationDTO{ID: n.ID, Kind: n.Kind, Excerpt: n.Excerpt, URL: s.notificationURL(n), CreatedAt: ts(n.CreatedAt), Read: n.ReadAt > 0}
		if n.SpaceID != "" {
			sp := spaces[n.SpaceID]
			if sp == nil {
				continue
			}
			d.Space = &SpaceRef{ID: sp.ID, Name: sp.Name}
		} else {
			a := arts[n.ArtifactID]
			if a == nil {
				continue
			}
			d.Artifact = &NoteRef{ID: a.ID, Title: a.Title, Icon: a.Icon}
		}
		if u := users[n.ActorID]; u != nil {
			r := refFor(actor, u)
			d.Actor = &r
		}
		switch n.Kind {
		case "comment", "reply":
			d.CommentID = n.Ref
		case "version":
			d.Version, _ = strconv.Atoi(n.Ref)
		}
		out = append(out, d)
	}
	return out, count, nil
}

// visibleNotifications drops notifications on artifacts the actor can no longer open, and on
// spaces they have left.
func (s *Service) visibleNotifications(ctx context.Context, actor *Actor, unread bool, limit int) ([]*store.Notification, error) {
	list, err := s.Store.Notifications(ctx, actor.User.ID, unread, limit)
	if err != nil {
		return nil, err
	}
	open := map[string]bool{}
	out := list[:0]
	for _, n := range list {
		key := n.ArtifactID
		if n.SpaceID != "" {
			key = "space:" + n.SpaceID
		}
		ok, seen := open[key]
		if !seen {
			if n.SpaceID != "" {
				role, _ := s.spaceRole(ctx, actor, n.SpaceID)
				ok = role != ""
			} else if a, err := s.Store.Artifact(ctx, n.ArtifactID); err == nil {
				role, _ := s.Role(ctx, a, actor)
				ok = role != ""
			}
			open[key] = ok
		}
		if ok {
			out = append(out, n)
		}
	}
	return out, nil
}

// UnreadNotifications counts unread notifications, up to 100.
func (s *Service) UnreadNotifications(ctx context.Context, actor *Actor) (int, error) {
	if actor.User == nil {
		return 0, Unauthorized()
	}
	list, err := s.visibleNotifications(ctx, actor, true, 100)
	return len(list), err
}

// MarkNotificationsRead marks some, or all when ids is empty, as read.
func (s *Service) MarkNotificationsRead(ctx context.Context, actor *Actor, ids []string) error {
	if actor.User == nil {
		return Unauthorized()
	}
	if len(ids) > 100 {
		return BadRequest("at most 100 ids")
	}
	return s.Store.MarkNotificationsRead(ctx, actor.User.ID, ids)
}

func (s *Service) notificationURL(n *store.Notification) string {
	if n.SpaceID != "" {
		return s.Cfg.PublicURL.String() + "/s/" + n.SpaceID
	}
	u := s.ArtifactURL(n.ArtifactID)
	if n.Kind == "comment" || n.Kind == "reply" {
		u += "?panel=comments"
	}
	return u
}

// notifyComment tells followers about a new thread, and participants and followers about a reply.
func (s *Service) notifyComment(ctx context.Context, actor *Actor, a *store.Artifact, c *store.Comment) {
	kind := "comment"
	var participants []string
	if c.ParentID != "" {
		kind = "reply"
		all, err := s.Store.Comments(ctx, a.ID)
		if err != nil {
			s.Log.Warn("notify", "err", err)
			return
		}
		for _, x := range all {
			if x.ID == c.ParentID || x.ParentID == c.ParentID {
				participants = append(participants, x.AuthorID)
			}
		}
	}
	n := &store.Notification{Kind: kind, Ref: c.ID, Excerpt: excerpt(c.Body)}
	s.spaceHook(ctx, actor, a, a.SpaceID, n)
	s.notify(ctx, actor, a, n, participants, false)
}

func (s *Service) notifyVersion(ctx context.Context, actor *Actor, a *store.Artifact, v *store.Version) {
	n := &store.Notification{Kind: "version", Ref: strconv.Itoa(v.Number), Excerpt: excerpt(v.Message)}
	// The space hears about a page's first version too: that is how it learns of a new page.
	s.spaceHook(ctx, actor, a, a.SpaceID, n)
	if v.Number <= 1 {
		return
	}
	s.notify(ctx, actor, a, n, nil, true)
}

func (s *Service) notifyShare(ctx context.Context, actor *Actor, a *store.Artifact, userID string) {
	s.deliver(ctx, actor, a, &store.Notification{Kind: "share"}, []string{userID}, false)
}

// notifySpaceMember tells a user they were added to a space.
func (s *Service) notifySpaceMember(ctx context.Context, actor *Actor, sp *store.Space, u *store.User) {
	if u.ID == actor.UserID() || u.Disabled || u.System {
		return
	}
	n := &store.Notification{Kind: "space", UserID: u.ID, SpaceID: sp.ID, ActorID: actor.UserID(), Excerpt: excerpt(sp.Description)}
	if _, err := s.Store.AddNotification(ctx, n, false); err != nil {
		s.Log.Warn("notify", "err", err)
		return
	}
	s.send(ctx, actor, sp.Name, nil, u, n)
}

// notify sends n to followers plus extra (unless they muted the artifact).
func (s *Service) notify(ctx context.Context, actor *Actor, a *store.Artifact, n *store.Notification, extra []string, coalesce bool) {
	follows, err := s.Store.Follows(ctx, a.ID)
	if err != nil {
		s.Log.Warn("notify", "err", err)
		return
	}
	var to []string
	if on, set := follows[a.OwnerID]; following(a, a.OwnerID, on, set) {
		to = append(to, a.OwnerID)
	}
	for uid, on := range follows {
		if on {
			to = append(to, uid)
		}
	}
	for _, uid := range extra {
		if on, set := follows[uid]; !set || on {
			to = append(to, uid)
		}
	}
	s.deliver(ctx, actor, a, n, to, coalesce)
}

// deliver stores n for each recipient who can open the artifact, and emails new ones.
func (s *Service) deliver(ctx context.Context, actor *Actor, a *store.Artifact, n *store.Notification, to []string, coalesce bool) {
	users, err := s.Store.UsersByIDs(ctx, to)
	if err != nil {
		s.Log.Warn("notify", "err", err)
		return
	}
	for _, u := range users {
		if u.ID == actor.UserID() || u.Disabled || u.System {
			continue
		}
		if role, _ := s.Role(ctx, a, &Actor{User: u}); role == "" {
			continue
		}
		x := *n
		x.UserID, x.ArtifactID, x.ActorID = u.ID, a.ID, actor.UserID()
		created, err := s.Store.AddNotification(ctx, &x, coalesce)
		if err != nil {
			s.Log.Warn("notify", "err", err)
			continue
		}
		if created {
			s.send(ctx, actor, a.Title, a, u, &x)
		}
	}
}

// send emails and posts a new notification as the user's preferences say; a is nil for spaces.
func (s *Service) send(ctx context.Context, actor *Actor, title string, a *store.Artifact, u *store.User, n *store.Notification) {
	p, err := s.Store.NotifyPrefs(ctx, u.ID)
	if err != nil {
		s.Log.Warn("notify", "err", err)
		return
	}
	if p.Email {
		s.email(ctx, actor, title, u, n)
	}
	if p.WebhookURL != "" && s.webhooksFor(u) {
		s.hook(actor, title, a, u, p, n)
	}
}

func (s *Service) email(ctx context.Context, actor *Actor, title string, to *store.User, n *store.Notification) {
	if s.Mail == nil || to.Email == "" {
		return
	}
	st := s.Settings(ctx)
	e := summary(actor, title, n)
	e.Instance, e.Accent, e.LogoURL = st.InstanceName, st.AccentColor, st.LogoURL
	e.Excerpt, e.URL = n.Excerpt, s.notificationURL(n)
	e.SettingsURL = s.Cfg.PublicURL.String() + "/settings/notifications"
	e.Action, e.Reason = "Open the page", "You follow this page. Unfollow from its menu."
	switch n.Kind {
	case "comment", "reply":
		e.Action = "View the comment"
	case "share":
		e.Reason = e.Actor + " shared this page with you."
	case "space":
		e.Action, e.Reason = "Open the space", e.Actor+" added you to this space."
	}
	m, err := e.Message(to.Email)
	if err != nil {
		s.Log.Warn("render mail", "err", err)
		return
	}
	s.Mail.Send(m)
}

// summary splits what happened into its parts, e.g. "Bob" "commented on" "Plan".
func summary(actor *Actor, title string, n *store.Notification) mail.Notification {
	who := "Someone"
	if actor.User != nil {
		who = actor.User.Name
		if who == "" {
			who = actor.User.Email
		}
	}
	e := mail.Notification{Actor: who, Artifact: title}
	switch n.Kind {
	case "comment":
		e.Verb = "commented on"
	case "reply":
		e.Verb = "replied on"
	case "version":
		e.Verb = "published version " + n.Ref + " of"
	case "share":
		e.Verb, e.Suffix = "shared", "with you"
	case "space":
		e.Verb, e.Suffix = "added you to", "space"
	case "removed":
		e.Verb, e.Suffix = "removed", "from the space"
	}
	return e
}

// headline says what happened in one line, e.g. "Bob commented on Plan".
func headline(actor *Actor, title string, n *store.Notification) string {
	return summary(actor, title, n).Headline()
}

func (s *Service) hook(actor *Actor, title string, a *store.Artifact, to *store.User, p *store.Prefs, n *store.Notification) {
	e := webhook.Event{Kind: n.Kind, Title: headline(actor, title, n), Excerpt: n.Excerpt, URL: s.notificationURL(n), CreatedAt: ts(n.CreatedAt)}
	if a != nil {
		e.Artifact = map[string]any{"id": a.ID, "title": a.Title, "url": s.ArtifactURL(a.ID)}
	} else {
		e.Space = map[string]any{"id": n.SpaceID, "name": title, "url": s.notificationURL(n)}
	}
	if actor.User != nil {
		e.Actor = map[string]any{"id": actor.User.ID, "name": actor.User.Name}
	}
	switch n.Kind {
	case "comment", "reply":
		e.CommentID = n.Ref
	case "version":
		e.Version, _ = strconv.Atoi(n.Ref)
	}
	s.Hooks.Send(webhook.Target{UserID: to.ID, URL: p.WebhookURL, Format: p.WebhookFormat, Secret: p.WebhookSecret}, e)
}

func excerpt(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return clip(s, 280)
}
