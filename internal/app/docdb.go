package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"unicode"

	"github.com/qjoly/vitrine/internal/events"
	"github.com/qjoly/vitrine/internal/store"
)

// The page database holds JSON documents at slash-separated paths: an even number of
// segments names a document (tasks/t1), an odd one a collection (tasks).

const (
	maxDocBytes    = 256 << 10
	maxDocs        = 10000
	maxDocData     = 20 << 20
	maxPrivateDocs = 1000
	maxPrivateData = 2 << 20
	maxDBOps       = 50
	maxDBRules     = 64
	maxPathDepth   = 16
	maxSegment     = 128
	maxInValues    = 30
)

// Access levels. Every Vitrine viewer holds viewer; self is a level nobody holds.
const (
	lvNone = iota
	lvViewer
	lvEditor
	lvOwner
	lvSelf = 9
)

// Claude's level names are accepted as aliases.
var levels = map[string]int{
	"viewer": lvViewer, "view": lvViewer, "interact": lvViewer,
	"editor": lvEditor, "admin": lvEditor,
	"owner": lvOwner, "self": lvSelf,
}

func levelName(l int) string {
	switch l {
	case lvViewer:
		return "viewer"
	case lvEditor:
		return "editor"
	case lvOwner:
		return "owner"
	case lvSelf:
		return "self"
	}
	return ""
}

// DBRule sets the minimum level to read or write a path and everything under it.
// A {self} segment matches the caller's user id.
type DBRule struct {
	Path  string `json:"path"`
	Read  string `json:"read,omitempty"`
	Write string `json:"write,omitempty"`
}

type rule struct {
	segs        []string
	read, write int
}

// DBAccess is what one user may do in one artifact's database.
type DBAccess struct {
	ArtifactID string
	UserID     string
	Level      int
	rules      []rule
}

// DocDTO is a document as the API returns it.
type DocDTO struct {
	ID        string          `json:"id"`
	Path      string          `json:"path"`
	Data      json.RawMessage `json:"data"`
	Version   int64           `json:"version"`
	UpdatedAt string          `json:"updated_at"`
	UpdatedBy string          `json:"updated_by,omitempty"`
}

// DBChange is the payload of "db" events.
type DBChange struct {
	Path    string `json:"path"`
	Version int64  `json:"version"`
	Deleted bool   `json:"deleted,omitempty"`
}

type DBWhere struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value any    `json:"value"`
}

type DBOrder struct {
	Field     string `json:"field"`
	Direction string `json:"direction,omitempty"`
}

type DBQuery struct {
	Collection string
	Where      []DBWhere
	OrderBy    *DBOrder
	Limit      int
	Cursor     string
}

type DBOp struct {
	Op        string          `json:"op"`
	Path      string          `json:"path"`
	Data      json.RawMessage `json:"data,omitempty"`
	IfVersion int64           `json:"if_version,omitempty"`
}

type DBResult struct {
	Path    string `json:"path"`
	Version int64  `json:"version"`
	Deleted bool   `json:"deleted,omitempty"`
}

