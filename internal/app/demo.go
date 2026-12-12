package app

import "github.com/qjoly/vitrine/internal/store"

// IsDemoAccount reports the account every demo visitor shares.
func (s *Service) IsDemoAccount(u *store.User) bool {
	return s.Cfg.Demo.Enabled && u != nil && u.Email == s.Cfg.Demo.Email
}

// DemoLocked refuses changes that would lock other visitors out of the shared account.
func DemoLocked() *Error {
	return Forbidden("the demo account is shared by every visitor: its password, email and profile cannot be changed")
}
