package ai

import (
	"sync"
	"time"
)

// Limiter is a per-key sliding window rate limiter.
type Limiter struct {
	mu     sync.Mutex
	per    int
	window time.Duration
	hits   map[string][]time.Time
	swept  time.Time
}

func NewLimiter(per int, window time.Duration) *Limiter {
	return &Limiter{per: per, window: window, hits: map[string][]time.Time{}}
}

// Allow records a hit for key and reports whether it is within the limit.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	h := l.recent(key, now)
	if len(h) >= l.per {
		return false
	}
	l.hits[key] = append(h, now)
	return true
}

// Exceeded reports whether key is over the limit, without recording a hit.
func (l *Limiter) Exceeded(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.recent(key, time.Now())) >= l.per
}

func (l *Limiter) recent(key string, now time.Time) []time.Time {
	if now.Sub(l.swept) > l.window {
		// Forget idle keys so spoofed or one-off keys cannot grow the map forever.
		for k, h := range l.hits {
			if len(h) == 0 || now.Sub(h[len(h)-1]) >= l.window {
				delete(l.hits, k)
			}
		}
		l.swept = now
	}
	h := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < l.window {
			h = append(h, t)
		}
	}
	if len(h) == 0 {
		delete(l.hits, key)
		return nil
	}
	l.hits[key] = h
	return h
}
