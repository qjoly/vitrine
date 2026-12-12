package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/events"
	"github.com/qjoly/vitrine/internal/room"
	"github.com/qjoly/vitrine/internal/store"
)

// recheckEvery bounds how long a stream outlives a revoked access.
const recheckEvery = 5 * time.Second

// throttled calls allowed at most every recheckEvery, answering true in between.
func throttled(allowed func() bool) func() bool {
	checked := time.Now()
	return func() bool {
		if time.Since(checked) < recheckEvery {
			return true
		}
		checked = time.Now()
		return allowed()
	}
}

// openSSE starts an event stream that outlives the server's write timeout.
func openSSE(w http.ResponseWriter) *http.ResponseController {
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, "retry: 3000\n\n")
	_ = rc.Flush()
	return rc
}

func sendSSE(w http.ResponseWriter, rc *http.ResponseController, typ string, data any) error {
	b, _ := json.Marshal(data)
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typ, b); err != nil {
		return err
	}
	return rc.Flush()
}

// stream relays broker events as Server-Sent Events until the client leaves or `allowed` fails.
// presence, when set, also relays who else is there (as "presence" events); withKey gives the peer its room key.
func stream(w http.ResponseWriter, r *http.Request, topic string, b *events.Broker, allowed func() bool, filter func(events.Event) (any, bool), presence <-chan room.Event, withKey bool) {
	stillAllowed := throttled(allowed)
	ch, cancel := b.Subscribe(topic)
	defer cancel()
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
		case ev := <-ch:
			if !stillAllowed() {
				return
			}
			data, ok := filter(ev)
			if !ok {
				continue
			}
			if sendSSE(w, rc, ev.Type, data) != nil {
				return
			}
		case ev := <-presence:
			if !stillAllowed() || sendSSE(w, rc, "presence", presenceView(ev, withKey)) != nil {
				return
			}
		}
	}
}

// presenceView drops the room key unless the peer sends with it.
func presenceView(ev room.Event, withKey bool) map[string]any {
	out := map[string]any{"type": ev.Type}
	switch d := ev.Data.(type) {
	case map[string]any:
		out["you"], out["peers"] = d["you"], d["peers"]
		if withKey {
			out["key"] = d["key"]
		}
	case map[string]string:
		out["id"] = d["id"]
	default:
		out["peer"] = d
	}
	return out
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
	// Signed-in viewers show up to each other; anonymous visitors of public links do not.
	var presence <-chan room.Event
	if actor.User != nil {
		if p, err := s.rooms.Join("viewers:"+a.ID, roomInfo(actor.User)); err == nil {
			defer s.rooms.Leave(p)
			presence = p.Events()
		}
	}
	allowed := func() bool {
		fresh := &app.Actor{}
		if actor.User != nil {
			u, err := s.store.User(r.Context(), actor.User.ID)
			if err != nil || u.Disabled {
				return false
			}
			fresh.User = u
		}
		_, role, err := s.svc.Load(r.Context(), fresh, a.ID, "viewer")
		canSeeAll = role == "owner" || role == "editor"
		return err == nil
	}
	db := &dbWatch{load: func() (*app.DBAccess, error) { return s.svc.DBAccessFor(r.Context(), actor, a.ID, "") }}
	stream(w, r, app.Topic(a.ID), s.svc.Events, allowed, func(ev events.Event) (any, bool) {
		if ev.Type == "db" || ev.Type == "dbrules" {
			return db.filter(ev)
		}
		switch ev.Type {
		case "kv":
			ch, _ := ev.Data.(app.KVChange)
			if ev.Scope != "shared" && ev.Scope != mine && !canSeeAll {
				return nil, false
			}
			return map[string]any{"scope": ch.Scope, "key": ch.Key}, true
		case "meta", "version":
			// Built for the publisher: role, favorite, fork source and emails differ per viewer.
			art, _, err := s.svc.Load(r.Context(), actor, a.ID, "viewer")
			if err != nil {
				return nil, false
			}
			d, err := s.svc.View(r.Context(), actor, art)
			if err != nil {
				return nil, false
			}
			if ev.Type == "meta" {
				return d, true
			}
			return map[string]any{"artifact": d, "version": d.Version}, true
		case "comment":
			if c, ok := ev.Data.(*app.CommentDTO); ok {
				return c.For(actor), true
			}
		}
		return ev.Data, true
	}, presence, false)
	return nil
}

// runtimeEvents feeds artifact pages with shared storage changes and the viewer's own.
func (s *Server) runtimeEvents(w http.ResponseWriter, r *http.Request, c *app.ViewClaims) {
	mine := ""
	if c.U != "" {
		mine = store.UserScope(c.U)
	}
	allowed := func() bool {
		if c.E < time.Now().Unix() {
			return false
		}
		_, _, err := s.svc.CheckView(r.Context(), c)
		return err == nil
	}
	db := &dbWatch{load: func() (*app.DBAccess, error) { return s.svc.DBAccessForView(r.Context(), c) }}
	stream(w, r, app.Topic(c.A), s.svc.Events, allowed, func(ev events.Event) (any, bool) {
		if ev.Type == "db" || ev.Type == "dbrules" {
			return db.filter(ev)
		}
		if ev.Type != "kv" || (ev.Scope != "shared" && ev.Scope != mine) {
			return nil, false
		}
		ch, _ := ev.Data.(app.KVChange)
		scope := "user"
		if ch.Scope == "shared" {
			scope = "shared"
		}
		return map[string]any{"scope": scope, "key": ch.Key, "value": ch.Value, "deleted": ch.Deleted}, true
	}, nil, false)
}