func validSegment(s string) bool {
	if s == "" || s == "." || s == ".." || len(s) > maxSegment || strings.ContainsAny(s, "{}") {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func splitPath(p string, wantDoc bool) ([]string, error) {
	segs := strings.Split(strings.Trim(p, "/"), "/")
	if len(segs) > maxPathDepth {
		return nil, BadRequest("path %q is deeper than %d segments", p, maxPathDepth)
	}
	for _, s := range segs {
		if !validSegment(s) {
			return nil, BadRequest("path %q has an invalid segment %q", p, s)
		}
	}
	if isDoc := len(segs)%2 == 0; isDoc != wantDoc {
		if wantDoc {
			return nil, BadRequest("%q names a collection: a document path has an even number of segments (collection/id)", p)
		}
		return nil, BadRequest("%q names a document: a collection path has an odd number of segments", p)
	}
	return segs, nil
}

// privateOwner reports the user whose private area (data/users/<id>/…) holds a path.
func privateOwner(segs []string) (string, bool) {
	if len(segs) >= 3 && segs[0] == "data" && segs[1] == "users" {
		return segs[2], true
	}
	return "", false
}

func normalizeRules(in []DBRule) ([]DBRule, []rule, error) {
	if len(in) > maxDBRules {
		return nil, nil, BadRequest("at most %d rules", maxDBRules)
	}
	out, parsed := make([]DBRule, 0, len(in)), make([]rule, 0, len(in))
	for i, r := range in {
		segs := strings.Split(strings.Trim(r.Path, "/"), "/")
		if len(segs) > maxPathDepth {
			return nil, nil, BadRequest("rules[%d]: path is too deep", i)
		}
		for _, s := range segs {
			if s != "{self}" && !validSegment(s) {
				return nil, nil, BadRequest("rules[%d]: invalid path %q", i, r.Path)
			}
		}
		lv := func(name, what string) (int, error) {
			if name == "" {
				return lvNone, nil
			}
			l, ok := levels[name]
			if !ok {
				return 0, BadRequest("rules[%d]: %s must be viewer, editor, owner or self", i, what)
			}
			return l, nil
		}
		read, err := lv(r.Read, "read")
		if err != nil {
			return nil, nil, err
		}
		write, err := lv(r.Write, "write")
		if err != nil {
			return nil, nil, err
		}
		if read == lvNone && write == lvNone {
			return nil, nil, BadRequest("rules[%d]: set read, write or both", i)
		}
		out = append(out, DBRule{Path: strings.Join(segs, "/"), Read: levelName(read), Write: levelName(write)})
		parsed = append(parsed, rule{segs: segs, read: read, write: write})
	}
	return out, parsed, nil
}

func parseStoredRules(raw string) ([]DBRule, []rule) {
	var list []DBRule
	if raw == "" || json.Unmarshal([]byte(raw), &list) != nil {
		return nil, nil
	}
	out, parsed, err := normalizeRules(list)
	if err != nil {
		return nil, nil
	}
	return out, parsed
}

// need returns the level a path requires: the longest matching rule that sets it, else viewer.
func (x *DBAccess) need(segs []string, write bool) int {
	best, need := -1, lvViewer
	for _, r := range x.rules {
		lv := r.read
		if write {
			lv = r.write
		}
		if lv == lvNone || len(r.segs) > len(segs) || len(r.segs) <= best {
			continue
		}
		match := true
		for i, s := range r.segs {
			if s != segs[i] && (s != "{self}" || x.UserID == "" || segs[i] != x.UserID) {
				match = false
				break
			}
		}
		if match {
			best, need = len(r.segs), lv
		}
	}
	return need
}

func (x *DBAccess) can(segs []string, write bool) bool {
	if owner, ok := privateOwner(segs); ok {
		return x.UserID != "" && owner == x.UserID
	}
	return x.Level >= x.need(segs, write)
}

// CanRead tells whether the user may read a document path.
func (x *DBAccess) CanRead(path string) bool { return x.can(strings.Split(path, "/"), false) }

func (x *DBAccess) Whoami() map[string]any {
	return map[string]any{"user_id": x.UserID, "level": levelName(x.Level)}
}

func (s *Service) newAccess(ctx context.Context, artifactID, userID, role, asLevel string) (*DBAccess, error) {
	lv := map[string]int{"owner": lvOwner, "editor": lvEditor, "viewer": lvViewer}[role]
	if asLevel != "" {
		l, ok := levels[asLevel]
		if !ok || l > lvEditor {
			return nil, BadRequest("as_level must be viewer or editor")
		}
		lv = min(lv, l)
	}
	raw, err := s.Store.DBRules(ctx, artifactID)
	if err != nil {
		return nil, err
	}
	_, rules := parseStoredRules(raw)
	return &DBAccess{ArtifactID: artifactID, UserID: userID, Level: lv, rules: rules}, nil
}

func signInForDB() *Error {
	return &Error{Status: http.StatusUnauthorized, Code: "unauthorized", Message: "sign in to use the page database"}
}

// DBAccessFor resolves an actor's access; asLevel lowers it to test the rules.
func (s *Service) DBAccessFor(ctx context.Context, actor *Actor, id, asLevel string) (*DBAccess, error) {
	if actor.User == nil {
		return nil, signInForDB()
	}
	a, role, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return nil, err
	}
	return s.newAccess(ctx, a.ID, actor.User.ID, role, asLevel)
}

// DBAccessForView resolves a page viewer's access from their view token.
func (s *Service) DBAccessForView(ctx context.Context, c *ViewClaims) (*DBAccess, error) {
	if c.U == "" {
		return nil, signInForDB()
	}
	a, u, err := s.CheckView(ctx, c)
	if err != nil {
		return nil, err
	}
	role, err := s.Role(ctx, a, &Actor{User: u})
	if err != nil {
		return nil, err
	}
	return s.newAccess(ctx, a.ID, u.ID, role, "")
}

func docDTO(d *store.Doc) *DocDTO {
	return &DocDTO{ID: d.Path[strings.LastIndex(d.Path, "/")+1:], Path: d.Path, Data: json.RawMessage(d.Data),
		Version: d.Version, UpdatedAt: ts(d.UpdatedAt), UpdatedBy: d.UpdatedBy}
}

// DBGet returns a document, or nil when it is missing or unreadable.
func (s *Service) DBGet(ctx context.Context, x *DBAccess, path string) (*DocDTO, error) {
	segs, err := splitPath(path, true)
	if err != nil {
		return nil, err
	}
	if !x.can(segs, false) {
		return nil, nil
	}
	d, err := s.Store.Doc(ctx, x.ArtifactID, strings.Join(segs, "/"))
	if err == store.ErrNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return docDTO(d), nil
}

// DBAll lists every readable document by path, for editors browsing the database.
func (s *Service) DBAll(ctx context.Context, x *DBAccess, limit int) ([]*DocDTO, error) {
	docs, err := s.Store.Docs(ctx, x.ArtifactID, "", "", maxDocs)
	if err != nil {
		return nil, err
	}
	out := []*DocDTO{}
	for _, d := range docs {
		if len(out) < limit && x.CanRead(d.Path) {
			out = append(out, docDTO(d))
		}
	}
	return out, nil
}

var whereOps = map[string]string{
	"==": "==", "eq": "==", "!=": "!=", "ne": "!=", "<": "<", "lt": "<", "<=": "<=", "lte": "<=",
	">": ">", "gt": ">", ">=": ">=", "gte": ">=", "in": "in", "not-in": "not-in", "array-contains": "array-contains",
}

// ParseWhere accepts {field: value} pairs (equality) or a list of {field, op, value}.
func ParseWhere(raw json.RawMessage) ([]DBWhere, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var list []DBWhere
	if raw[0] == '{' {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, BadRequest("where: %s", err)
		}
		for k, v := range m {
			list = append(list, DBWhere{Field: k, Op: "==", Value: v})
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Field < list[j].Field })
	} else if err := json.Unmarshal(raw, &list); err != nil {
		return nil, BadRequest("where: %s", err)
	}
	for i, w := range list {
		op, ok := whereOps[w.Op]
		if !ok || w.Field == "" {
			return nil, BadRequest("where[%d]: needs a field and an op among ==, !=, <, <=, >, >=, in, not-in, array-contains", i)
		}
		list[i].Op = op
		if op == "in" || op == "not-in" {
			if vs, ok := w.Value.([]any); !ok || len(vs) > maxInValues {
				return nil, BadRequest("where[%d]: %s takes a list of at most %d values", i, op, maxInValues)
			}
		}
	}
	return list, nil
}

