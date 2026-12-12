package app

import (
	"context"
	"log/slog"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/qjoly/vitrine/internal/config"
	"github.com/qjoly/vitrine/internal/db"
	"github.com/qjoly/vitrine/internal/events"
	"github.com/qjoly/vitrine/internal/mail"
	"github.com/qjoly/vitrine/internal/store"
)

type outbox struct {
	mu   sync.Mutex
	sent []mail.Message
}

func (o *outbox) Send(m mail.Message) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.sent = append(o.sent, m)
}

func (o *outbox) take() map[string]mail.Message {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := map[string]mail.Message{}
	for _, m := range o.sent {
		out[m.To] = m
	}
	o.sent = nil
	return out
}

func digestService(t *testing.T, path string) (*Service, *outbox) {
	t.Helper()
	d, err := db.Open("sqlite://" + path)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	pub, _ := url.Parse("https://vitrine.example.com")
	box := &outbox{}
	cfg := &config.Config{PublicURL: pub, AllowPublic: true, Digest: config.Digest{Weekday: time.Monday, Hour: 8}}
	return &Service{Cfg: cfg, Store: store.New(d), Events: events.New(), Mail: box, Log: slog.New(slog.DiscardHandler)}, box
}

func TestDigestOnlyListsWhatTheReaderCanOpen(t *testing.T) {
	ctx := context.Background()
	s, box := digestService(t, filepath.Join(t.TempDir(), "d.db"))
	user := func(name, role string, groups ...string) *store.User {
		u := &store.User{Email: strings.ToLower(name) + "@example.com", Name: name, Role: role, Groups: groups}
		if err := s.Store.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	alice, bob, carol := user("Alice", "member"), user("Bob", "member", "eng"), user("Carol", "member")
	gina, hank := user("Gina", "guest"), user("Hank", "guest")
	dave := user("Dave", "member")
	dave.Disabled = true
	_ = s.Store.UpdateUser(ctx, dave)

	art := func(owner *store.User, title, vis string) *store.Artifact {
		a := &store.Artifact{OwnerID: owner.ID, Title: title, Visibility: vis}
		if _, err := s.Store.CreateArtifact(ctx, a, &store.NewVersion{Files: map[string][]byte{"index.html": []byte("x")}, AuthorID: owner.ID}); err != nil {
			t.Fatal(err)
		}
		return a
	}
	share := func(a *store.Artifact, typ, principal string) {
		if err := s.Store.PutShare(ctx, &store.Share{ArtifactID: a.ID, PrincipalType: typ, Principal: principal, Role: "viewer"}); err != nil {
			t.Fatal(err)
		}
	}
	art(alice, "Private notes", "private")
	forBob := art(alice, "For Bob", "private")
	share(forBob, "user", bob.ID)
	share(art(alice, "Eng only", "private"), "group", "eng")
	orgPage := art(alice, "Org page", "org")
	art(alice, "Public page", "public")
	share(art(alice, "For Gina", "private"), "user", gina.ID)
	_ = s.Store.SetDeleted(ctx, art(alice, "Trashed", "org").ID, true)
	tpl := art(alice, "A template", "org")
	tpl.IsTemplate = true
	_ = s.Store.UpdateArtifact(ctx, tpl)
	old := art(alice, "Old page", "org")
	if _, err := s.Store.DB.Q().Exec(ctx, `UPDATE artifacts SET created_at = ? WHERE id = ?`, time.Now().Add(-10*24*time.Hour).UnixMilli(), old.ID); err != nil {
		t.Fatal(err)
	}
	art(bob, "Bob's own", "org")

	for _, u := range []*store.User{bob, carol} {
		_ = s.Store.RecordView(ctx, u.ID, orgPage.ID)
	}
	_ = s.Store.RecordView(ctx, alice.ID, orgPage.ID)
	if err := s.Store.CreateComment(ctx, &store.Comment{ArtifactID: forBob.ID, AuthorID: bob.ID, Body: "Nice"}); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	since, until := now.Add(-digestSpan), now.Add(time.Minute)
	newTitles := func(u *store.User) []string {
		t.Helper()
		d, err := s.Digest(ctx, u, since, until)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range d.New {
			out = append(out, p.Title)
		}
		slices.Sort(out)
		return out
	}
	allowed := map[string][]string{
		alice.ID: {"Bob's own"},
		bob.ID:   {"Eng only", "For Bob", "Org page", "Public page"}, // user and group shares, org, public
		carol.ID: {"Bob's own", "Org page", "Public page"},
		gina.ID:  {"For Gina"}, // guests: shared with them only, not org or public
		hank.ID:  nil,
	}
	for _, u := range []*store.User{alice, bob, carol, gina, hank} {
		if got := newTitles(u); !slices.Equal(got, allowed[u.ID]) {
			t.Errorf("%s sees %q, want %q", u.Name, got, allowed[u.ID])
		}
	}

	// The most viewed new page comes first; the owner's own visit is not counted.
	d, _ := s.Digest(ctx, carol, since, until)
	if d.New[0].Title != "Org page" || d.New[0].Viewers != 2 || d.New[0].Owner != "Alice" {
		t.Fatalf("ranking: %+v", d.New[0])
	}
	d, _ = s.Digest(ctx, alice, since, until)
	if len(d.Yours) != 2 || d.Yours[0].Title != "Org page" || d.Yours[0].NewViewers != 2 || d.Yours[1].Title != "For Bob" || d.Yours[1].NewComments != 1 {
		t.Fatalf("alice's pages: %+v", d.Yours)
	}

	// Access lost before Monday means the page is gone from the digest.
	_ = s.Store.DeleteShare(ctx, forBob.ID, "user", bob.ID)
	orgPage.Visibility = "private"
	_ = s.Store.UpdateArtifact(ctx, orgPage)
	if got := newTitles(bob); slices.Contains(got, "For Bob") || slices.Contains(got, "Org page") {
		t.Fatalf("revoked pages still listed for bob: %q", got)
	}
	if got := newTitles(carol); slices.Contains(got, "Org page") {
		t.Fatalf("private page listed for carol: %q", got)
	}

	// Sending: Carol opted out, Dave is disabled, Hank has nothing to read.
	_ = s.Store.SaveNotifyPrefs(ctx, carol.ID, &store.Prefs{Email: true, Digest: false})
	n, err := s.SendDigests(ctx, since, until)
	if err != nil {
		t.Fatal(err)
	}
	sent := box.take()
	var to []string
	for k := range sent {
		to = append(to, k)
	}
	slices.Sort(to)
	if want := []string{"alice@example.com", "bob@example.com", "gina@example.com"}; n != 3 || !slices.Equal(to, want) {
		t.Fatalf("sent %d to %q, want %q", n, to, want)
	}
	titles := []string{"Private notes", "For Bob", "Eng only", "Org page", "Public page", "For Gina", "Trashed", "A template", "Old page", "Bob's own"}
	for _, u := range []*store.User{alice, bob, gina} {
		m := sent[u.Email]
		for _, title := range titles {
			listed := strings.Contains(m.Body, "- "+title+",")
			if listed && !slices.Contains(newTitles(u), title) {
				t.Errorf("%s's email lists %q", u.Name, title)
			}
		}
	}
	if !strings.Contains(sent[gina.Email].Body, "For Gina, by Alice") || strings.Contains(sent[gina.Email].Body, "alice@") {
		t.Fatalf("gina's email: %s", sent[gina.Email].Body)
	}
}

func TestDigestWeekIsSentOnce(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "w.db")
	s, box := digestService(t, path)
	replica, _ := digestService(t, path)
	u := &store.User{Email: "ada@example.com", Name: "Ada"}
	_ = s.Store.CreateUser(ctx, u)
	a := &store.Artifact{OwnerID: u.ID, Title: "Plan", Visibility: "org"}
	_, _ = s.Store.CreateArtifact(ctx, a, &store.NewVersion{Files: map[string][]byte{"index.html": []byte("x")}, AuthorID: u.ID})
	_, _ = s.Store.DB.Q().Exec(ctx, `UPDATE artifacts SET created_at = ?`, time.Now().Add(-time.Hour).UnixMilli())

	at := func(v string) time.Time {
		x, err := time.Parse(time.RFC3339, v)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	for i, c := range []struct {
		svc  *Service
		now  string
		want bool
	}{
		{s, "2026-12-14T07:59:00Z", false},       // not yet
		{s, "2026-12-14T08:01:00Z", true},        // due
		{s, "2026-12-14T08:02:00Z", false},       // already sent
		{replica, "2026-12-14T09:00:00Z", false}, // another replica, same week
		{s, "2026-12-20T09:00:00Z", false},       // Sunday, same week
		{s, "2026-12-22T09:00:00Z", false},       // Tuesday after a day of downtime: skipped
		{replica, "2026-12-28T08:00:00Z", true},  // next week, whoever comes first
	} {
		if got := c.svc.digestTick(ctx, at(c.now)); got != c.want {
			t.Fatalf("%d: tick at %s = %v, want %v", i, c.now, got, c.want)
		}
	}
	box.take()

	// On request: the reader only, and only when the digest is on.
	_ = s.Store.CreateUser(ctx, &store.User{Email: "bo@example.com"})
	if ok, err := s.SendDigestNow(ctx, &Actor{User: u}); err != nil || ok {
		t.Fatalf("nothing new for ada: %v %v", ok, err)
	}
	reader, _ := s.Store.UserByEmail(ctx, "bo@example.com")
	if ok, err := s.SendDigestNow(ctx, &Actor{User: reader}); err != nil || !ok {
		t.Fatalf("send now: %v %v", ok, err)
	}
	if got := box.take(); len(got) != 1 || got["bo@example.com"].Subject != "This week on Vitrine" {
		t.Fatalf("sent: %v", got)
	}
	s.Cfg.Digest.Off = true
	if _, err := s.SendDigestNow(ctx, &Actor{User: reader}); AsError(err).Status != 400 {
		t.Fatalf("digest off: %v", err)
	}
}
