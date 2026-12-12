package app

import (
	"context"

	"github.com/qjoly/vitrine/internal/store"
)

// IsDemoAccount reports the account every demo visitor shares.
func (s *Service) IsDemoAccount(u *store.User) bool {
	return s.Cfg.Demo.Enabled && u != nil && u.Email == s.Cfg.Demo.Email
}

// DemoLocked refuses changes that would lock other visitors out of the shared account.
func DemoLocked() *Error {
	return Forbidden("the demo account is shared by every visitor: its password, email and profile cannot be changed")
}

// DemoPublic refuses demo visitors (signed out or on the shared account) any write on a public page,
// so signed-out readers only ever see what the seed put there.
func (s *Service) DemoPublic(a *store.Artifact, u *store.User) error {
	if s.Cfg.Demo.Enabled && a.Visibility == "public" && (u == nil || s.IsDemoAccount(u)) {
		return Forbidden("public pages of the demo are read-only for visitors")
	}
	return nil
}

// demoPublicIDs is DemoPublic for callers that only hold ids.
func (s *Service) demoPublicIDs(ctx context.Context, artifactID, userID string) error {
	if !s.Cfg.Demo.Enabled {
		return nil
	}
	a, err := s.Store.Artifact(ctx, artifactID)
	if err != nil {
		return err
	}
	var u *store.User
	if userID != "" {
		if u, err = s.Store.User(ctx, userID); err != nil {
			return err
		}
	}
	return s.DemoPublic(a, u)
}

// publicOpen reports whether public pages open signed out. Demo mode turns public links off for
// everyone, so its only public pages are seeded ones, which stay readable.
func (s *Service) publicOpen(ctx context.Context) bool {
	return s.Settings(ctx).AllowPublic || s.Cfg.Demo.Enabled
}
