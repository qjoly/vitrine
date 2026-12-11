package room

import (
	"encoding/json"
	"testing"
)

func next(t *testing.T, p *Peer) Event {
	t.Helper()
	select {
	case ev := <-p.Events():
		return ev
	default:
		t.Fatal("no event")
		return Event{}
	}
}

func TestRoom(t *testing.T) {
	h := New()
	a, _ := h.Join("art/", Info{Name: "Ada"})
	if ev := next(t, a); ev.Type != "hello" || len(ev.Data.(map[string]any)["peers"].([]View)) != 1 {
		t.Fatalf("hello: %+v", ev)
	}
	b, _ := h.Join("art/", Info{Name: "Bob"})
	next(t, b)
	if ev := next(t, a); ev.Type != "peer" || ev.Data.(View).User.Name != "Bob" {
		t.Fatalf("join seen by others: %+v", ev)
	}
	other, _ := h.Join("art/other", Info{Name: "Eve"})
	next(t, other)

	if err := h.Emit(a, "move", json.RawMessage(`{"x":1}`)); err != nil {
		t.Fatal(err)
	}
	if ev := next(t, b); ev.Type != "msg" || ev.Data.(map[string]any)["topic"] != "move" {
		t.Fatalf("emit: %+v", ev)
	}
	if len(a.Events()) != 0 || len(other.Events()) != 0 {
		t.Fatal("emit must reach only the others in the same room")
	}
	_ = h.SetPresence(b, json.RawMessage(`{"cursor":[3,4]}`))
	if ev := next(t, a); ev.Type != "peer" || string(ev.Data.(View).State) != `{"cursor":[3,4]}` {
		t.Fatalf("presence: %+v", ev)
	}
	if p, ok := h.Peer(b.key); !ok || p != b {
		t.Fatal("peer lookup by key")
	}
	h.Leave(b)
	if ev := next(t, a); ev.Type != "leave" {
		t.Fatalf("leave: %+v", ev)
	}
	if _, ok := h.Peer(b.key); ok {
		t.Fatal("a peer that left keeps no key")
	}

	var err error
	for i := 0; i <= perSec && err == nil; i++ {
		err = h.Emit(a, "spam", nil)
	}
	if err != ErrRateLimited {
		t.Fatalf("rate limit: %v", err)
	}
	h.Leave(a)
	h.Leave(other)
	if len(h.rooms) != 0 || len(h.keys) != 0 {
		t.Fatal("empty rooms must be dropped")
	}
}

func TestRoomFull(t *testing.T) {
	h := New()
	for i := 0; i < MaxPeers; i++ {
		if _, err := h.Join("r", Info{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Join("r", Info{}); err != ErrFull {
		t.Fatalf("want ErrFull, got %v", err)
	}
}
