package app

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/qjoly/vitrine/internal/events"
	"github.com/qjoly/vitrine/internal/live"
	"github.com/qjoly/vitrine/internal/render"
	"github.com/qjoly/vitrine/internal/store"
)

const (
	liveIdle  = time.Minute // autosave after this long without edits
	liveKeep  = 500         // updates kept per file for editors catching up
	liveFiles = 100         // files open at once in a session
	livePush  = 500         // updates per push
)

// LiveTopic carries co-editing events; only editors subscribe to it.
func LiveTopic(artifactID string) string { return "live:" + artifactID }

type liveFile struct {
	doc   *live.Doc
	orig  string // text in the base version
	isNew bool   // not in the base version yet
}

// liveSession holds the files editors are changing together, until they are saved as a version.
type liveSession struct {
	mu     sync.Mutex
	id     string
	base   string // version the open files start from
	files  map[string]*liveFile
	peers  int // open editor streams
	rev    int64
	dirty  bool
	editor *store.User // last to change the text: author of autosaves
	idle   *time.Timer
	closed bool
}

type liveHub struct {
	mu       sync.Mutex
	sessions map[string]*liveSession
}

type LiveFile struct {
	Path    string `json:"path"`
	Text    string `json:"text"`
	Version int    `json:"version"`
	Base    string `json:"base"`
	New     bool   `json:"new,omitempty"`
	Pending bool   `json:"pending"` // the session has unsaved edits
}

type LiveUpdates struct {
	Path    string        `json:"path"`
	From    int           `json:"from"`
	Updates []live.Update `json:"updates"`
}

var errLiveClosed = &Error{Status: 409, Code: "live_closed", Message: "the live session ended; open the file again"}

func (s *Service) liveArtifact(ctx context.Context, actor *Actor, id string) (*store.Artifact, error) {
	a, _, err := s.Load(ctx, actor, id, "editor")
	switch {
	case err != nil:
		return nil, err
	case a.DeletedAt > 0:
		return nil, BadRequest("the artifact is in the trash; restore it first")
	case a.CurrentVersionID == "":
		return nil, BadRequest("publish a first version before editing live")
	}
	return a, nil
}

// liveLock returns the artifact's session locked, creating it when asked.
func (s *Service) liveLock(a *store.Artifact, create bool) *liveSession {
	for {
		s.live.mu.Lock()
		x := s.live.sessions[a.ID]
		if x == nil && create {
			if s.live.sessions == nil {
				s.live.sessions = map[string]*liveSession{}
			}
			x = &liveSession{id: a.ID, base: a.CurrentVersionID, files: map[string]*liveFile{}}
			x.idle = time.AfterFunc(liveIdle, func() { s.liveIdle(x) })
			s.live.sessions[a.ID] = x
		}
		s.live.mu.Unlock()
		if x == nil {
			return nil
		}
		x.mu.Lock()
		if !x.closed {
			return x
		}
		x.mu.Unlock()
	}
}

// liveClose drops the session; x.mu is held.
func (s *Service) liveClose(x *liveSession) {
	x.closed = true
	x.idle.Stop()
	s.live.mu.Lock()
	if s.live.sessions[x.id] == x {
		delete(s.live.sessions, x.id)
	}
	s.live.mu.Unlock()
}

func (s *Service) liveEvent(x *liveSession, typ string, data any) {
	s.Events.Publish(LiveTopic(x.id), events.Event{Type: typ, Data: data})
}

// liveSettle saves what is pending and closes the session once nobody edits; x.mu is held.
func (s *Service) liveSettle(x *liveSession) {
	if x.dirty {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := s.liveFlush(ctx, x, nil, ""); err != nil {
			s.Log.Error("live autosave", "artifact", x.id, "err", err)
			s.liveEvent(x, "error", map[string]string{"message": "Autosave failed: " + err.Error()})
		}
	}
	if x.peers == 0 {
		s.liveClose(x)
	}
}

func (s *Service) liveIdle(x *liveSession) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if !x.closed {
		s.liveSettle(x)
	}
}

// liveFlush saves the changed files as a version on top of the session's base; x.mu is held.
func (s *Service) liveFlush(ctx context.Context, x *liveSession, actor *Actor, message string) (*store.Version, error) {
	files := map[string][]byte{}
	for p, f := range x.files {
		if t := f.doc.String(); f.isNew || t != f.orig {
			files[p] = []byte(t)
		}
	}
	x.dirty = false
	if len(files) == 0 {
		return nil, nil
	}
	by := &Actor{User: x.editor, Via: "live"}
	if actor != nil {
		by.User, by.Client = actor.User, actor.Client
	}
	if message == "" {
		message = "Live edits"
	}
	nv := s.newVersion(by, files)
	nv.ArtifactID, nv.BaseVersion, nv.Message = x.id, x.base, message
	v, err := s.Store.CreateVersion(ctx, nv)
	if err != nil {
		x.dirty = true
		return nil, err
	}
	for p, t := range files {
		x.files[p].orig, x.files[p].isNew = string(t), false
	}
	x.base = v.ID
	if _, _, err := s.afterVersion(ctx, by, x.id, v); err != nil {
		s.Log.Error("live version", "artifact", x.id, "err", err)
	}
	s.liveEvent(x, "saved", map[string]any{"id": v.ID, "number": v.Number})
	return v, nil
}

