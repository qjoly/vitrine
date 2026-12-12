package store

import (
	"context"
	"testing"
)

func TestViewersAndActivity(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	var owner, bob, carol User
	for _, u := range []*User{&owner, &bob, &carol} {
		u.Email = NewID(6) + "@example.com"
		if err := s.CreateUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	a := &Artifact{OwnerID: owner.ID, Title: "A"}
	if _, err := s.CreateArtifact(ctx, a, &NewVersion{Files: map[string][]byte{"index.html": []byte("x")}, AuthorID: owner.ID}); err != nil {
		t.Fatal(err)
	}
	for _, uid := range []string{owner.ID, bob.ID, carol.ID, bob.ID} {
		if err := s.RecordView(ctx, uid, a.ID); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := s.ViewerCounts(ctx, []string{a.ID, "missing"}); err != nil || n[a.ID] != 2 || n["missing"] != 0 {
		t.Fatalf("counts exclude the owner and repeat visits: %v %v", n, err)
	}
	list, err := s.Viewers(ctx, a, 10)
	if err != nil || len(list) != 2 {
		t.Fatalf("viewers: %v %v", list, err)
	}

	// A repeat visit moves viewed_at, not the first view; old first views are not new.
	if _, err := s.q().Exec(ctx, `UPDATE artifact_views SET first_viewed_at = 1 WHERE user_id = ?`, carol.ID); err != nil {
		t.Fatal(err)
	}
	_ = s.RecordView(ctx, carol.ID, a.ID)
	var first int64
	_ = s.q().Row(ctx, `SELECT first_viewed_at FROM artifact_views WHERE user_id = ?`, carol.ID).Scan(&first)
	if first != 1 {
		t.Fatalf("first view moved: %d", first)
	}
	since := Now() - 60_000
	for _, c := range []*Comment{{AuthorID: bob.ID, Body: "hi"}, {AuthorID: owner.ID, Body: "own"}} {
		c.ArtifactID = a.ID
		if err := s.CreateComment(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	acts, err := s.OwnerActivity(ctx, owner.ID, since, Now()+1)
	if err != nil || len(acts) != 1 || acts[0].NewViewers != 1 || acts[0].NewComments != 1 {
		t.Fatalf("activity: %+v %v", acts, err)
	}
	if acts, _ := s.OwnerActivity(ctx, owner.ID, Now()+1, Now()+2); len(acts) != 0 {
		t.Fatalf("nothing in an empty window: %+v", acts)
	}
	_ = s.SetDeleted(ctx, a.ID, true)
	if acts, _ := s.OwnerActivity(ctx, owner.ID, since, Now()+1); len(acts) != 0 {
		t.Fatalf("trashed pages are left out: %+v", acts)
	}
}

func TestClaimSetting(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	for i, c := range []struct {
		v    string
		want bool
	}{{"2026-W50", true}, {"2026-W50", false}, {"2026-W49", false}, {"2026-W51", true}, {"2027-W01", true}} {
		if got, err := s.ClaimSetting(ctx, "digest_week", c.v); err != nil || got != c.want {
			t.Fatalf("%d: claim %s = %v %v", i, c.v, got, err)
		}
	}
}

func TestDigestPref(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	if p, err := s.NotifyPrefs(ctx, "nobody"); err != nil || !p.Digest || !p.Email {
		t.Fatalf("defaults: %+v %v", p, err)
	}
	u := &User{Email: "u@example.com"}
	_ = s.CreateUser(ctx, u)
	if err := s.SaveNotifyPrefs(ctx, u.ID, &Prefs{Email: true, Digest: false}); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.NotifyPrefs(ctx, u.ID); p.Digest || !p.Email {
		t.Fatalf("saved: %+v", p)
	}
}
