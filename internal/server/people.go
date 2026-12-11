package server

import (
	"net/http"
	"strings"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/room"
	"github.com/qjoly/vitrine/internal/store"
)

// person is how a page sees someone: a name and an avatar, never an email.
type person struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
	Guest     bool   `json:"guest"`
}

func personOf(u *store.User) person {
	n := u.Name
	if n == "" {
		n, _, _ = strings.Cut(u.Email, "@")
	}
	return person{ID: u.ID, Name: n, AvatarURL: u.AvatarURL, Guest: u.IsGuest()}
}

// roomInfo is what other people in a room see: a name, never an email.
func roomInfo(u *store.User) room.Info {
	p := personOf(u)
	return room.Info{ID: p.ID, Name: p.Name, Avatar: p.AvatarURL, Guest: p.Guest}
}

// runtimeUser is the viewer as their page sees them; guests get no email, their own included.
func runtimeUser(u *store.User) map[string]any {
	p := personOf(u)
	email := u.Email
	if u.IsGuest() {
		email = ""
	}
	return map[string]any{"id": p.ID, "name": p.Name, "email": email, "avatar_url": p.AvatarURL, "guest": p.Guest}
}

// runtimePeople resolves ids to people (?ids=a,b) or searches the directory (?q=) for members.
func (s *Server) runtimePeople(w http.ResponseWriter, r *http.Request, u *store.User) {
	q := r.URL.Query()
	if q.Has("ids") {
		ids := strings.Split(q.Get("ids"), ",")
		if len(ids) > 100 {
			writeErr(w, app.BadRequest("at most 100 ids per call"))
			return
		}
		users, err := s.store.UsersByIDs(r.Context(), ids)
		if err != nil {
			writeErr(w, err)
			return
		}
		out := map[string]person{}
		for id, x := range users {
			if !x.System {
				out[id] = personOf(x)
			}
		}
		writeJSON(w, 200, out)
		return
	}
	out := []person{}
	if u == nil || u.IsGuest() || strings.TrimSpace(q.Get("q")) == "" {
		writeJSON(w, 200, out)
		return
	}
	users, err := s.store.SearchUsers(r.Context(), strings.TrimSpace(q.Get("q")), 8)
	if err != nil {
		writeErr(w, err)
		return
	}
	for _, x := range users {
		out = append(out, personOf(x))
	}
	writeJSON(w, 200, out)
}
