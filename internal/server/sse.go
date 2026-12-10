package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/events"
	"github.com/qjoly/vitrine/internal/store"
)

// stream relays broker events as Server-Sent Events until the client leaves.
func stream(w http.ResponseWriter, r *http.Request, topic string, b *events.Broker, filter func(events.Event) (any, bool)) {
	ch, cancel := b.Subscribe(topic)
	defer cancel()
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, "retry: 3000\n\n")
	_ = rc.Flush()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
		case ev := <-ch:
			data, ok := filter(ev)
			if !ok {
				continue
			}
			b, _ := json.Marshal(data)
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, b); err != nil {
				return
			}
		}
		_ = rc.Flush()
	}
}

// artifactEvents feeds the viewer: new versions, metadata, comments, storage changes.
func (s *Server) artifactEvents(w http.ResponseWriter, r *http.Request) error {
	actor := actorOf(r)
	a, role, err := s.svc.Load(r.Context(), actor, r.PathValue("id"), "viewer")
	if err != nil {
		return err
	}
	canSeeAll := role == "owner" || role == "editor"
	mine := store.UserScope(actor.UserID())
	stream(w, r, app.Topic(a.ID), s.svc.Events, func(ev events.Event) (any, bool) {
		if ev.Type == "kv" {
			ch, _ := ev.Data.(app.KVChange)
			if ev.Scope != "shared" && ev.Scope != mine && !canSeeAll {
				return nil, false
			}
			return map[string]any{"scope": ch.Scope, "key": ch.Key}, true
		}
		return ev.Data, true
	})
	return nil
}

// runtimeEvents feeds artifact pages with shared storage changes and the viewer's own.
func (s *Server) runtimeEvents(w http.ResponseWriter, r *http.Request, c *app.ViewClaims) {
	mine := ""
	if c.U != "" {
		mine = store.UserScope(c.U)
	}
	stream(w, r, app.Topic(c.A), s.svc.Events, func(ev events.Event) (any, bool) {
		if ev.Type != "kv" || (ev.Scope != "shared" && ev.Scope != mine) {
			return nil, false
		}
		ch, _ := ev.Data.(app.KVChange)
		scope := "user"
		if ch.Scope == "shared" {
			scope = "shared"
		}
		return map[string]any{"scope": scope, "key": ch.Key, "value": ch.Value, "deleted": ch.Deleted}, true
	})
}
