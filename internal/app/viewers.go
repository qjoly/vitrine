package app

import "context"

// Only signed-in people are counted: an anonymous visit to a public link is a page load,
// not a person, and counting it would let anyone inflate the number.

type ViewerDTO struct {
	User     UserRef `json:"user"`
	ViewedAt string  `json:"viewed_at"` // latest visit
}

type ViewersDTO struct {
	Count   int         `json:"count"`
	Viewers []ViewerDTO `json:"viewers"` // most recent first
}

// Viewers tells an artifact's owner and editors who opened it, the owner excluded.
func (s *Service) Viewers(ctx context.Context, actor *Actor, id string) (*ViewersDTO, error) {
	a, _, err := s.Load(ctx, actor, id, "editor")
	if err != nil {
		return nil, err
	}
	counts, err := s.Store.ViewerCounts(ctx, []string{a.ID})
	if err != nil {
		return nil, err
	}
	list, err := s.Store.Viewers(ctx, a, 50)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(list))
	for i, v := range list {
		ids[i] = v.UserID
	}
	users, err := s.Store.UsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := &ViewersDTO{Count: counts[a.ID], Viewers: []ViewerDTO{}}
	for _, v := range list {
		if u := users[v.UserID]; u != nil {
			out.Viewers = append(out.Viewers, ViewerDTO{User: refFor(actor, u), ViewedAt: ts(v.ViewedAt)})
		}
	}
	return out, nil
}
