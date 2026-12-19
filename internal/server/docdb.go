package server

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/events"
)

// dbCall serves the page database for pages (/_api/db/…) and the API (/api/artifacts/{id}/db/…).
func (s *Server) dbCall(w http.ResponseWriter, r *http.Request, x *app.DBAccess, action string) error {
	ctx := r.Context()
	switch {
	case action == "doc" && r.Method == http.MethodGet:
		d, err := s.svc.DBGet(ctx, x, r.URL.Query().Get("path"))
		if err != nil {
			return err
		}
		if d == nil {
			writeJSON(w, 200, map[string]any{"exists": false})
			return nil
		}
		writeJSON(w, 200, map[string]any{"exists": true, "doc": d})
	case action == "query" && r.Method == http.MethodPost:
		var in struct {
			Collection string          `json:"collection"`
			Where      json.RawMessage `json:"where"`
			OrderBy    json.RawMessage `json:"order_by"`
			Limit      int             `json:"limit"`
			Cursor     string          `json:"cursor"`
		}
		if err := readJSON(r, &in, 64<<10); err != nil {
			return err
		}
		where, err := app.ParseWhere(in.Where)
		if err != nil {
			return err
		}
		order, err := app.ParseOrder(in.OrderBy)
		if err != nil {
			return err
		}
		docs, next, err := s.svc.DBQuery(ctx, x, app.DBQuery{Collection: in.Collection, Where: where, OrderBy: order, Limit: in.Limit, Cursor: in.Cursor})
		if err != nil {
			return err
		}
		writeJSON(w, 200, map[string]any{"docs": docs, "next_cursor": next})
	case action == "write" && r.Method == http.MethodPost:
		var in struct {
			Ops []app.DBOp `json:"ops"`
		}
		if err := readJSON(r, &in, 4<<20); err != nil {
			return err
		}
		res, err := s.svc.DBWriteCall(ctx, x, in.Ops, false)
		if err != nil {
			return err
		}
		writeJSON(w, 200, map[string]any{"results": res})
	default:
		return app.NotFound("endpoint")
	}
	return nil
}

func (s *Server) apiDB(w http.ResponseWriter, r *http.Request) error {
	x, err := s.svc.DBAccessFor(r.Context(), actorOf(r), r.PathValue("id"), "")
	if err != nil {
		return err
	}
	return s.dbCall(w, r, x, r.PathValue("action"))
}

// listDB returns every document the user may read, for the Data panel.
func (s *Server) listDB(w http.ResponseWriter, r *http.Request) error {
	x, err := s.svc.DBAccessFor(r.Context(), actorOf(r), r.PathValue("id"), "")
	if err != nil {
		return err
	}
	docs, err := s.svc.DBAll(r.Context(), x, 1000)
	if err != nil {
		return err
	}
	usage, err := s.svc.DBUsage(r.Context(), x)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"docs": docs, "usage": usage, "user_id": x.UserID})
	return nil
}

func (s *Server) getDBRules(w http.ResponseWriter, r *http.Request) error {
	rules, err := s.svc.DBRulesGet(r.Context(), actorOf(r), r.PathValue("id"), r.URL.Query().Get("version"))
	if err != nil {
		return err
	}
	writeJSON(w, 200, rules)
	return nil
}

func (s *Server) putDBRules(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Rules []app.DBRule `json:"rules"`
	}
	if err := readJSON(r, &in, 64<<10); err != nil {
		return err
	}
	rules, err := s.svc.DBRulesSet(r.Context(), actorOf(r), r.PathValue("id"), in.Rules)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"rules": rules})
	return nil
}

// dbWatch relays the database changes a stream's viewer may read. Access is reloaded
// when the rules may have changed and every 30 s, so a revoked or lowered role stops the paths.
type dbWatch struct {
	load func() (*app.DBAccess, error)
	x    *app.DBAccess
	at   time.Time
}

// newDBWatch loads access up front, so a later rules event can tell whether this viewer's rules changed.
func newDBWatch(load func() (*app.DBAccess, error)) *dbWatch {
	d := &dbWatch{load: load}
	d.access()
	return d
}

func (d *dbWatch) access() *app.DBAccess {
	if d.x == nil || time.Since(d.at) > 30*time.Second {
		x, err := d.load()
		if err != nil {
			return nil
		}
		d.x, d.at = x, time.Now()
	}
	return d.x
}

// filter handles "db" and "dbrules" events; ok is false for anything to drop.
func (d *dbWatch) filter(ev events.Event) (any, bool) {
	switch ev.Type {
	case "dbrules":
		old := d.x
		d.x = nil
		x := d.access()
		return map[string]any{}, x != nil && (old == nil || !old.SameRules(x))
	case "db":
		ch, _ := ev.Data.(app.DBChange)
		if x := d.access(); x != nil && x.CanRead(ch.Path) {
			return ch, true
		}
	}
	return nil, false
}
