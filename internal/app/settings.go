package app

import (
	"context"
	"encoding/json"
	"regexp"
	"time"
)

// Settings are instance options editable by admins; env vars give the defaults.
type Settings struct {
	InstanceName string `json:"instance_name"`
	AccentColor  string `json:"accent_color"`
	LogoURL      string `json:"logo_url"`
	AllowPublic  bool   `json:"allow_public"`
	Signup       bool   `json:"signup"`
	// DefaultRole is given to new accounts: member, or guest to keep open sign-ups contained.
	DefaultRole string `json:"default_role"`
	// HideOrgLinkPreviews keeps titles of org-visible pages out of link unfurls (zero value: shown).
	HideOrgLinkPreviews bool `json:"hide_org_link_previews"`
}

const settingsKey = "instance"

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (s *Service) defaults() Settings {
	return Settings{InstanceName: "Vitrine", AccentColor: "#E2553A", AllowPublic: s.Cfg.AllowPublic, Signup: s.Cfg.Signup, DefaultRole: "member"}
}

// Settings returns cached instance settings (refreshed every 15s for multi-replica setups).
func (s *Service) Settings(ctx context.Context) Settings {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	if s.settings != nil && time.Since(s.settingsAt) < 15*time.Second {
		return *s.settings
	}
	st := s.defaults()
	if raw, err := s.Store.Setting(ctx, settingsKey); err == nil {
		_ = json.Unmarshal([]byte(raw), &st)
	}
	// The env var is a hard ceiling: admins cannot enable public links when it is off.
	st.AllowPublic = st.AllowPublic && s.Cfg.AllowPublic
	s.settings, s.settingsAt = &st, time.Now()
	return st
}

func (s *Service) SaveSettings(ctx context.Context, actor *Actor, st Settings) (Settings, error) {
	if st.InstanceName == "" || len(st.InstanceName) > 60 {
		return st, BadRequest("instance_name must be 1-60 characters")
	}
	if !hexColor.MatchString(st.AccentColor) {
		return st, BadRequest("accent_color must look like #E2553A")
	}
	if len(st.LogoURL) > 500 {
		return st, BadRequest("logo_url is too long")
	}
	if st.DefaultRole == "" {
		st.DefaultRole = "member"
	}
	if st.DefaultRole != "member" && st.DefaultRole != "guest" {
		return st, BadRequest("default_role must be member or guest")
	}
	b, _ := json.Marshal(st)
	if err := s.Store.SetSetting(ctx, settingsKey, string(b)); err != nil {
		return st, err
	}
	s.settingsMu.Lock()
	s.settings = nil
	s.settingsMu.Unlock()
	s.Audit(ctx, actor, "settings.update", "instance", "", st.InstanceName, nil)
	return s.Settings(ctx), nil
}