// ParseOrder accepts "field", "-field" or {field, direction}.
func ParseOrder(raw json.RawMessage) (*DBOrder, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var o DBOrder
	var name string
	if json.Unmarshal(raw, &name) == nil {
		o.Field, o.Direction = name, "asc"
		if f, ok := strings.CutPrefix(name, "-"); ok {
			o.Field, o.Direction = f, "desc"
		}
	} else if err := json.Unmarshal(raw, &o); err != nil {
		return nil, BadRequest("order_by: %s", err)
	}
	if o.Direction == "" {
		o.Direction = "asc"
	}
	if o.Field == "" || (o.Direction != "asc" && o.Direction != "desc") {
		return nil, BadRequest("order_by needs a field and a direction asc or desc")
	}
	return &o, nil
}

// norm turns json.Number values into float64 so they compare with decoded filter values.
func norm(v any) any {
	switch t := v.(type) {
	case json.Number:
		f, _ := t.Float64()
		return f
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = norm(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[k] = norm(e)
		}
		return out
	}
	return v
}

func typeRank(v any) int {
	switch v.(type) {
	case nil:
		return 0
	case bool:
		return 1
	case float64:
		return 2
	case string:
		return 3
	}
	return 4
}

// compare orders two values of the same type; ok is false across types.
func compare(a, b any) (int, bool) {
	switch x := a.(type) {
	case float64:
		if y, ok := b.(float64); ok {
			switch {
			case x < y:
				return -1, true
			case x > y:
				return 1, true
			}
			return 0, true
		}
	case string:
		if y, ok := b.(string); ok {
			return strings.Compare(x, y), true
		}
	case bool:
		if y, ok := b.(bool); ok {
			if x == y {
				return 0, true
			}
			if !x {
				return -1, true
			}
			return 1, true
		}
	}
	return 0, false
}

