package app

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/qjoly/vitrine/internal/events"
	"github.com/qjoly/vitrine/internal/store"
)

const (
	maxKeyLen       = 512
	maxValueBytes   = 256 << 10
	maxArtifactKeys = 20000
	maxArtifactData = 20 << 20
	// One viewer's own scope, so nobody fills an artifact's storage for everyone.
	maxUserKeys = 1000
	maxUserData = 2 << 20
)

// KVChange is the payload of "kv" events.
type KVChange struct {
	Scope   string          `json:"scope"`
	Key     string          `json:"key"`
	Value   json.RawMessage `json:"value,omitempty"`
	Deleted bool            `json:"deleted,omitempty"`
}

func (s *Service) kvViews(ctx context.Context, actor *Actor, list []*store.KV) ([]*KVDTO, error) {
	var uids []string
	for _, kv := range list {
		uids = append(uids, kv.UpdatedBy)
	}
	users, err := s.Store.UsersByIDs(ctx, uids)
	if err != nil {
		return nil, err
	}
	out := make([]*KVDTO, 0, len(list))
	for _, kv := range list {
		d := &KVDTO{Scope: kv.Scope, Key: kv.Key, Value: json.RawMessage(kv.Value), UpdatedAt: ts(kv.UpdatedAt)}
		if u := users[kv.UpdatedBy]; u != nil {
			r := refFor(actor, u)
			d.UpdatedBy = &r
		}
		out = append(out, d)
	}
	return out, nil
}

// DataList lists stored entries. Viewers see shared data and their own; editors see everything.
func (s *Service) DataList(ctx context.Context, actor *Actor, id, scope, prefix string) ([]*KVDTO, error) {
	a, role, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return nil, err
	}
	var list []*store.KV
	switch scope {
	case "shared":
		list, err = s.Store.KVList(ctx, a.ID, "shared", prefix, 5000)
	case "mine", "user":
		list, err = s.Store.KVList(ctx, a.ID, store.UserScope(actor.UserID()), prefix, 5000)
	default:
		if rank(role) >= rank("editor") {
			list, err = s.Store.KVList(ctx, a.ID, "", prefix, 5000)
		} else {
			list, err = s.Store.KVList(ctx, a.ID, "shared", prefix, 5000)
			if err == nil && actor.User != nil {
				var mine []*store.KV
				mine, err = s.Store.KVList(ctx, a.ID, store.UserScope(actor.UserID()), prefix, 5000)
				list = append(list, mine...)
			}
		}
	}
	if err != nil {
		return nil, err
	}
	return s.kvViews(ctx, actor, list)
}

// resolveScope maps "shared" | "mine" | "user" | "user:<id>" to a stored scope the actor may use.
func (s *Service) resolveScope(actor *Actor, role, scope string, write bool) (string, error) {
	switch {
	case scope == "" || scope == "shared":
		return "shared", nil
	case scope == "mine" || scope == "user":
		if actor.User == nil {
			return "", Unauthorized()
		}
		return store.UserScope(actor.User.ID), nil
	case strings.HasPrefix(scope, "user:"):
		if store.ScopeUserID(scope) == actor.UserID() {
			return scope, nil
		}
		if rank(role) >= rank("editor") && !write {
			return scope, nil
		}
		if rank(role) >= rank("owner") {
			return scope, nil
		}
		return "", Forbidden("you cannot access another user's data")
	}
	return "", BadRequest("scope must be shared, mine or user:<id>")
}

func (s *Service) DataGet(ctx context.Context, actor *Actor, id, scope, key string) (*KVDTO, error) {
	a, role, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return nil, err
	}
	sc, err := s.resolveScope(actor, role, scope, false)
	if err != nil {
		return nil, err
	}
	kv, err := s.Store.KVGet(ctx, a.ID, sc, key)
	if err == store.ErrNotFound {
		return nil, NotFound("key " + key)
	}
	if err != nil {
		return nil, err
	}
	v, err := s.kvViews(ctx, actor, []*store.KV{kv})
	if err != nil {
		return nil, err
	}
	return v[0], nil
}

// DataSet writes a value. Shared data needs editor access from the API; pages write through the runtime.
func (s *Service) DataSet(ctx context.Context, actor *Actor, id, scope, key string, value json.RawMessage) (*KVDTO, error) {
	a, role, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return nil, err
	}
	sc, err := s.resolveScope(actor, role, scope, true)
	if err != nil {
		return nil, err
	}
	if sc == "shared" && rank(role) < rank("editor") {
		return nil, Forbidden("writing shared data needs editor access")
	}
	if err := s.kvWrite(ctx, a.ID, sc, key, value, actor.UserID()); err != nil {
		return nil, err
	}
	return s.DataGet(ctx, actor, id, sc, key)
}

func (s *Service) DataDelete(ctx context.Context, actor *Actor, id, scope, key string) error {
	a, role, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return err
	}
	sc, err := s.resolveScope(actor, role, scope, true)
	if err != nil {
		return err
	}
	if sc == "shared" && rank(role) < rank("editor") {
		return Forbidden("deleting shared data needs editor access")
	}
	return s.kvDelete(ctx, a.ID, sc, key, actor.UserID())
}

