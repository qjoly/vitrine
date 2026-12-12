package server

import (
	"net/http"
	"strconv"

	"github.com/qjoly/vitrine/internal/app"
)

func (s *Server) listNotifications(w http.ResponseWriter, r *http.Request) error {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, unread, err := s.svc.Notifications(r.Context(), actorOf(r), r.URL.Query().Get("unread") == "1", limit)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"notifications": list, "unread": unread})
	return nil
}

func (s *Server) unreadNotifications(w http.ResponseWriter, r *http.Request) error {
	n, err := s.svc.UnreadNotifications(r.Context(), actorOf(r))
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"unread": n})
	return nil
}

func (s *Server) readNotifications(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		IDs []string `json:"ids"`
	}
	if err := readJSON(r, &in, 64<<10); err != nil {
		return err
	}
	if err := s.svc.MarkNotificationsRead(r.Context(), actorOf(r), in.IDs); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) notifyPrefs(w http.ResponseWriter, r *http.Request) error {
	p, err := s.svc.NotifyPrefs(r.Context(), actorOf(r))
	if err != nil {
		return err
	}
	writeJSON(w, 200, p)
	return nil
}

func (s *Server) saveNotifyPrefs(w http.ResponseWriter, r *http.Request) error {
	var in app.PrefsInput
	if err := readJSON(r, &in, 8<<10); err != nil {
		return err
	}
	p, err := s.svc.SetNotifyPrefs(r.Context(), actorOf(r), in)
	if err != nil {
		return err
	}
	writeJSON(w, 200, p)
	return nil
}

func (s *Server) testWebhook(w http.ResponseWriter, r *http.Request) error {
	status, err := s.svc.TestWebhook(r.Context(), actorOf(r))
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"status": status})
	return nil
}

func (s *Server) sendDigest(w http.ResponseWriter, r *http.Request) error {
	actor := actorOf(r)
	if !s.digestLimit.Allow(actor.User.ID) {
		return &app.Error{Status: 429, Code: "rate_limited", Message: "you asked for a few digests already, try again later"}
	}
	sent, err := s.svc.SendDigestNow(r.Context(), actor)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"sent": sent})
	return nil
}

func (s *Server) getFollow(w http.ResponseWriter, r *http.Request) error {
	on, err := s.svc.Following(r.Context(), actorOf(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"following": on})
	return nil
}

func (s *Server) setFollow(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Following bool `json:"following"`
	}
	if err := readJSON(r, &in, 4<<10); err != nil {
		return err
	}
	if err := s.svc.SetFollowing(r.Context(), actorOf(r), r.PathValue("id"), in.Following); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"following": in.Following})
	return nil
}