// liveSync moves the session onto the artifact's current version when another write got there first; x.mu is held.
func (s *Service) liveSync(ctx context.Context, x *liveSession, cur string) error {
	if x.base == cur {
		return nil
	}
	if x.dirty {
		// Live edits win over a write that skipped them: it stays in the history.
		x.base = cur
		if _, err := s.liveFlush(ctx, x, nil, ""); err != nil {
			return err
		}
	} else {
		x.base = cur
	}
	for p, f := range x.files {
		_, data, err := s.Store.ReadFile(ctx, x.base, p)
		if errors.Is(err, store.ErrNotFound) {
			delete(x.files, p)
			s.liveEvent(x, "gone", map[string]string{"path": p})
			continue
		}
		if err != nil {
			return err
		}
		f.orig, f.isNew = live.Normalize(string(data)), false
		from := f.doc.Version()
		if u, changed := f.doc.Set(f.orig); changed {
			x.rev++
			s.liveEvent(x, "updates", LiveUpdates{Path: p, From: from, Updates: []live.Update{u}})
		}
	}
	return nil
}

// liveHold saves pending live edits before a write so it builds on them.
// done, called once the write ends, moves the session onto its result.
func (s *Service) liveHold(ctx context.Context, a *store.Artifact) (done func(), err error) {
	x := s.liveLock(a, false)
	if x == nil {
		return func() {}, nil
	}
	if err := s.liveSync(ctx, x, a.CurrentVersionID); err != nil {
		x.mu.Unlock()
		return nil, err
	}
	if x.dirty {
		if _, err := s.liveFlush(ctx, x, nil, ""); err != nil {
			x.mu.Unlock()
			return nil, err
		}
	}
	a.CurrentVersionID = x.base
	return func() {
		defer x.mu.Unlock()
		ctx := context.WithoutCancel(ctx)
		if cur, err := s.Store.Artifact(ctx, x.id); err == nil {
			if err := s.liveSync(ctx, x, cur.CurrentVersionID); err != nil {
				s.Log.Error("live rebase", "artifact", x.id, "err", err)
			}
		}
	}, nil
}

// LiveAttach counts an editor's open stream; release saves pending edits once the last one leaves.
func (s *Service) LiveAttach(ctx context.Context, actor *Actor, id string) (*store.Artifact, func(), error) {
	a, err := s.liveArtifact(ctx, actor, id)
	if err != nil {
		return nil, nil, err
	}
	x := s.liveLock(a, true)
	defer x.mu.Unlock()
	if err := s.liveSync(ctx, x, a.CurrentVersionID); err != nil {
		return nil, nil, err
	}
	x.peers++
	return a, func() {
		x.mu.Lock()
		defer x.mu.Unlock()
		if x.closed {
			return
		}
		if x.peers--; x.peers == 0 {
			s.liveSettle(x)
		}
	}, nil
}

