package ai

import (
	"testing"
	"time"
)

func TestLimiter(t *testing.T) {
	l := NewLimiter(2, 20*time.Millisecond)
	if l.Exceeded("a") || !l.Allow("a") || !l.Allow("a") || l.Allow("a") || !l.Exceeded("a") {
		t.Fatal("limit of 2 per window")
	}
	for i := 0; i < 100; i++ {
		l.Allow(string(rune(i)))
	}
	time.Sleep(30 * time.Millisecond)
	l.Allow("b")
	if n := len(l.hits); n != 1 {
		t.Fatalf("idle keys must be swept, %d left", n)
	}
}
