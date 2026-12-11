package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/room"
	"github.com/qjoly/vitrine/internal/store"
)

// roomStream joins the viewer to a page's room and relays it as Server-Sent Events.
func (s *Server) roomStream(w http.ResponseWriter, r *http.Request, c *app.ViewClaims, u *store.User) {
	name := r.URL.Query().Get("name")
	if len(name) > 100 {
		writeErr(w, app.BadRequest("room names are at most 100 bytes"))
		return
	}
	info := room.Info{Name: "Guest", Guest: true}
	if u != nil {
		// Peers see a name, never an email.
		n := u.Name
		if n == "" {
			n, _, _ = strings.Cut(u.Email, "@")
		}
		info = room.Info{ID: u.ID, Name: n, Avatar: u.AvatarURL, Guest: u.IsGuest()}
	}
	p, err := s.rooms.Join(c.A+"/"+name, info)
	if err != nil {
		writeErr(w, &app.Error{Status: 503, Code: "room_full", Message: err.Error()})
		return
	}
	defer s.rooms.Leave(p)
	stillAllowed := throttled(func() bool {
		if c.E < time.Now().Unix() {
			return false
		}
		_, _, err := s.svc.CheckView(r.Context(), c)
		return err == nil
	})
	rc := openSSE(w)
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			if !stillAllowed() {
				return
			}
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			_ = rc.Flush()
		case ev := <-p.Events():
			if !stillAllowed() || sendSSE(w, rc, ev.Type, ev.Data) != nil {
				return
			}
		}
	}
}

// roomCall handles emit and presence from a joined peer, authorised by its room key.
func (s *Server) roomCall(w http.ResponseWriter, r *http.Request, c *app.ViewClaims, action string) {
	var in struct {
		Key   string          `json:"key"`
		Topic string          `json:"topic"`
		Data  json.RawMessage `json:"data"`
		State json.RawMessage `json:"state"`
	}
	if err := readJSON(r, &in, room.MaxData+4<<10); err != nil {
		writeErr(w, err)
		return
	}
	p, ok := s.rooms.Peer(in.Key)
	if !ok || !strings.HasPrefix(p.Room(), c.A+"/") {
		writeErr(w, &app.Error{Status: 409, Code: "not_joined", Message: "not connected to this room; reconnect"})
		return
	}
	var err error
	switch action {
	case "emit":
		switch {
		case c.U == "":
			err = &app.Error{Status: 401, Code: "unauthorized", Message: "sign in to send messages"}
		case in.Topic == "" || len(in.Topic) > 100:
			err = app.BadRequest("topic must be 1-100 bytes")
		case len(in.Data) > room.MaxData:
			err = &app.Error{Status: 413, Code: "too_large", Message: "messages are at most 32 KB"}
		default:
			err = s.rooms.Emit(p, in.Topic, in.Data)
		}
	case "presence":
		if len(in.State) > room.MaxState {
			err = &app.Error{Status: 413, Code: "too_large", Message: "presence is at most 8 KB"}
		} else {
			err = s.rooms.SetPresence(p, in.State)
		}
	default:
		err = app.NotFound("endpoint")
	}
	if errors.Is(err, room.ErrRateLimited) {
		err = &app.Error{Status: 429, Code: "rate_limited", Message: err.Error()}
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
