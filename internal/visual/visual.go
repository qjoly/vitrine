// Package visual marks HTML and Markdown pages with source ranges and applies checked visual edits to the source.
package visual

import (
	"errors"
	"fmt"
	"path"
	"strings"
)

// Limits on one save.
const (
	MaxOps   = 500
	MaxFiles = 20
	maxScan  = 8 << 20 // bigger pages are served without marks
)

// Op is one change made in the visual editor, against the version the page was opened at.
type Op struct {
	Op       string   `json:"op"` // text | move | delete | duplicate
	File     string   `json:"file"`
	Start    int      `json:"start"`
	End      int      `json:"end"`
	Expect   string   `json:"expect"`             // source of [Start, End) when editing began
	Text     []string `json:"text,omitempty"`     // HTML: new value of each text node of the element
	Markdown *string  `json:"markdown,omitempty"` // Markdown: new source of the block
	Ref      *Range   `json:"ref,omitempty"`      // move: the sibling to move next to
	Place    string   `json:"place,omitempty"`    // move: before | after
}

// Range is an element's source range, with the source it should still hold.
type Range struct {
	Start  int    `json:"start"`
	End    int    `json:"end"`
	Expect string `json:"expect"`
}

// ErrStale means the source no longer matches what the editor saw.
var ErrStale = errors.New("the page changed since editing began")

// Editable reports whether a file can be edited visually.
func Editable(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".html", ".htm", ".md":
		return true
	}
	return false
}

type editor interface {
	apply(op Op) error
	result() ([]byte, error)
}

func open(file string, src []byte) (editor, error) {
	if strings.ToLower(path.Ext(file)) == ".md" {
		return scanMarkdown(src), nil
	}
	if len(src) > maxScan {
		return nil, fmt.Errorf("%s is too large to edit visually", file)
	}
	return scanHTML(file, src)
}

// Apply runs ops in order over files (path to source) and returns the files that changed.
func Apply(files map[string][]byte, ops []Op) (map[string][]byte, error) {
	if len(ops) == 0 {
		return nil, errors.New("no changes to save")
	}
	if len(ops) > MaxOps {
		return nil, fmt.Errorf("at most %d changes can be saved at once", MaxOps)
	}
	docs := map[string]editor{}
	for i, op := range ops {
		src, ok := files[op.File]
		if !ok || !Editable(op.File) {
			return nil, fmt.Errorf("change %d: %q is not a page of this version", i+1, op.File)
		}
		d := docs[op.File]
		if d == nil {
			var err error
			if d, err = open(op.File, src); err != nil {
				return nil, err
			}
			docs[op.File] = d
		}
		if err := checkRange(src, op.Start, op.End, op.Expect); err != nil {
			return nil, fmt.Errorf("change %d: %w", i+1, err)
		}
		if op.Ref != nil {
			if err := checkRange(src, op.Ref.Start, op.Ref.End, op.Ref.Expect); err != nil {
				return nil, fmt.Errorf("change %d: %w", i+1, err)
			}
		}
		if err := d.apply(op); err != nil {
			return nil, fmt.Errorf("change %d: %w", i+1, err)
		}
	}
	out := map[string][]byte{}
	for f, d := range docs {
		b, err := d.result()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		if string(b) != string(files[f]) {
			out[f] = b
		}
	}
	return out, nil
}

func checkRange(src []byte, start, end int, expect string) error {
	if start < 0 || end > len(src) || start >= end {
		return errors.New("the range is outside the file")
	}
	if string(src[start:end]) != expect {
		return ErrStale
	}
	return nil
}

// span is a source range used as a lookup key.
type span struct{ start, end int }
