package store

import (
	"context"
	"testing"
)

func TestDocStore(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	u := &User{Email: "d@example.com"}
	if err := s.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	a := &Artifact{OwnerID: u.ID, Title: "DB"}
	if _, err := s.CreateArtifact(ctx, a, &NewVersion{Files: map[string][]byte{"index.html": []byte("x")}, AuthorID: u.ID}); err != nil {
		t.Fatal(err)
	}
	err := s.WriteDocs(ctx, a.ID, func(tx DocTx) error {
		for _, d := range []*Doc{
			{Path: "tasks/a", Parent: "tasks", Data: `{"n":1}`, Version: 1},
			{Path: "tasks/b", Parent: "tasks", Data: `{"n":2}`, Version: 1},
			{Path: "data/users/u1/x", Parent: "data/users/u1", Data: `{}`, Version: 1},
		} {
			if err := tx.Put(ctx, d); err != nil {
				return err
			}
		}
		return tx.Put(ctx, &Doc{Path: "tasks/a", Parent: "tasks", Data: `{"n":3}`, Version: 2})
	})
	if err != nil {
		t.Fatal(err)
	}
	if d, err := s.Doc(ctx, a.ID, "tasks/a"); err != nil || d.Version != 2 || d.Data != `{"n":3}` {
		t.Fatalf("upsert: %+v %v", d, err)
	}
	if list, err := s.Docs(ctx, a.ID, "tasks", "tasks/a", 10); err != nil || len(list) != 1 || list[0].Path != "tasks/b" {
		t.Fatalf("page after tasks/a: %v %v", list, err)
	}
	if n, _, err := s.DocUsage(ctx, a.ID, "data/users/u1/"); err != nil || n != 1 {
		t.Fatalf("private usage: %d %v", n, err)
	}
	if err := s.WriteDocs(ctx, a.ID, func(tx DocTx) error { return tx.Delete(ctx, "tasks/b") }); err != nil {
		t.Fatal(err)
	}
	if n, _, _ := s.DocUsage(ctx, a.ID, ""); n != 2 {
		t.Fatalf("after delete: %d", n)
	}
	if v, err := s.VersionByID(ctx, a.CurrentVersionID); err != nil || v.DBRules != nil {
		t.Fatalf("no rules yet: %v %v", v, err)
	}
	if err := s.SetLiveDBRules(ctx, a.ID, `[{"path":"b","write":"owner"}]`); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.VersionByID(ctx, a.CurrentVersionID); v.DBRules == nil || *v.DBRules != `[{"path":"b","write":"owner"}]` {
		t.Fatalf("rules: %v", v.DBRules)
	}
	err = s.WriteDocs(ctx, a.ID, func(tx DocTx) error {
		if ok, exp, err := tx.Acquire(ctx, "locks/a", "h1", 1000, 5000, 1); err != nil || !ok || exp != 5000 {
			t.Fatalf("grant: %v %d %v", ok, exp, err)
		}
		if ok, exp, err := tx.Acquire(ctx, "locks/a", "h2", 2000, 9000, 1); err != nil || ok || exp != 5000 {
			t.Fatalf("busy: %v %d %v", ok, exp, err)
		}
		if _, _, err := tx.Acquire(ctx, "locks/b", "h2", 2000, 9000, 1); err != ErrLeaseLimit {
			t.Fatalf("limit: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PurgeArtifact(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if n, _, _ := s.DocUsage(ctx, a.ID, ""); n != 0 {
		t.Fatalf("purge left %d documents", n)
	}
}
