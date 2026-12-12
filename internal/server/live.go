package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/events"
	"github.com/qjoly/vitrine/internal/live"
	"github.com/qjoly/vitrine/internal/room"
)

func liveRoom(artifactID string) string { return "live:" + artifactID }

// liveEvents streams co-editing to an editor: file updates, saves, and who edits where.
func (s *Server) liveEvents(w http.ResponseWriter, r *http.Request) error {
	actor := actorOf(r)
	a, release, err := s.svc.LiveAttach(r.Context(), actor, r.PathValue("id"))
	if err != nil {
		return err
	}
	defer release()
	p, err := s.rooms.Join(liveRoom(a.ID), roomInfo(actor.User))
	if err != nil {
		return &app.Error{Status: 503, Code: "room_full", Message: err.Error()}
	}
	defer s.rooms.Leave(p)
	allowed := func() bool {
		u, err := s.store.User(r.Context(), actor.User.ID)
		if err != nil || u.Disabled {
			return false
		}
		_, _, err = s.svc.Load(r.Context(), &app.Actor{User: u}, a.ID, "editor")
		return err == nil
	}
	stream(w, r, app.LiveTopic(a.ID), s.svc.Events, allowed, func(ev events.Event) (any, bool) { return ev.Data, true }, p.Events(), true)
	return nil
}

func (s *Server) liveOpen(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Path string `json:"path"`
	}
	if err := readJSON(r, &in, 4<<10); err != nil {
		return err
	}
	f, err := s.svc.LiveOpen(r.Context(), actorOf(r), r.PathValue("id"), in.Path)
	if err != nil {
		return err
	}
	writeJSON(w, 200, f)
	return nil
}

func (s *Server) livePull(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	v, err := strconv.Atoi(q.Get("version"))
	if err != nil {
		return app.BadRequest("version must be a number")
	}
	ups, err := s.svc.LivePull(r.Context(), actorOf(r), r.PathValue("id"), q.Get("path"), v)
	if err != nil {
		return err
	}
	writeJSON(w, 200, ups)
	return nil
}

func (s *Server) livePush(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Path    string        `json:"path"`
		Version int           `json:"version"`
		Updates []live.Update `json:"updates"`
	}
	if err := readJSON(r, &in, s.bodyLimit()); err != nil {
		return err
	}
	v, err := s.svc.LivePush(r.Context(), actorOf(r), r.PathValue("id"), in.Path, in.Version, in.Updates)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]int{"version": v})
	return nil
}

// liveCursor shows the editor's selection to the others, through its room presence.
func (s *Server) liveCursor(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Key    string `json:"key"`
		Path   string `json:"path"`
		Anchor int    `json:"anchor"`
		Head   int    `json:"head"`
	}
	if err := readJSON(r, &in, 4<<10); err != nil {
		return err
	}
	p, ok := s.rooms.Peer(in.Key)
	if !ok || p.Room() != liveRoom(r.PathValue("id")) {
		return &app.Error{Status: 409, Code: "not_joined", Message: "not connected to this live session; reconnect"}
	}
	state, _ := json.Marshal(map[string]any{"path": in.Path, "anchor": in.Anchor, "head": in.Head})
	if err := s.rooms.SetPresence(p, state); errors.Is(err, room.ErrRateLimited) {
		return &app.Error{Status: 429, Code: "rate_limited", Message: err.Error()}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) liveSave(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Message string `json:"message"`
	}
	if err := readJSON(r, &in, 4<<10); err != nil {
		return err
	}
	v, err := s.svc.LiveSave(r.Context(), actorOf(r), r.PathValue("id"), in.Message)
	if err != nil {
		return err
	}
	out := map[string]any{"saved": v != nil}
	if v != nil {
		out["version"] = map[string]any{"id": v.ID, "number": v.Number}
	}
	writeJSON(w, 200, out)
	return nil
}
