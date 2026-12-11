package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/qjoly/vitrine/internal/db"
)

// testStore opens a migrated database: VITRINE_TEST_POSTGRES_STORE (an empty Postgres) or a temp SQLite file.
func testStore(t *testing.T) *Store {
	url := os.Getenv("VITRINE_TEST_POSTGRES_STORE")
	if url == "" {
		url = "sqlite://" + filepath.Join(t.TempDir(), "s.db")
	}
	d, err := db.Open(url)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return New(d)
}

func TestNotificationStore(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	u := &User{Email: "u@example.com"}
	if err := s.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	a := &Artifact{OwnerID: u.ID, Title: "A"}
	if _, err := s.CreateArtifact(ctx, a, &NewVersion{Files: map[string][]byte{"index.html": []byte("x")}, AuthorID: u.ID}); err != nil {
		t.Fatal(err)
	}

	if on, set, err := s.Follow(ctx, u.ID, a.ID); err != nil || set || on {
		t.Fatalf("no choice yet: %v %v %v", on, set, err)
	}
	for _, on := range []bool{true, false} {
		if err := s.SetFollow(ctx, u.ID, a.ID, on); err != nil {
			t.Fatal(err)
		}
	}
	if f, err := s.Follows(ctx, a.ID); err != nil || len(f) != 1 || f[u.ID] {
		t.Fatalf("upsert keeps one muted row: %v %v", f, err)
	}

	n := func(kind, ref string) *Notification {
		return &Notification{UserID: u.ID, ArtifactID: a.ID, Kind: kind, Ref: ref}
	}
	if created, err := s.AddNotification(ctx, n("version", "2"), true); err != nil || !created {
		t.Fatalf("first version: %v %v", created, err)
	}
	if created, err := s.AddNotification(ctx, n("version", "3"), true); err != nil || created {
		t.Fatalf("unread versions coalesce: %v %v", created, err)
	}
	c1, c2 := n("comment", "c1"), n("reply", "c2")
	for _, x := range []*Notification{c1, c2} {
		if _, err := s.AddNotification(ctx, x, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.MarkNotificationsRead(ctx, u.ID, []string{c1.ID}); err != nil {
		t.Fatal(err)
	}
	if list, err := s.Notifications(ctx, u.ID, true, 10); err != nil || len(list) != 2 {
		t.Fatalf("two unread left: %d %v", len(list), err)
	}
	if err := s.DeleteNotifications(ctx, a.ID, []string{"c1", "c2"}); err != nil {
		t.Fatal(err)
	}
	list, err := s.Notifications(ctx, u.ID, false, 10)
	if err != nil || len(list) != 1 || list[0].Ref != "3" {
		t.Fatalf("only the coalesced version is left: %+v %v", list, err)
	}

	if on, err := s.NotifyEmail(ctx, u.ID); err != nil || !on {
		t.Fatalf("email defaults on: %v %v", on, err)
	}
	for _, on := range []bool{false, true, false} {
		if err := s.SetNotifyEmail(ctx, u.ID, on); err != nil {
			t.Fatal(err)
		}
	}
	if on, _ := s.NotifyEmail(ctx, u.ID); on {
		t.Fatal("email preference not saved")
	}

	b := &Artifact{OwnerID: u.ID, Title: "B"}
	if _, err := s.CreateArtifact(ctx, b, &NewVersion{Files: map[string][]byte{"index.html": []byte("y")}, AuthorID: u.ID}); err != nil {
		t.Fatal(err)
	}
	src := &Asset{ArtifactID: a.ID, OwnerID: u.ID, Name: "p.png", ContentType: "image/png"}
	if err := s.CreateAsset(ctx, src, []byte("png")); err != nil {
		t.Fatal(err)
	}
	cp := &Asset{ID: src.ID, ArtifactID: b.ID, OwnerID: u.ID, Name: src.Name, ContentType: src.ContentType, Size: src.Size, SHA: src.SHA}
	if err := s.AddAssets(ctx, []*Asset{cp}); err != nil {
		t.Fatal(err)
	}
	if _, data, err := s.AssetData(ctx, b.ID, src.ID); err != nil || string(data) != "png" {
		t.Fatalf("copied asset shares the blob: %q %v", data, err)
	}
}
