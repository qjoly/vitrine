package visual

import (
	"bytes"
	"errors"
	"slices"
)

// node is an element (HTML) or block (Markdown) of the source, as its own bytes plus its children.
type node struct {
	id          int // scan id, -1 for copies and the root
	start, end  int // range in the original source
	open, close []byte
	parts       []*part
	parent      *node
	sep         []byte // separator between children when none can be copied
	gone        bool
}

// part is raw source between children, or a child.
type part struct {
	raw    []byte
	isText bool
	text   string // decoded, for HTML text tokens
	node   *node
}

func (n *node) write(b *bytes.Buffer) {
	b.Write(n.open)
	for _, p := range n.parts {
		if p.node != nil {
			p.node.write(b)
		} else {
			b.Write(p.raw)
		}
	}
	b.Write(n.close)
}

func (n *node) bytes() []byte {
	var b bytes.Buffer
	n.write(&b)
	return b.Bytes()
}

func (n *node) markGone() {
	n.gone = true
	for _, p := range n.parts {
		if p.node != nil {
			p.node.markGone()
		}
	}
}

func (n *node) clone() *node {
	c := &node{id: -1, start: n.start, end: n.end, open: n.open, close: n.close, sep: n.sep}
	for _, p := range n.parts {
		q := *p
		if p.node != nil {
			q.node = p.node.clone()
			q.node.parent = c
		}
		c.parts = append(c.parts, &q)
	}
	return c
}

func (n *node) slot() int {
	return slices.IndexFunc(n.parent.parts, func(p *part) bool { return p.node == n })
}

// blank reports whether parts are present and hold nothing but whitespace.
func blank(parts []*part) bool {
	if len(parts) == 0 {
		return false
	}
	for _, p := range parts {
		if p.node != nil || len(bytes.TrimSpace(p.raw)) > 0 {
			return false
		}
	}
	return true
}

// gapBefore returns the bounds of the raw parts between slot i and the previous child.
func gapBefore(parts []*part, i int) (int, int) {
	j := i
	for j > 0 && parts[j-1].node == nil {
		j--
	}
	return j, i
}

// gapAfter returns the bounds of the raw parts between slot i and the next child.
func gapAfter(parts []*part, i int) (int, int) {
	j := i + 1
	for j < len(parts) && parts[j].node == nil {
		j++
	}
	return i + 1, j
}

// gap finds the whitespace that goes with the child at slot i (after it when a sibling follows, else before), so gaps stay put.
func gap(parts []*part, i int) (lo, hi int, ok bool) {
	if a, b := gapAfter(parts, i); b < len(parts) && blank(parts[a:b]) {
		return a, b, true
	}
	if a, b := gapBefore(parts, i); blank(parts[a:b]) {
		return a, b, true
	}
	return 0, 0, false
}

// spacing is a copy of the whitespace that goes with the child at slot i, for a new neighbour.
func spacing(p *node, i int) []*part {
	if a, b, ok := gap(p.parts, i); ok {
		return copyParts(p.parts[a:b])
	}
	if len(p.sep) > 0 {
		return []*part{{raw: p.sep, isText: true, text: string(p.sep)}}
	}
	return nil
}

func copyParts(ps []*part) []*part {
	out := make([]*part, len(ps))
	for i, p := range ps {
		q := *p
		out[i] = &q
	}
	return out
}

// detach takes n out of its parent with the gap that goes with it, and returns that gap.
func detach(n *node) []*part {
	p := n.parent
	i := n.slot()
	a, b, ok := gap(p.parts, i)
	if !ok {
		p.parts = slices.Delete(p.parts, i, i+1)
		return nil
	}
	g := slices.Clone(p.parts[a:b])
	p.parts = slices.Delete(p.parts, min(a, i), max(b, i+1))
	return g
}

// insertNext puts n right before or after ref, with sp between them.
func insertNext(n, ref *node, after bool, sp []*part) {
	p := ref.parent
	i := ref.slot()
	var ins []*part
	if after {
		ins = append(slices.Clone(sp), &part{node: n})
		i++
	} else {
		ins = append([]*part{{node: n}}, sp...)
	}
	p.parts = slices.Insert(p.parts, i, ins...)
	n.parent = p
}

var (
	errSiblings = errors.New("a block can only move among its siblings")
	errUnknown  = errors.New("this element cannot be edited visually")
	errGone     = errors.New("this element was already removed")
	errPlace    = errors.New(`place must be "before" or "after"`)
)

func move(n, ref *node, place string) error {
	if n == ref || n.parent != ref.parent {
		return errSiblings
	}
	if place != "before" && place != "after" {
		return errPlace
	}
	sp := detach(n)
	if sp == nil {
		sp = spacing(ref.parent, ref.slot())
	}
	insertNext(n, ref, place == "after", sp)
	return nil
}

func duplicate(n *node) *node {
	c := n.clone()
	insertNext(c, n, true, spacing(n.parent, n.slot()))
	return c
}

func remove(n *node) {
	detach(n)
	n.markGone()
}
