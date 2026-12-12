package app

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/qjoly/vitrine/internal/mail"
	"github.com/qjoly/vitrine/internal/store"
)

// The weekly digest tells each person about new pages by others that they can open, and about
// new viewers and comments on their own pages. An artifact is listed only when it is in the
// reader's artifact list and Role grants them access, so the email never shows more than the app.

const (
	digestWeekKey = "digest_week" // last ISO week sent, e.g. "2026-W50"
	digestMax     = 6             // pages per section
	digestSpan    = 7 * 24 * time.Hour
)

// DigestAvailable reports whether weekly digests are sent on this instance.
func (s *Service) DigestAvailable() bool { return s.Mail != nil && !s.Cfg.Digest.Off }

// DigestLoop sends the weekly digest when it is due; the week is claimed in the database first,
// so restarts and replicas send it once.
func (s *Service) DigestLoop(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		s.digestTick(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// digestTick sends this week's digests when their time has come, up to a day late (after downtime).
func (s *Service) digestTick(ctx context.Context, now time.Time) bool {
	at := s.Cfg.Digest.In(now)
	if now.Before(at) || now.Sub(at) >= 24*time.Hour {
		return false
	}
	y, w := at.ISOWeek()
	key := fmt.Sprintf("%04d-W%02d", y, w)
	won, err := s.Store.ClaimSetting(ctx, digestWeekKey, key)
	if err != nil {
		s.Log.Warn("digest claim", "err", err)
	}
	if !won {
		return false
	}
	n, err := s.SendDigests(ctx, at.Add(-digestSpan), at)
	if err != nil {
		s.Log.Warn("weekly digest", "week", key, "sent", n, "err", err)
	} else {
		s.Log.Info("weekly digest", "week", key, "sent", n)
	}
	return true
}

// SendDigests emails the digest for [since, until) to everyone who wants it and has something to read.
func (s *Service) SendDigests(ctx context.Context, since, until time.Time) (int, error) {
	users, err := s.Store.ListUsers(ctx, "", math.MaxInt32)
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, u := range users {
		if u.Disabled || u.System || u.Email == "" {
			continue
		}
		p, err := s.Store.NotifyPrefs(ctx, u.ID)
		if err != nil || !p.Digest {
			continue
		}
		ok, err := s.sendDigest(ctx, u, since, until)
		if ctx.Err() != nil {
			return sent, ctx.Err()
		}
		if err != nil {
			s.Log.Warn("digest", "user", u.ID, "err", err)
		}
		if ok {
			sent++
		}
	}
	return sent, nil
}

// SendDigestNow emails the actor their digest for the last seven days, so they can see what it looks like.
func (s *Service) SendDigestNow(ctx context.Context, actor *Actor) (bool, error) {
	if actor.User == nil {
		return false, Unauthorized()
	}
	if !s.DigestAvailable() {
		return false, BadRequest("the weekly digest is not enabled on this instance")
	}
	now := time.Now()
	return s.sendDigest(ctx, actor.User, now.Add(-digestSpan), now)
}

func (s *Service) sendDigest(ctx context.Context, u *store.User, since, until time.Time) (bool, error) {
	d, err := s.Digest(ctx, u, since, until)
	if err != nil || d.Empty() {
		return false, err
	}
	m, err := d.Message(u.Email)
	if err == nil {
		err = s.queueMail(ctx, m)
	}
	return err == nil, err
}

// queueMail waits for room in the mail queue when the sender allows it, so a batch is not dropped.
func (s *Service) queueMail(ctx context.Context, m mail.Message) error {
	if q, ok := s.Mail.(interface {
		Queue(context.Context, mail.Message) error
	}); ok {
		return q.Queue(ctx, m)
	}
	s.Mail.Send(m)
	return nil
}

// Digest gathers u's digest for [since, until).
func (s *Service) Digest(ctx context.Context, u *store.User, since, until time.Time) (mail.Digest, error) {
	st := s.Settings(ctx)
	base := s.Cfg.PublicURL.String()
	d := mail.Digest{
		Instance: st.InstanceName, Accent: st.AccentColor, LogoURL: st.LogoURL,
		Period: since.UTC().Format("Jan 2") + " – " + until.UTC().Format("Jan 2"),
		URL:    base, Day: s.Cfg.Digest.Weekday.String(), SettingsURL: base + "/settings/notifications",
	}
	reader := &Actor{User: u}
	from, to := since.UnixMilli(), until.UnixMilli()

	fresh, err := s.newForDigest(ctx, reader, from, to)
	if err != nil {
		return d, err
	}
	ids, owners := make([]string, len(fresh)), make([]string, len(fresh))
	for i, a := range fresh {
		ids[i], owners[i] = a.ID, a.OwnerID
	}
	viewers, err := s.Store.ViewerCounts(ctx, ids)
	if err != nil {
		return d, err
	}
	users, err := s.Store.UsersByIDs(ctx, owners)
	if err != nil {
		return d, err
	}
	slices.SortStableFunc(fresh, func(a, b *store.Artifact) int {
		return cmp.Or(cmp.Compare(viewers[b.ID], viewers[a.ID]), cmp.Compare(b.CreatedAt, a.CreatedAt))
	})
	if len(fresh) > digestMax {
		d.MoreNew, fresh = len(fresh)-digestMax, fresh[:digestMax]
	}
	for _, a := range fresh {
		d.New = append(d.New, mail.DigestPage{Title: a.Title, Icon: a.Icon, URL: s.ArtifactURL(a.ID),
			Owner: refFor(reader, users[a.OwnerID]).Name, Description: teaser(a.Description), Viewers: viewers[a.ID]})
	}

	acts, err := s.Store.OwnerActivity(ctx, u.ID, from, to)
	if err != nil {
		return d, err
	}
	slices.SortStableFunc(acts, func(a, b store.Activity) int {
		return cmp.Compare(b.NewViewers+b.NewComments, a.NewViewers+a.NewComments)
	})
	for _, x := range acts {
		if len(d.Yours) == digestMax {
			break
		}
		a, err := s.Store.Artifact(ctx, x.ArtifactID)
		if err != nil {
			continue
		}
		if ok, err := s.canOpen(ctx, reader, a); err != nil || !ok {
			continue
		}
		d.Yours = append(d.Yours, mail.DigestPage{Title: a.Title, Icon: a.Icon, URL: s.ArtifactURL(a.ID),
			NewViewers: x.NewViewers, NewComments: x.NewComments})
	}
	return d, nil
}

// newForDigest lists live, non-template artifacts by others created in [from, to) that reader can
// open: candidates come from the reader's own artifact list, then must pass Role as well.
func (s *Service) newForDigest(ctx context.Context, reader *Actor, from, to int64) ([]*store.Artifact, error) {
	u := reader.User
	var out []*store.Artifact
	for off := 0; ; off += 200 {
		page, more, err := s.Store.ListArtifacts(ctx, store.ListParams{UserID: u.ID, Groups: u.Groups, Guest: u.IsGuest(), Sort: "created", Limit: 200, Offset: off})
		if err != nil {
			return nil, err
		}
		for _, a := range page {
			if a.CreatedAt < from {
				return out, nil
			}
			if a.CreatedAt >= to || a.IsTemplate || a.OwnerID == u.ID {
				continue
			}
			ok, err := s.canOpen(ctx, reader, a)
			if err != nil {
				return nil, err
			}
			if ok {
				out = append(out, a)
			}
		}
		if !more {
			return out, nil
		}
	}
}

func (s *Service) canOpen(ctx context.Context, actor *Actor, a *store.Artifact) (bool, error) {
	if a.DeletedAt > 0 {
		return false, nil
	}
	role, err := s.Role(ctx, a, actor)
	return role != "", err
}

// teaser keeps a description to one short paragraph.
func teaser(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= 140 {
		return s
	}
	return strings.TrimSpace(clip(s, 139)) + "…"
}