func matches(doc map[string]any, w DBWhere) bool {
	v, ok := doc[w.Field]
	if !ok {
		return false
	}
	v, want := norm(v), norm(w.Value)
	switch w.Op {
	case "==":
		return reflect.DeepEqual(v, want)
	case "!=":
		return !reflect.DeepEqual(v, want)
	case "in", "not-in":
		found := false
		for _, e := range want.([]any) {
			found = found || reflect.DeepEqual(v, e)
		}
		return found == (w.Op == "in")
	case "array-contains":
		arr, _ := v.([]any)
		for _, e := range arr {
			if reflect.DeepEqual(e, want) {
				return true
			}
		}
		return false
	}
	c, ok := compare(v, want)
	if !ok {
		return false
	}
	switch w.Op {
	case "<":
		return c < 0
	case "<=":
		return c <= 0
	case ">":
		return c > 0
	}
	return c >= 0
}

func decodeObject(b []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	return m, nil
}

// DBQuery returns the readable documents of a collection that match every filter.
// An ordered query returns one page; an unordered one pages by path with Cursor.
func (s *Service) DBQuery(ctx context.Context, x *DBAccess, q DBQuery) ([]*DocDTO, string, error) {
	segs, err := splitPath(q.Collection, false)
	if err != nil {
		return nil, "", err
	}
	if q.Limit <= 0 {
		q.Limit = 100
	}
	q.Limit = min(q.Limit, 1000)
	docs, err := s.Store.Docs(ctx, x.ArtifactID, strings.Join(segs, "/"), "", maxDocs)
	if err != nil {
		return nil, "", err
	}
	type row struct {
		d *store.Doc
		m map[string]any
	}
	var rows []row
	for _, d := range docs {
		if !x.CanRead(d.Path) {
			continue
		}
		m, err := decodeObject([]byte(d.Data))
		if err != nil {
			continue
		}
		keep := true
		for _, w := range q.Where {
			keep = keep && matches(m, w)
		}
		if q.OrderBy != nil {
			_, has := m[q.OrderBy.Field]
			keep = keep && has
		}
		if keep {
			rows = append(rows, row{d, m})
		}
	}
	out := func(rs []row) []*DocDTO {
		list := make([]*DocDTO, 0, len(rs))
		for _, r := range rs {
			list = append(list, docDTO(r.d))
		}
		return list
	}
	if o := q.OrderBy; o != nil {
		sort.SliceStable(rows, func(i, j int) bool {
			a, b := norm(rows[i].m[o.Field]), norm(rows[j].m[o.Field])
			c, ok := compare(a, b)
			if !ok {
				c = typeRank(a) - typeRank(b)
			}
			if o.Direction == "desc" {
				c = -c
			}
			return c < 0
		})
		return out(rows[:min(len(rows), q.Limit)]), "", nil
	}
	// Byte order, whatever the database's collation, so the cursor is stable.
	sort.Slice(rows, func(i, j int) bool { return rows[i].d.Path < rows[j].d.Path })
	start := sort.Search(len(rows), func(i int) bool { return rows[i].d.Path > q.Cursor })
	rows = rows[start:]
	if len(rows) <= q.Limit {
		return out(rows), "", nil
	}
	rows = rows[:q.Limit]
	return out(rows), rows[len(rows)-1].d.Path, nil
}

