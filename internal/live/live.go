// Package live keeps shared text documents for real-time co-editing. Changes use
// CodeMirror's ChangeSet JSON, with lengths counted in UTF-16 code units like JS strings.
package live

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"
)

var (
	ErrBehind = errors.New("behind: pull the missing updates first")
	ErrGone   = errors.New("updates are no longer kept: reload the document")
)

// Update is one client change, as @codemirror/collab sends it.
type Update struct {
	ClientID string          `json:"clientID"`
	Changes  json.RawMessage `json:"changes"`
}

// Normalize gives text CodeMirror's line breaks, so lengths agree on both sides.
func Normalize(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// Apply returns doc with a ChangeSet applied; the set must cover the whole document.
func Apply(doc []uint16, changes json.RawMessage) ([]uint16, error) {
	var parts []json.RawMessage
	if err := json.Unmarshal(changes, &parts); err != nil {
		return nil, fmt.Errorf("changes must be a JSON array: %w", err)
	}
	out := make([]uint16, 0, len(doc))
	pos := 0
	for _, raw := range parts {
		var keep int
		if json.Unmarshal(raw, &keep) == nil {
			if keep < 0 || pos+keep > len(doc) {
				return nil, errors.New("changes run past the end of the document")
			}
			out = append(out, doc[pos:pos+keep]...)
			pos += keep
			continue
		}
		var rep []json.RawMessage
		if err := json.Unmarshal(raw, &rep); err != nil || len(rep) == 0 {
			return nil, errors.New("invalid change section")
		}
		var del int
		if err := json.Unmarshal(rep[0], &del); err != nil || del < 0 || pos+del > len(doc) {
			return nil, errors.New("invalid deletion length")
		}
		pos += del
		for i, l := range rep[1:] {
			var line string
			if err := json.Unmarshal(l, &line); err != nil {
				return nil, errors.New("inserted lines must be strings")
			}
			if i > 0 {
				out = append(out, '\n')
			}
			out = append(out, utf16.Encode([]rune(line))...)
		}
	}
	if pos != len(doc) {
		return nil, fmt.Errorf("changes cover %d of %d characters", pos, len(doc))
	}
	return out, nil
}

// Diff returns a ChangeSet turning a into b: one replacement between the common prefix and suffix.
func Diff(a, b []uint16) json.RawMessage {
	p := 0
	for p < len(a) && p < len(b) && a[p] == b[p] {
		p++
	}
	s := 0
	for s < len(a)-p && s < len(b)-p && a[len(a)-1-s] == b[len(b)-1-s] {
		s++
	}
	var parts []any
	if p > 0 {
		parts = append(parts, p)
	}
	if del, ins := len(a)-p-s, b[p:len(b)-s]; del > 0 || len(ins) > 0 {
		rep := []any{del}
		if len(ins) > 0 {
			for _, l := range strings.Split(string(utf16.Decode(ins)), "\n") {
				rep = append(rep, l)
			}
		}
		parts = append(parts, rep)
	}
	if s > 0 {
		parts = append(parts, s)
	}
	if parts == nil {
		parts = []any{}
	}
	out, _ := json.Marshal(parts)
	return out
}

// Doc is a shared text with the updates applied since it was loaded; its version is their count.
type Doc struct {
	text    []uint16
	updates []Update
	trimmed int // updates dropped from the start of the log
	max     int // largest text, in UTF-16 units
}

func NewDoc(text string, max int) *Doc {
	return &Doc{text: utf16.Encode([]rune(Normalize(text))), max: max}
}

func (d *Doc) Version() int   { return d.trimmed + len(d.updates) }
func (d *Doc) String() string { return string(utf16.Decode(d.text)) }

// Push applies updates made against version; nothing is applied if one fails.
func (d *Doc) Push(version int, ups []Update) error {
	if version != d.Version() {
		return ErrBehind
	}
	text := d.text
	for i, u := range ups {
		next, err := Apply(text, u.Changes)
		if err != nil {
			return fmt.Errorf("update %d: %w", i, err)
		}
		if len(next) > d.max {
			return fmt.Errorf("the document would exceed %d characters", d.max)
		}
		text = next
	}
	d.text = text
	d.updates = append(d.updates, ups...)
	return nil
}

// Set replaces the text through one update, so open editors follow; changed is false when it is the same.
func (d *Doc) Set(text string) (u Update, changed bool) {
	next := utf16.Encode([]rune(Normalize(text)))
	if slices.Equal(d.text, next) {
		return Update{}, false
	}
	u = Update{ClientID: "server", Changes: Diff(d.text, next)}
	d.text = next
	d.updates = append(d.updates, u)
	return u, true
}

// Since returns the updates after version.
func (d *Doc) Since(version int) ([]Update, error) {
	switch {
	case version < d.trimmed:
		return nil, ErrGone
	case version > d.Version():
		return nil, ErrBehind
	}
	return d.updates[version-d.trimmed:], nil
}

// Trim keeps the last n updates, bounding memory on long sessions.
func (d *Doc) Trim(n int) {
	if drop := len(d.updates) - n; drop > 0 {
		d.updates = append([]Update(nil), d.updates[drop:]...)
		d.trimmed += drop
	}
}