func (s *Service) kvWrite(ctx context.Context, artifactID, scope, key string, value json.RawMessage, by string) error {
	if err := s.demoPublicIDs(ctx, artifactID, by); err != nil {
		return err
	}
	if key == "" || len(key) > maxKeyLen {
		return BadRequest("key must be 1-%d bytes", maxKeyLen)
	}
	if len(value) > maxValueBytes {
		return &Error{Status: 413, Code: "too_large", Message: "value is larger than 256 KB"}
	}
	if !json.Valid(value) {
		return BadRequest("value must be valid JSON")
	}
	if err := s.kvQuota(ctx, artifactID, scope, key, len(value)); err != nil {
		return err
	}
	if err := s.Store.KVSet(ctx, &store.KV{ArtifactID: artifactID, Scope: scope, Key: key, Value: string(value), UpdatedBy: by}); err != nil {
		return err
	}
	ch := KVChange{Scope: scope, Key: key}
	if len(value) <= 64<<10 {
		ch.Value = value
	}
	s.Events.Publish(Topic(artifactID), events.Event{Type: "kv", Data: ch, Scope: scope})
	return nil
}

// kvQuota counts overwrites by their growth, so replacing a value cannot exceed the limits.
func (s *Service) kvQuota(ctx context.Context, artifactID, scope, key string, size int) error {
	isNew, grow := true, int64(size)
	switch old, err := s.Store.KVGet(ctx, artifactID, scope, key); err {
	case nil:
		isNew, grow = false, int64(size-len(old.Value))
	case store.ErrNotFound:
	default:
		return err
	}
	check := func(sc string, maxKeys int, maxData int64, msg string) error {
		n, used, err := s.Store.KVCount(ctx, artifactID, sc)
		if err != nil {
			return err
		}
		if (isNew && n >= maxKeys) || (grow > 0 && used+grow > maxData) {
			return &Error{Status: 413, Code: "too_large", Message: msg}
		}
		return nil
	}
	if err := check("", maxArtifactKeys, maxArtifactData, "this artifact's storage is full"); err != nil || scope == "shared" {
		return err
	}
	return check(scope, maxUserKeys, maxUserData, "your storage for this artifact is full")
}

func (s *Service) kvDelete(ctx context.Context, artifactID, scope, key, by string) error {
	if err := s.demoPublicIDs(ctx, artifactID, by); err != nil {
		return err
	}
	if err := s.Store.KVDelete(ctx, artifactID, scope, key); err != nil {
		return err
	}
	s.Events.Publish(Topic(artifactID), events.Event{Type: "kv", Data: KVChange{Scope: scope, Key: key, Deleted: true}, Scope: scope})
	return nil
}

// Runtime storage, called from artifact pages with a view token.

func runtimeScope(c *ViewClaims, scope string, write bool) (string, error) {
	switch scope {
	case "shared":
		if write && c.U == "" {
			return "", &Error{Status: 401, Code: "unauthorized", Message: "sign in to save shared data"}
		}
		return "shared", nil
	case "user":
		if c.U == "" {
			return "", &Error{Status: 401, Code: "unauthorized", Message: "sign in to save data"}
		}
		return store.UserScope(c.U), nil
	}
	return "", BadRequest("scope must be shared or user")
}

func (s *Service) RuntimeKVList(ctx context.Context, c *ViewClaims, scope, prefix string) ([]map[string]any, error) {
	sc, err := runtimeScope(c, scope, false)
	if err != nil {
		return nil, err
	}
	list, err := s.Store.KVList(ctx, c.A, sc, prefix, 5000)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(list))
	for _, kv := range list {
		out = append(out, map[string]any{"key": kv.Key, "value": json.RawMessage(kv.Value), "updated_at": ts(kv.UpdatedAt), "updated_by": kv.UpdatedBy})
	}
	return out, nil
}

func (s *Service) RuntimeKVGet(ctx context.Context, c *ViewClaims, scope, key string) (json.RawMessage, error) {
	sc, err := runtimeScope(c, scope, false)
	if err != nil {
		return nil, err
	}
	kv, err := s.Store.KVGet(ctx, c.A, sc, key)
	if err == store.ErrNotFound {
		return nil, NotFound("key")
	}
	if err != nil {
		return nil, err
	}
	return json.RawMessage(kv.Value), nil
}

func (s *Service) RuntimeKVSet(ctx context.Context, c *ViewClaims, scope, key string, value json.RawMessage) error {
	sc, err := runtimeScope(c, scope, true)
	if err != nil {
		return err
	}
	return s.kvWrite(ctx, c.A, sc, key, value, c.U)
}

func (s *Service) RuntimeKVDelete(ctx context.Context, c *ViewClaims, scope, key string) error {
	sc, err := runtimeScope(c, scope, true)
	if err != nil {
		return err
	}
	return s.kvDelete(ctx, c.A, sc, key, c.U)
}

// LocalStorageSnapshot returns the persisted localStorage shim for a viewer.
func (s *Service) LocalStorageSnapshot(ctx context.Context, c *ViewClaims) map[string]string {
	out := map[string]string{}
	if c.U == "" {
		return out
	}
	kv, err := s.Store.KVGet(ctx, c.A, store.UserScope(c.U), "__localStorage")
	if err != nil {
		return out
	}
	_ = json.Unmarshal([]byte(kv.Value), &out)
	return out
}
