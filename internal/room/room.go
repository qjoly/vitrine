// Package room relays live messages and presence between the people viewing a page. Nothing persists.
package room

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

const (
	MaxPeers = 200      // per room
	MaxData  = 32 << 10 // per message
	MaxState = 8 << 10  // per presence
	perSec   = 60       // messages and presence updates per peer
	buffer   = 256      // events queued per peer before dropping
)

var (
	ErrFull        = errors.New("this room is full")
	ErrRateLimited = errors.New("too many room messages, slow down")
)

// Info is what other peers see of a viewer.
type Info struct {
	ID     string `json:"id,omitempty"`
	Name   string `json:"name"`
	Avatar string `json:"avatar_url,omitempty"`
	Guest  bool   `json:"guest,omitempty"`
}

type View struct {
	ID    string          `json:"id"`
	User  Info            `json:"user"`
	State json.RawMessage `json:"state,omitempty"`
}

type Event struct {
	Type string // hello | peer | leave | msg
	Data any
}

type Peer struct {
	id, key, room string
	info          Info
	state         json.RawMessage
	ch            chan Event
	window        time.Time
	sent          int
}

// Events delivers what happens in the room, starting with "hello".
func (p *Peer) Events() <-chan Event { return p.ch }

func (p *Peer) Room() string { return p.room }

func (p *Peer) view() View { return View{ID: p.id, User: p.info, State: p.state} }

type Hub struct {
	mu    sync.Mutex
	rooms map[string]map[string]*Peer
	keys  map[string]*Peer
}

func New() *Hub {
	return &Hub{rooms: map[string]map[string]*Peer{}, keys: map[string]*Peer{}}
}

func randomID(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Join adds a viewer to a room. Its first event carries the peer list and the key that authorises its calls.
func (h *Hub) Join(room string, info Info) (*Peer, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	peers := h.rooms[room]
	if len(peers) >= MaxPeers {
		return nil, ErrFull
	}
	if peers == nil {
		peers = map[string]*Peer{}
		h.rooms[room] = peers
	}
	p := &Peer{id: randomID(8), key: randomID(24), room: room, info: info, ch: make(chan Event, buffer)}
	list := make([]View, 0, len(peers)+1)
	for _, o := range peers {
		list = append(list, o.view())
	}
	list = append(list, p.view())
	peers[p.id], h.keys[p.key] = p, p
	p.ch <- Event{"hello", map[string]any{"you": p.id, "key": p.key, "peers": list}}
	h.broadcast(p, Event{"peer", p.view()})
	return p, nil
}

// Leave removes a peer once its stream ends.
func (h *Hub) Leave(p *Peer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	peers := h.rooms[p.room]
	delete(peers, p.id)
	delete(h.keys, p.key)
	if len(peers) == 0 {
		delete(h.rooms, p.room)
		return
	}
	h.broadcast(p, Event{"leave", map[string]string{"id": p.id}})
}

// Peer finds a connected peer by its key.
func (h *Hub) Peer(key string) (*Peer, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.keys[key]
	return p, ok
}

// Emit sends a message to everyone else in the peer's room.
func (h *Hub) Emit(p *Peer, topic string, data json.RawMessage) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.allow(p) {
		return ErrRateLimited
	}
	h.broadcast(p, Event{"msg", map[string]any{"topic": topic, "data": data, "from": View{ID: p.id, User: p.info}}})
	return nil
}

// SetPresence replaces the peer's state and shows it to the others.
func (h *Hub) SetPresence(p *Peer, state json.RawMessage) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.allow(p) {
		return ErrRateLimited
	}
	p.state = state
	h.broadcast(p, Event{"peer", p.view()})
	return nil
}

func (h *Hub) allow(p *Peer) bool {
	now := time.Now()
	if now.Sub(p.window) >= time.Second {
		p.window, p.sent = now, 0
	}
	p.sent++
	return p.sent <= perSec
}

// broadcast never blocks: a peer that cannot keep up misses events.
func (h *Hub) broadcast(from *Peer, ev Event) {
	for _, o := range h.rooms[from.room] {
		if o == from {
			continue
		}
		select {
		case o.ch <- ev:
		default:
		}
	}
}