// LiveOpen loads a file for co-editing; a missing text file is created.
func (s *Service) LiveOpen(ctx context.Context, actor *Actor, id, p string) (*LiveFile, error) {
	a, err := s.liveArtifact(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if p, err = store.CleanPath(p); err != nil {
		return nil, BadRequest("%v", err)
	}
	x := s.liveLock(a, true)
	defer x.mu.Unlock()
	if err := s.liveSync(ctx, x, a.CurrentVersionID); err != nil {
		return nil, err
	}
	f := x.files[p]
	if f == nil {
		if len(x.files) >= liveFiles {
			return nil, BadRequest("at most %d files can be edited live at once", liveFiles)
		}
		fm, data, err := s.Store.ReadFile(ctx, x.base, p)
		switch {
		case errors.Is(err, store.ErrNotFound):
			if !render.IsText(render.ContentType(p)) {
				return nil, BadRequest("%s is not a text file", p)
			}
			f = &liveFile{isNew: true}
		case err != nil:
			return nil, err
		case !render.IsText(fm.ContentType):
			return nil, BadRequest("%s is not a text file", p)
		default:
			f = &liveFile{orig: live.Normalize(string(data))}
		}
		f.doc = live.NewDoc(f.orig, int(s.Cfg.MaxFileSize))
		x.files[p] = f
		if f.isNew {
			x.dirty, x.editor = true, actor.User
			x.idle.Reset(liveIdle)
			s.liveEvent(x, "file", map[string]string{"path": p})
		}
	}
	return &LiveFile{Path: p, Text: f.doc.String(), Version: f.doc.Version(), Base: x.base, New: f.isNew, Pending: x.dirty}, nil
}

func (s *Service) liveOpenFile(ctx context.Context, actor *Actor, id, p string) (*liveSession, *liveFile, error) {
	a, err := s.liveArtifact(ctx, actor, id)
	if err != nil {
		return nil, nil, err
	}
	x := s.liveLock(a, false)
	if x == nil {
		return nil, nil, errLiveClosed
	}
	if err := s.liveSync(ctx, x, a.CurrentVersionID); err != nil {
		x.mu.Unlock()
		return nil, nil, err
	}
	f := x.files[p]
	if f == nil {
		x.mu.Unlock()
		return nil, nil, errLiveClosed
	}
	return x, f, nil
}

// LivePull returns a file's updates after version.
func (s *Service) LivePull(ctx context.Context, actor *Actor, id, p string, version int) (*LiveUpdates, error) {
	x, f, err := s.liveOpenFile(ctx, actor, id, p)
	if err != nil {
		return nil, err
	}
	defer x.mu.Unlock()
	ups, err := f.doc.Since(version)
	if err != nil {
		return nil, &Error{Status: 409, Code: "live_reset", Message: err.Error()}
	}
	return &LiveUpdates{Path: p, From: version, Updates: ups}, nil
}

// LivePush applies an editor's updates made against version and relays them to the others.
func (s *Service) LivePush(ctx context.Context, actor *Actor, id, p string, version int, ups []live.Update) (int, error) {
	if len(ups) == 0 || len(ups) > livePush {
		return 0, BadRequest("send 1 to %d updates", livePush)
	}
	for _, u := range ups {
		if u.ClientID == "" || len(u.ClientID) > 64 {
			return 0, BadRequest("each update needs a clientID of 1-64 bytes")
		}
	}
	x, f, err := s.liveOpenFile(ctx, actor, id, p)
	if err != nil {
		return 0, err
	}
	defer x.mu.Unlock()
	if err := f.doc.Push(version, ups); errors.Is(err, live.ErrBehind) {
		return 0, &Error{Status: 409, Code: "behind", Message: "pull the updates made since your version, then push again",
			Extra: map[string]any{"version": f.doc.Version()}}
	} else if err != nil {
		return 0, BadRequest("%v", err)
	}
	f.doc.Trim(liveKeep)
	x.dirty, x.editor = true, actor.User
	x.rev++
	x.idle.Reset(liveIdle)
	s.liveEvent(x, "updates", LiveUpdates{Path: p, From: version, Updates: ups})
	return f.doc.Version(), nil
}

// LiveSave saves pending live edits as a version now; nil when there was nothing to save.
func (s *Service) LiveSave(ctx context.Context, actor *Actor, id, message string) (*store.Version, error) {
	a, err := s.liveArtifact(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	x := s.liveLock(a, false)
	if x == nil {
		return nil, nil
	}
	defer x.mu.Unlock()
	if err := s.liveSync(ctx, x, a.CurrentVersionID); err != nil {
		return nil, err
	}
	if !x.dirty {
		return nil, nil
	}
	return s.liveFlush(ctx, x, &Actor{User: actor.User, Client: actor.Client}, message)
}

// LiveSaveAll saves every session's pending edits, before the server stops.
func (s *Service) LiveSaveAll(ctx context.Context) {
	s.live.mu.Lock()
	list := slices.Collect(maps.Values(s.live.sessions))
	s.live.mu.Unlock()
	for _, x := range list {
		x.mu.Lock()
		if !x.closed && x.dirty {
			if _, err := s.liveFlush(ctx, x, nil, ""); err != nil {
				s.Log.Error("live save on shutdown", "artifact", x.id, "err", err)
			}
		}
		x.mu.Unlock()
	}
}

// LiveFlush saves pending live edits before an editor's agent reads the live version, so it can build on them.
func (s *Service) LiveFlush(ctx context.Context, actor *Actor, id, ref string) {
	if ref != "" {
		return
	}
	a, _, err := s.Load(ctx, actor, id, "editor")
	if err != nil {
		return
	}
	s.live.mu.Lock()
	x := s.live.sessions[a.ID]
	s.live.mu.Unlock()
	if x == nil {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if !x.closed && x.dirty {
		if _, err := s.liveFlush(ctx, x, nil, ""); err != nil {
			s.Log.Error("live flush", "artifact", a.ID, "err", err)
		}
	}
}

// LiveDraft returns the unsaved text of changed files for an editor previewing version, and a revision that changes with it.
func (s *Service) LiveDraft(ctx context.Context, a *store.Artifact, u *store.User, version string) (map[string][]byte, int64) {
	if u == nil {
		return nil, 0
	}
	if role, err := s.Role(ctx, a, &Actor{User: u}); err != nil || rank(role) < rank("editor") {
		return nil, 0
	}
	s.live.mu.Lock()
	x := s.live.sessions[a.ID]
	s.live.mu.Unlock()
	if x == nil {
		return nil, 0
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.closed || x.base != version {
		return nil, 0
	}
	out := map[string][]byte{}
	for p, f := range x.files {
		if t := f.doc.String(); f.isNew || t != f.orig {
			out[p] = []byte(t)
		}
	}
	return out, x.rev
}
