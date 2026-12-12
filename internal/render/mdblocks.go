package render

import (
	"bytes"
	"fmt"
	"sort"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// MDBlock is a top-level Markdown block, or an item of a top-level list, as whole source lines.
type MDBlock struct {
	Start, End int // byte offsets into the file, front matter included
	Mermaid    bool
	Items      []MDBlock // items of a top-level list
	node       ast.Node
}

// MarkdownBlocks returns the top-level blocks of a Markdown file in source order.
func MarkdownBlocks(src []byte) []MDBlock {
	blocks, _, _ := markdownBlocks(src)
	return blocks
}

func markdownBlocks(src []byte) ([]MDBlock, ast.Node, int) {
	off := 0
	if m := frontRe.FindIndex(src); m != nil {
		off = m[1]
	}
	body := src[off:]
	doc := md.Parser().Parse(text.NewReader(body))

	// Every block start bounds the block before it, footnote definitions included (they move to the end).
	var starts []int
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering || n == doc {
			return ast.WalkContinue, nil
		}
		if n.Parent() == doc || n.Kind() == east.KindFootnote {
			if p := nodeStart(n); p >= 0 {
				starts = append(starts, lineStart(body, p))
			}
		}
		return ast.WalkContinue, nil
	})
	starts = append(starts, len(body))
	sort.Ints(starts)
	next := func(after int) int {
		i := sort.SearchInts(starts, after+1)
		return starts[min(i, len(starts)-1)]
	}

	var out []MDBlock
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		p := nodeStart(n)
		if p < 0 || n.Kind() == east.KindFootnoteList {
			continue
		}
		s := lineStart(body, p)
		b := MDBlock{Start: s, End: trimBlank(body, s, next(s)), node: n}
		if f, ok := n.(*ast.FencedCodeBlock); ok {
			b.Mermaid = string(f.Language(body)) == "mermaid"
		}
		if l, ok := n.(*ast.List); ok {
			for it := l.FirstChild(); it != nil; it = it.NextSibling() {
				is := lineStart(body, nodeStart(it))
				ie := b.End
				if nx := it.NextSibling(); nx != nil {
					ie = lineStart(body, nodeStart(nx))
				}
				b.Items = append(b.Items, MDBlock{Start: is + off, End: trimBlank(body, is, ie) + off, node: it})
			}
		}
		b.Start, b.End = b.Start+off, b.End+off
		out = append(out, b)
	}
	return out, doc, off
}

// nodeStart is where a node begins in the source, -1 when unknown.
func nodeStart(n ast.Node) int {
	if n == nil {
		return -1
	}
	if p := n.Pos(); p >= 0 {
		return p
	}
	if n.Type() == ast.TypeBlock && n.Lines().Len() > 0 {
		return n.Lines().At(0).Start
	}
	best := -1
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if p := nodeStart(c); p >= 0 && (best < 0 || p < best) {
			best = p
		}
	}
	return best
}

func lineStart(b []byte, p int) int {
	p = min(max(p, 0), len(b))
	return bytes.LastIndexByte(b[:p], '\n') + 1
}

// trimBlank moves end back over trailing blank lines, keeping the last line's newline.
func trimBlank(b []byte, start, end int) int {
	for end > start {
		ls := lineStart(b, end-1)
		if end == len(b) && b[end-1] != '\n' {
			ls = lineStart(b, end)
		}
		if len(bytes.Trim(b[ls:end], " \t\r\n")) > 0 {
			return end
		}
		end = ls
	}
	return end
}

// annotateMarkdown parses src and marks its blocks with their source range for the visual editor.
func annotateMarkdown(src []byte, file string) (ast.Node, int) {
	blocks, doc, off := markdownBlocks(src)
	mark := func(b MDBlock) {
		b.node.SetAttributeString("data-vitrine-src", fmt.Sprintf("%s:%d-%d", file, b.Start, b.End))
		if !b.Mermaid {
			b.node.SetAttributeString("data-vitrine-edit", "md")
		}
	}
	for _, b := range blocks {
		mark(b)
		for _, it := range b.Items {
			mark(it)
		}
	}
	return doc, off
}
