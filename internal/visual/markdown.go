package visual

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/qjoly/vitrine/internal/render"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	ghtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
)

const maxMarkdown = 256 << 10

type mdDoc struct {
	src     []byte
	root    *node
	byRange map[span]*node
	items   map[*node]bool
}

func scanMarkdown(src []byte) *mdDoc {
	d := &mdDoc{src: src, byRange: map[span]*node{}, items: map[*node]bool{}}
	d.root = &node{id: -1, end: len(src), sep: []byte("\n")}
	leaf := func(b render.MDBlock, parent *node) *node {
		n := &node{start: b.Start, end: b.End, parent: parent}
		n.parts = []*part{{raw: src[b.Start:b.End]}}
		// A block moved off the end of a file without a final newline still needs one.
		if b.End == len(src) && !bytes.HasSuffix(src, []byte("\n")) {
			n.close = []byte("\n")
		}
		d.byRange[span{b.Start, b.End}] = n
		return n
	}
	last := 0
	for _, b := range render.MarkdownBlocks(src) {
		if b.Start > last {
			d.root.parts = append(d.root.parts, &part{raw: src[last:b.Start]})
		}
		n := leaf(b, d.root)
		if len(b.Items) > 0 {
			n.parts, n.close, n.sep = nil, nil, []byte{}
			at := b.Start
			for _, it := range b.Items {
				if it.Start > at {
					n.parts = append(n.parts, &part{raw: src[at:it.Start]})
				}
				in := leaf(it, n)
				d.items[in] = true
				n.parts = append(n.parts, &part{node: in})
				at = it.End
			}
			if b.End > at {
				n.parts = append(n.parts, &part{raw: src[at:b.End]})
			}
		}
		d.root.parts = append(d.root.parts, &part{node: n})
		last = b.End
	}
	if last < len(src) {
		d.root.parts = append(d.root.parts, &part{raw: src[last:]})
	}
	return d
}

func (d *mdDoc) find(start, end int) (*node, error) {
	n := d.byRange[span{start, end}]
	if n == nil {
		return nil, errUnknown
	}
	if n.gone {
		return nil, errGone
	}
	return n, nil
}

func (d *mdDoc) apply(op Op) error {
	n, err := d.find(op.Start, op.End)
	if err != nil {
		return err
	}
	switch op.Op {
	case "text":
		if op.Markdown == nil || op.Text != nil {
			return errors.New("a Markdown block changes as Markdown source")
		}
		src, err := checkMarkdown(d.src[n.start:n.end], *op.Markdown)
		if err != nil {
			return err
		}
		for _, p := range n.parts {
			if p.node != nil {
				p.node.markGone()
			}
		}
		n.parts, n.close = []*part{{raw: src}}, nil
	case "delete":
		remove(n)
	case "duplicate":
		duplicate(n)
	case "move":
		if op.Ref == nil {
			return errors.New("move needs a ref")
		}
		ref, err := d.find(op.Ref.Start, op.Ref.End)
		if err != nil {
			return err
		}
		return move(n, ref, op.Place)
	default:
		return fmt.Errorf("unknown change %q", op.Op)
	}
	return nil
}

// checkMarkdown normalizes a block's new source and refuses raw HTML or unsafe links it did not already have.
func checkMarkdown(old []byte, next string) ([]byte, error) {
	if len(next) > maxMarkdown {
		return nil, fmt.Errorf("a block can hold at most %d KB", maxMarkdown>>10)
	}
	next = strings.TrimLeft(strings.ReplaceAll(next, "\r\n", "\n"), "\n")
	if strings.TrimSpace(next) == "" {
		return nil, errors.New("the block is empty: delete it instead")
	}
	next = strings.TrimRight(next, " \t\n") + "\n"
	had := risky(old)
	for _, r := range risky([]byte(next)) {
		i := slices.Index(had, r)
		if i < 0 {
			if strings.HasPrefix(r, "url:") {
				return nil, errors.New("this link type is not allowed in visual edits")
			}
			return nil, errors.New("HTML cannot be added in visual edits; ask your AI to add it")
		}
		had = slices.Delete(had, i, i+1)
	}
	return []byte(next), nil
}

var mdParser = goldmark.New(goldmark.WithExtensions(extension.GFM, extension.Footnote, extension.DefinitionList)).Parser()

// risky lists the raw HTML and unsafe link targets in Markdown source.
func risky(src []byte) []string {
	var out []string
	doc := mdParser.Parse(text.NewReader(src))
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch v := n.(type) {
		case *ast.HTMLBlock:
			var b bytes.Buffer
			for i := range v.Lines().Len() {
				seg := v.Lines().At(i)
				b.Write(seg.Value(src))
			}
			if v.HasClosure() {
				b.Write(v.ClosureLine.Value(src))
			}
			out = append(out, "html:"+strings.TrimSpace(b.String()))
		case *ast.RawHTML:
			var b bytes.Buffer
			for i := range v.Segments.Len() {
				seg := v.Segments.At(i)
				b.Write(seg.Value(src))
			}
			out = append(out, "html:"+b.String())
		case *ast.Link:
			out = appendURL(out, v.Destination)
		case *ast.Image:
			out = appendURL(out, v.Destination)
		case *ast.AutoLink:
			out = appendURL(out, v.URL(src))
		case *ast.LinkReferenceDefinition:
			out = appendURL(out, v.Destination)
		}
		return ast.WalkContinue, nil
	})
	return out
}

func appendURL(out []string, u []byte) []string {
	if ghtml.IsDangerousURL(bytes.TrimSpace(u)) {
		out = append(out, "url:"+string(u))
	}
	return out
}

// result serializes the edited file and checks every block still starts where it was written.
func (d *mdDoc) result() ([]byte, error) {
	var b bytes.Buffer
	b.Write(d.root.open)
	var starts []int
	for _, p := range d.root.parts {
		if p.node != nil {
			starts = append(starts, b.Len())
			p.node.write(&b)
		} else {
			b.Write(p.raw)
		}
	}
	out := b.Bytes()
	var got []int
	for _, blk := range render.MarkdownBlocks(out) {
		got = append(got, blk.Start)
	}
	for _, s := range starts {
		if _, ok := slices.BinarySearch(got, s); !ok {
			return nil, errors.New("this change would merge blocks together; keep a blank line between them")
		}
	}
	return out, nil
}

// PreviewMarkdown checks a block's new source as a save would and renders it for the editor's preview.
func PreviewMarkdown(src []byte, start, end int, next string) (string, error) {
	d := scanMarkdown(src)
	n, err := d.find(start, end)
	if err != nil {
		return "", err
	}
	out, err := checkMarkdown(src[n.start:n.end], next)
	if err != nil {
		return "", err
	}
	return render.MarkdownSnippet(out, d.items[n])
}
