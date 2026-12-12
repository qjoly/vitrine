package app

import "context"

// LinkPreview is what link unfurlers may learn about an artifact.
type LinkPreview struct {
	Shown       bool // false: a generic card that says nothing about the page
	Title       string
	Description string
	Owner       string // public pages only, never empty there
	Instance    string
	Accent      string
}

// LinkPreview decides from what an anonymous visitor may see, never from a session:
// unknown, deleted and private ids all get the same generic preview.
func (s *Service) LinkPreview(ctx context.Context, id string) LinkPreview {
	st := s.Settings(ctx)
	p := LinkPreview{Instance: st.InstanceName, Accent: st.AccentColor}
	a, err := s.Store.Artifact(ctx, id)
	if err != nil || a.DeletedAt > 0 {
		return p
	}
	// Demo visitors write org pages: their titles stay out of link cards.
	hideOrg := st.HideOrgLinkPreviews || s.Cfg.Demo.Enabled
	switch {
	case a.Visibility == "public" && s.publicOpen(ctx):
		u, _ := s.Store.User(ctx, a.OwnerID)
		p.Owner = refFor(nil, u).Name
	case (a.Visibility == "org" || a.Visibility == "public") && !hideOrg:
	default:
		return p
	}
	p.Shown, p.Title, p.Description = true, a.Title, a.Description
	return p
}