func isDeleteMarker(v any) bool {
	m, ok := v.(map[string]any)
	if !ok || len(m) != 1 {
		return false
	}
	b, ok := m["__delete__"].(bool)
	return ok && b
}

// checkMarkers refuses {"__delete__": true} where it means nothing: in a set or inside an array.
func checkMarkers(v any, allowed bool) bool {
	switch t := v.(type) {
	case map[string]any:
		if isDeleteMarker(t) {
			return allowed
		}
		for _, e := range t {
			if !checkMarkers(e, allowed) {
				return false
			}
		}
	case []any:
		for _, e := range t {
			if !checkMarkers(e, false) {
				return false
			}
		}
	}
	return true
}

func deepMerge(base, patch map[string]any) map[string]any {
	if base == nil {
		base = map[string]any{}
	}
	for k, v := range patch {
		if isDeleteMarker(v) {
			delete(base, k)
			continue
		}
		if pm, ok := v.(map[string]any); ok {
			bm, _ := base[k].(map[string]any)
			base[k] = deepMerge(bm, pm)
			continue
		}
		base[k] = v
	}
	return base
}

func dbConflict(i int, op DBOp, msg string, current int64) *Error {
	return &Error{Status: http.StatusConflict, Code: "conflict", Message: fmt.Sprintf("ops[%d] %s %s: %s", i, op.Op, op.Path, msg),
		Extra: map[string]any{"path": op.Path, "current_version": current}}
}

func dbFull(msg string) *Error {
	return &Error{Status: http.StatusRequestEntityTooLarge, Code: "too_large", Message: msg}
}

