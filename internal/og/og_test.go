package og

import (
	"strings"
	"testing"

	"golang.org/x/image/math/fixed"
)

func TestWrap(t *testing.T) {
	f := newFace(semibold, 64, -0.022)
	w := fixed.I(1040)
	lines, cut := f.wrap(strings.Repeat("several words that wrap ", 20), w, 3)
	if !cut || len(lines) != 3 || !strings.HasSuffix(lines[2], "…") {
		t.Fatalf("got %q cut=%v", lines, cut)
	}
	for _, l := range lines {
		if f.width(l) > w {
			t.Fatalf("line overflows: %q", l)
		}
	}
	if lines, cut := f.wrap("Short title", w, 3); cut || len(lines) != 1 {
		t.Fatalf("short: %q %v", lines, cut)
	}
	// One unbroken word longer than the card still fits, cut with an ellipsis.
	lines, cut = f.wrap(strings.Repeat("x", 2000), w, 2)
	if !cut || len(lines) != 2 || f.width(lines[1]) > w {
		t.Fatalf("long word: %d lines, cut=%v", len(lines), cut)
	}
}

func TestInitials(t *testing.T) {
	for in, want := range map[string]string{"Alice Martin": "AM", "bob": "BO", "jean-luc picard": "JL", "émile": "ÉM", " ": "?"} {
		if got := initials(in); got != want {
			t.Errorf("initials(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClean(t *testing.T) {
	if got := clean(regular, " Launch 🚀\n plan "); got != "Launch plan" {
		t.Fatalf("clean: %q", got)
	}
}

func TestKey(t *testing.T) {
	a := Card{Instance: "Acme", Title: "Plan"}
	b := a
	b.Title = "Plan 2"
	if a.Key() != (Card{Instance: "Acme", Title: "Plan"}).Key() || a.Key() == b.Key() {
		t.Fatal("keys must follow the content")
	}
}
