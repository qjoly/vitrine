// Package events is an in-process pub/sub used for live updates (SSE).
package events

import "sync"

type Event struct {
	Type string
	Data any
	// Scope limits kv events: "shared" or "user:<id>".
	Scope string
}

type Broker struct {
	mu   sync.RWMutex
	subs map[string]map[chan Event]struct{}
}

func New() *Broker { return &Broker{subs: map[string]map[chan Event]struct{}{}} }

func (b *Broker) Subscribe(topic string) (<-chan Event, func()) {
	ch := make(chan Event, 32)
	b.mu.Lock()
	if b.subs[topic] == nil {
		b.subs[topic] = map[chan Event]struct{}{}
	}
	b.subs[topic][ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		delete(b.subs[topic], ch)
		if len(b.subs[topic]) == 0 {
			delete(b.subs, topic)
		}
		b.mu.Unlock()
	}
}

// Publish never blocks: slow subscribers drop events.
func (b *Broker) Publish(topic string, ev Event) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for ch := range b.subs[topic] {
		select {
		case ch <- ev:
		default:
		}
	}
}