// DBWrite applies ops atomically. With strict, every op on an existing document needs IfVersion.
func (s *Service) DBWrite(ctx context.Context, x *DBAccess, ops []DBOp, strict bool) ([]DBResult, error) {
	if len(ops) == 0 || len(ops) > maxDBOps {
		return nil, BadRequest("send 1 to %d ops", maxDBOps)
	}
	if err := s.demoPublicIDs(ctx, x.ArtifactID, x.UserID); err != nil {
		return nil, err
	}
	type prepared struct {
		segs  []string
		path  string
		patch map[string]any
	}
	prep := make([]prepared, len(ops))
	for i, op := range ops {
		segs, err := splitPath(op.Path, true)
		if err != nil {
			return nil, BadRequest("ops[%d]: %s", i, err.Error())
		}
		p := prepared{segs: segs, path: strings.Join(segs, "/")}
		switch op.Op {
		case "set", "merge", "update":
			if len(op.Data) > maxDocBytes {
				return nil, dbFull(fmt.Sprintf("ops[%d]: a document is limited to 256 KB", i))
			}
			if p.patch, err = decodeObject(op.Data); err != nil || p.patch == nil {
				return nil, BadRequest("ops[%d]: data must be a JSON object", i)
			}
			if !checkMarkers(p.patch, op.Op != "set") {
				return nil, BadRequest(`ops[%d]: {"__delete__": true} only works as a field value in merge or update, outside arrays`, i)
			}
		case "delete":
		default:
			return nil, BadRequest("ops[%d]: op must be set, merge, update or delete", i)
		}
		if !x.can(segs, true) {
			return nil, Forbidden("ops[%d]: the database rules do not let you write %s", i, p.path)
		}
		prep[i] = p
	}

	var results []DBResult
	err := s.Store.WriteDocs(ctx, x.ArtifactID, func(t store.DocTx) error {
		results = results[:0]
		n, size, err := t.Usage(ctx, "")
		if err != nil {
			return err
		}
		type usage struct {
			n    int
			size int64
		}
		private := map[string]*usage{}
		for i, op := range ops {
			p := prep[i]
			cur, err := t.Get(ctx, p.path)
			if err == store.ErrNotFound {
				cur = nil
			} else if err != nil {
				return err
			}
			var curVersion int64
			var curSize int
			if cur != nil {
				curVersion, curSize = cur.Version, len(cur.Data)
			}
			switch {
			case cur != nil && strict && op.IfVersion == 0:
				return dbConflict(i, op, "the document exists: read it and pass its version as if_version", curVersion)
			case op.IfVersion > 0 && cur == nil:
				return dbConflict(i, op, "the document no longer exists", 0)
			case op.IfVersion > 0 && cur.Version != op.IfVersion:
				return dbConflict(i, op, fmt.Sprintf("the document is at version %d, not %d", cur.Version, op.IfVersion), curVersion)
			case op.Op == "update" && cur == nil:
				return NotFound("document " + p.path)
			}
			var pu *usage
			if owner, ok := privateOwner(p.segs); ok {
				prefix := "data/users/" + owner + "/"
				if pu = private[prefix]; pu == nil {
					pn, ps, err := t.Usage(ctx, prefix)
					if err != nil {
						return err
					}
					pu = &usage{pn, ps}
					private[prefix] = pu
				}
			}
			if op.Op == "delete" {
				if cur != nil {
					if err := t.Delete(ctx, p.path); err != nil {
						return err
					}
					n, size = n-1, size-int64(curSize)
					if pu != nil {
						pu.n, pu.size = pu.n-1, pu.size-int64(curSize)
					}
				}
				results = append(results, DBResult{Path: p.path, Version: curVersion, Deleted: true})
				continue
			}
			data := p.patch
			if op.Op != "set" {
				data = deepMerge(nil, p.patch)
				if cur != nil {
					base, err := decodeObject([]byte(cur.Data))
					if err != nil {
						return err
					}
					data = deepMerge(base, p.patch)
				}
			}
			b, err := json.Marshal(data)
			if err != nil {
				return err
			}
			if len(b) > maxDocBytes {
				return dbFull(fmt.Sprintf("ops[%d]: a document is limited to 256 KB", i))
			}
			grow, isNew := int64(len(b)-curSize), cur == nil
			if (isNew && n >= maxDocs) || size+grow > maxDocData {
				return dbFull("this artifact's database is full")
			}
			if pu != nil && ((isNew && pu.n >= maxPrivateDocs) || pu.size+grow > maxPrivateData) {
				return dbFull("this person's private data is full")
			}
			d := &store.Doc{Path: p.path, Parent: strings.Join(p.segs[:len(p.segs)-1], "/"), Data: string(b),
				Version: curVersion + 1, UpdatedAt: store.Now(), UpdatedBy: x.UserID}
			if err := t.Put(ctx, d); err != nil {
				return err
			}
			if isNew {
				n++
			}
			size += grow
			if pu != nil {
				if isNew {
					pu.n++
				}
				pu.size += grow
			}
			results = append(results, DBResult{Path: p.path, Version: d.Version})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, r := range results {
		s.Events.Publish(Topic(x.ArtifactID), events.Event{Type: "db", Data: DBChange(r)})
	}
	return results, nil
}

// DBStrReplace edits one string field without resending it.
func (s *Service) DBStrReplace(ctx context.Context, x *DBAccess, path, field, oldStr, newStr string, all bool, ifVersion int64) (*DBResult, error) {
	if oldStr == "" || oldStr == newStr {
		return nil, BadRequest("old_str must be non-empty and differ from new_str")
	}
	d, err := s.DBGet(ctx, x, path)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, NotFound("document " + path)
	}
	m, err := decodeObject(d.Data)
	if err != nil {
		return nil, err
	}
	cur, ok := m[field].(string)
	if !ok {
		return nil, BadRequest("field %q is not a string", field)
	}
	switch n := strings.Count(cur, oldStr); {
	case n == 0:
		return nil, BadRequest("old_str does not occur in %s", field)
	case n > 1 && !all:
		return nil, BadRequest("old_str occurs %d times in %s: add context or set replace_all", n, field)
	}
	if ifVersion == 0 {
		ifVersion = d.Version
	}
	patch, _ := json.Marshal(map[string]string{field: strings.ReplaceAll(cur, oldStr, newStr)})
	res, err := s.DBWrite(ctx, x, []DBOp{{Op: "merge", Path: d.Path, Data: patch, IfVersion: ifVersion}}, true)
	if err != nil {
		return nil, err
	}
	return &res[0], nil
}

func (s *Service) DBUsage(ctx context.Context, x *DBAccess) (map[string]any, error) {
	n, size, err := s.Store.DocUsage(ctx, x.ArtifactID, "")
	if err != nil {
		return nil, err
	}
	return map[string]any{"documents": n, "bytes": size, "max_documents": maxDocs, "max_bytes": maxDocData}, nil
}

// DBRulesGet returns an artifact's rules (editors only); empty means the defaults.
func (s *Service) DBRulesGet(ctx context.Context, actor *Actor, id string) ([]DBRule, error) {
	a, _, err := s.Load(ctx, actor, id, "editor")
	if err != nil {
		return nil, err
	}
	raw, err := s.Store.DBRules(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	rules, _ := parseStoredRules(raw)
	if rules == nil {
		rules = []DBRule{}
	}
	return rules, nil
}

// DBRulesSet replaces an artifact's rules; an empty list restores the defaults.
func (s *Service) DBRulesSet(ctx context.Context, actor *Actor, id string, in []DBRule) ([]DBRule, error) {
	a, _, err := s.Load(ctx, actor, id, "editor")
	if err != nil {
		return nil, err
	}
	rules, _, err := normalizeRules(in)
	if err != nil {
		return nil, err
	}
	raw := ""
	if len(rules) > 0 {
		b, _ := json.Marshal(rules)
		raw = string(b)
	}
	if err := s.Store.SetDBRules(ctx, a.ID, raw, actor.UserID()); err != nil {
		return nil, err
	}
	s.Audit(ctx, actor, "artifact.db_rules", "artifact", a.ID, a.Title, map[string]any{"rules": len(rules)})
	s.Events.Publish(Topic(a.ID), events.Event{Type: "dbrules"})
	return rules, nil
}

// DBProfiles names the ids that are people with access to the artifact.
func (s *Service) DBProfiles(ctx context.Context, actor *Actor, id string, ids []string) (map[string]any, error) {
	if len(ids) > 64 {
		return nil, BadRequest("at most 64 ids")
	}
	a, _, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return nil, err
	}
	users, err := s.Store.UsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for uid, u := range users {
		if role, err := s.Role(ctx, a, &Actor{User: u}); err != nil || role == "" {
			continue
		}
		p := map[string]any{"id": u.ID, "name": u.Name, "avatar_url": u.AvatarURL, "guest": u.IsGuest()}
		if u.ID == actor.UserID() {
			p["email"] = u.Email
		}
		out[uid] = p
	}
	return out, nil
}

// copyDBRules gives a fork its source's rules.
func (s *Service) copyDBRules(ctx context.Context, from, to, by string) {
	if raw, err := s.Store.DBRules(ctx, from); err == nil && raw != "" {
		_ = s.Store.SetDBRules(ctx, to, raw, by)
	}
}
