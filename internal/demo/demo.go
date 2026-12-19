// Package demo seeds demo mode's showcase: fictional teammates and artifacts with history,
// comments and page data, spread over the past days, all made through the service layer.
package demo

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/qjoly/vitrine/internal/app"
	"github.com/qjoly/vitrine/internal/auth"
	"github.com/qjoly/vitrine/internal/store"
)

//go:embed all:data
var data embed.FS

type manifest struct {
	Account   person     `json:"account"`
	People    []person   `json:"people"`
	Artifacts []artifact `json:"artifacts"`
}

type person struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type artifact struct {
	Key         string    `json:"key"`
	ID          string    `json:"id"` // fixed id for links shared outside the demo; random when empty
	Owner       string    `json:"owner"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Icon        string    `json:"icon"`
	Tags        []string  `json:"tags"`
	Visibility  string    `json:"visibility"`
	Versions    []version `json:"versions"`
	Comments    []comment `json:"comments"`
	Shares      []share   `json:"shares"`
	Favorites   []mark    `json:"favorites"`
	Follows     []mark    `json:"follows"`
	Views       []mark    `json:"views"`
	Data        []kv      `json:"data"`
	DB          []doc     `json:"db"`
}

// version is a full directory (dir) or exact text edits to one file (edits).
type version struct {
	Ago     string `json:"ago"`
	By      string `json:"by"`
	Via     string `json:"via"`
	Client  string `json:"client"`
	Message string `json:"message"`
	Label   string `json:"label"`
	Dir     string `json:"dir"`
	File    string `json:"file"`
	Edits   []struct {
		Old string `json:"old"`
		New string `json:"new"`
	} `json:"edits"`
}

type comment struct {
	Ago      string      `json:"ago"`
	By       string      `json:"by"`
	Body     string      `json:"body"`
	Anchor   *app.Anchor `json:"anchor"`
	Version  int         `json:"version"`
	Replies  []comment   `json:"replies"`
	Resolved *mark       `json:"resolved"`
}

type share struct {
	Ago  string `json:"ago"`
	User string `json:"user"`
	Role string `json:"role"`
}

// mark is something a person does at a time: favorite, follow, view, resolve.
type mark struct {
	Ago  string `json:"ago"`
	User string `json:"user"`
}

type kv struct {
	Ago   string          `json:"ago"`
	By    string          `json:"by"`
	Scope string          `json:"scope"`
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

type doc struct {
	Ago  string          `json:"ago"`
	By   string          `json:"by"`
	Path string          `json:"path"`
	Data json.RawMessage `json:"data"`
}

// event is one seeding step, stamped `ago` before the seeding time.
type event struct {
	ago time.Duration
	run func(ctx context.Context) error
}

type seeder struct {
	svc    *app.Service
	known  map[string]bool // person keys
	users  map[string]*store.User
	ids    map[string]string // artifact key → id
	now    time.Time
	events []event
}

// Seed creates the demo account and the showcase on an empty database; it does nothing otherwise.
func Seed(ctx context.Context, svc *app.Service) error {
	if _, err := svc.Store.UserByEmail(ctx, svc.Cfg.Demo.Email); err == nil {
		return nil // seeded on an earlier start
	}
	n, err := svc.Store.CountUsers(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		svc.Log.Warn("demo mode: the database already has accounts, so the demo account and showcase were not created")
		return nil
	}
	raw, err := fs.ReadFile(data, "data/manifest.json")
	if err != nil {
		return err
	}
	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("demo manifest: %w", err)
	}
	s := &seeder{svc: svc, users: map[string]*store.User{}, ids: map[string]string{}, now: time.Now()}
	if err := s.plan(m); err != nil {
		return err
	}
	// Oldest first, so versions, replies and resolutions follow what they build on.
	sort.SliceStable(s.events, func(i, j int) bool { return s.events[i].ago > s.events[j].ago })
	for _, e := range s.events {
		since := store.Now()
		if err := e.run(ctx); err != nil {
			return err
		}
		if err := svc.Store.Backdate(ctx, since, s.now.Add(-e.ago).UnixMilli()); err != nil {
			return err
		}
	}
	svc.Log.Info("demo mode: seeded the showcase", "account", svc.Cfg.Demo.Email, "artifacts", len(s.ids))
	return nil
}

func (s *seeder) add(ago string, run func(ctx context.Context) error) error {
	d, err := parseAgo(ago)
	if err != nil {
		return err
	}
	s.events = append(s.events, event{d, run})
	return nil
}

// plan turns the manifest into timed events.
func (s *seeder) plan(m manifest) error {
	hash, err := auth.HashPassword(s.svc.Cfg.Demo.Password)
	if err != nil {
		return err
	}
	people := append([]person{{Key: "demo", Name: m.Account.Name, Email: s.svc.Cfg.Demo.Email}}, m.People...)
	s.known = map[string]bool{}
	for _, p := range people {
		s.known[p.Key] = true
	}
	if err := s.add("30d", func(ctx context.Context) error {
		for _, p := range people {
			// Teammates have no password: only the demo account can sign in.
			u := &store.User{Email: p.Email, Name: p.Name, Role: "member"}
			if p.Key == "demo" {
				u.PasswordHash = hash
			}
			if err := s.svc.Store.CreateUser(ctx, u); err != nil {
				return fmt.Errorf("demo user %s: %w", p.Email, err)
			}
			s.users[p.Key] = u
		}
		return nil
	}); err != nil {
		return err
	}
	for i := range m.Artifacts {
		if err := s.planArtifact(&m.Artifacts[i]); err != nil {
			return fmt.Errorf("demo artifact %s: %w", m.Artifacts[i].Key, err)
		}
	}
	return nil
}

func (s *seeder) planArtifact(a *artifact) error {
	if len(a.Versions) == 0 {
		return fmt.Errorf("no versions")
	}
	if err := s.checkPeople(a); err != nil {
		return err
	}
	for i, v := range a.Versions {
		if err := s.add(v.Ago, func(ctx context.Context) error { return s.publish(ctx, a, i, v) }); err != nil {
			return err
		}
	}
	for _, c := range a.Comments {
		if err := s.planComment(a, c, nil); err != nil {
			return err
		}
	}
	for _, sh := range a.Shares {
		if err := s.add(sh.Ago, func(ctx context.Context) error {
			_, err := s.svc.AddShare(ctx, s.actor(a.Owner), s.ids[a.Key], "user", s.users[sh.User].Email, sh.Role)
			return err
		}); err != nil {
			return err
		}
	}
	for _, f := range a.Favorites {
		if err := s.add(f.Ago, func(ctx context.Context) error { return s.svc.SetFavorite(ctx, s.actor(f.User), s.ids[a.Key], true) }); err != nil {
			return err
		}
	}
	for _, f := range a.Follows {
		if err := s.add(f.Ago, func(ctx context.Context) error { return s.svc.SetFollowing(ctx, s.actor(f.User), s.ids[a.Key], true) }); err != nil {
			return err
		}
	}
	for _, v := range a.Views {
		if err := s.add(v.Ago, func(ctx context.Context) error { return s.svc.Store.RecordView(ctx, s.users[v.User].ID, s.ids[a.Key]) }); err != nil {
			return err
		}
	}
	for _, d := range a.Data {
		if err := s.add(d.Ago, func(ctx context.Context) error { return s.setData(ctx, a, d) }); err != nil {
			return err
		}
	}
	for _, d := range a.DB {
		if err := s.add(d.Ago, func(ctx context.Context) error {
			x, err := s.svc.DBAccessFor(ctx, s.actor(d.By), s.ids[a.Key], "")
			if err != nil {
				return err
			}
			_, err = s.svc.DBWrite(ctx, x, []app.DBOp{{Op: "set", Path: s.expand(d.Path), Data: s.expandJSON(d.Data)}}, false)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// planComment schedules a thread (parent nil) or a reply, then its replies and resolution.
func (s *seeder) planComment(a *artifact, c comment, parent *string) error {
	id := new(string)
	if err := s.add(c.Ago, func(ctx context.Context) error {
		in := app.CommentInput{Body: c.Body, Anchor: c.Anchor}
		if parent != nil {
			in.ParentID = *parent
		}
		if c.Version > 0 {
			in.Version = strconv.Itoa(c.Version)
		}
		d, err := s.svc.AddComment(ctx, s.actor(c.By), s.ids[a.Key], in)
		if err != nil {
			return err
		}
		*id = d.ID
		return nil
	}); err != nil {
		return err
	}
	for _, r := range c.Replies {
		if err := s.planComment(a, r, id); err != nil {
			return err
		}
	}
	if r := c.Resolved; r != nil {
		return s.add(r.Ago, func(ctx context.Context) error {
			on := true
			_, err := s.svc.UpdateComment(ctx, s.actor(r.User), *id, nil, &on)
			return err
		})
	}
	return nil
}

// checkPeople fails on a person key the manifest does not define.
func (s *seeder) checkPeople(a *artifact) error {
	keys := []string{a.Owner}
	for _, v := range a.Versions {
		keys = append(keys, v.By)
	}
	var walk func([]comment)
	walk = func(cs []comment) {
		for _, c := range cs {
			keys = append(keys, c.By)
			if c.Resolved != nil {
				keys = append(keys, c.Resolved.User)
			}
			walk(c.Replies)
		}
	}
	walk(a.Comments)
	for _, x := range a.Shares {
		keys = append(keys, x.User)
	}
	for _, x := range append(append(append([]mark{}, a.Favorites...), a.Follows...), a.Views...) {
		keys = append(keys, x.User)
	}
	for _, x := range a.Data {
		keys = append(keys, x.By)
	}
	for _, x := range a.DB {
		keys = append(keys, x.By)
	}
	for _, k := range keys {
		if !s.known[k] {
			return fmt.Errorf("unknown person %q", k)
		}
	}
	return nil
}

func (s *seeder) actor(key string) *app.Actor {
	return &app.Actor{User: s.users[key], Via: "web"}
}

func (s *seeder) publish(ctx context.Context, a *artifact, i int, v version) error {
	actor := &app.Actor{User: s.users[v.By], Via: v.Via, Client: v.Client}
	if actor.Via == "" {
		actor.Via = "web"
	}
	if i == 0 {
		files, err := s.files(v.Dir)
		if err != nil {
			return err
		}
		vis := a.Visibility
		if vis == "public" {
			vis = "private" // demo mode refuses public links to everyone: set below, past the service
		}
		d, err := s.svc.Create(ctx, actor, app.CreateInput{ID: a.ID, Title: a.Title, Description: a.Description, Icon: a.Icon, Tags: a.Tags,
			Visibility: vis, Files: files, Message: v.Message, Label: v.Label})
		if err != nil {
			return err
		}
		s.ids[a.Key] = d.ID
		if a.Visibility == "public" {
			art, err := s.svc.Store.Artifact(ctx, d.ID)
			if err != nil {
				return err
			}
			art.Visibility = "public"
			return s.svc.Store.UpdateArtifact(ctx, art)
		}
		return nil
	}
	id := s.ids[a.Key]
	cur, err := s.svc.Get(ctx, actor, id)
	if err != nil {
		return err
	}
	if v.Dir != "" {
		files, err := s.files(v.Dir)
		if err != nil {
			return err
		}
		_, _, err = s.svc.Publish(ctx, actor, id, app.PublishInput{BaseVersion: cur.Version.ID, Files: files, Replace: true, Message: v.Message, Label: v.Label})
		return err
	}
	edits := make([]app.TextEdit, len(v.Edits))
	for j, e := range v.Edits {
		edits[j] = app.TextEdit{OldText: e.Old, NewText: s.expand(e.New)}
	}
	_, _, err = s.svc.Edit(ctx, actor, id, cur.Version.ID, v.File, edits, v.Message, nil)
	return err
}

// files reads one version's directory, filling in links to other artifacts.
func (s *seeder) files(dir string) (map[string][]byte, error) {
	root := path.Join("data", dir)
	out := map[string][]byte{}
	err := fs.WalkDir(data, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(data, p)
		if err != nil {
			return err
		}
		out[strings.TrimPrefix(p, root+"/")] = []byte(s.expand(string(b)))
		return nil
	})
	if err == nil && len(out) == 0 {
		err = fmt.Errorf("%s is empty", dir)
	}
	return out, err
}

func (s *seeder) setData(ctx context.Context, a *artifact, d kv) error {
	scope := d.Scope
	if scope == "" {
		scope = "shared"
	}
	c := &app.ViewClaims{A: s.ids[a.Key], U: s.users[d.By].ID}
	return s.svc.RuntimeKVSet(ctx, c, scope, s.expand(d.Key), s.expandJSON(d.Value))
}

var (
	placeholder = regexp.MustCompile(`\{\{(url|site|user|name|ms|iso):([^}]+)\}\}`)
	quotedMS    = regexp.MustCompile(`"(\{\{ms:[^}]+\}\})"`)
)

// expand fills {{url:artifact}}, {{site:/path}}, {{user:person}} (id), {{name:person}}, {{ms:ago}} (epoch ms) and {{iso:ago}}.
func (s *seeder) expand(text string) string {
	return placeholder.ReplaceAllStringFunc(text, func(m string) string {
		p := placeholder.FindStringSubmatch(m)
		switch p[1] {
		case "url":
			if id := s.ids[p[2]]; id != "" {
				return s.svc.ArtifactURL(id)
			}
		case "site":
			return s.svc.Cfg.PublicURL.String() + p[2]
		case "user":
			if u := s.users[p[2]]; u != nil {
				return u.ID
			}
		case "name":
			if u := s.users[p[2]]; u != nil {
				return u.Name
			}
		case "ms":
			if d, err := parseAgo(p[2]); err == nil {
				return strconv.FormatInt(s.now.Add(-d).UnixMilli(), 10)
			}
		case "iso":
			if d, err := parseAgo(p[2]); err == nil {
				return s.now.Add(-d).UTC().Format(time.RFC3339)
			}
		}
		return m
	})
}

// expandJSON expands placeholders in a JSON value; a string that is only {{ms:…}} becomes a number.
func (s *seeder) expandJSON(raw json.RawMessage) json.RawMessage {
	return json.RawMessage(s.expand(quotedMS.ReplaceAllString(string(raw), "$1")))
}

// parseAgo reads durations such as "3d4h", "2h30m" or "45m".
func parseAgo(v string) (time.Duration, error) {
	days := 0
	if i := strings.IndexByte(v, 'd'); i >= 0 {
		n, err := strconv.Atoi(v[:i])
		if err != nil {
			return 0, fmt.Errorf("bad duration %q", v)
		}
		days, v = n, v[i+1:]
	}
	d := time.Duration(0)
	if v != "" {
		var err error
		if d, err = time.ParseDuration(v); err != nil {
			return 0, fmt.Errorf("bad duration %q", v)
		}
	}
	return time.Duration(days)*24*time.Hour + d, nil
}
