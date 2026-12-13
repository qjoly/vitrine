package render

import (
	"regexp"
	"strconv"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// cellTaskParser makes a table body cell that starts with "[ ]", "[x]" or "- [ ]" a task checkbox.
type cellTaskParser struct{}

var cellTaskRe = regexp.MustCompile(`^(?:-[ \t]+)?\[([ xX])\](?:[ \t]+|$)`)

func (cellTaskParser) Trigger() []byte { return []byte{'-', '['} }

func (cellTaskParser) Parse(parent ast.Node, block text.Reader, _ parser.Context) ast.Node {
	if _, ok := parent.(*east.TableCell); !ok || parent.HasChildren() || parent.Parent() == nil || parent.Parent().Kind() != east.KindTableRow {
		return nil
	}
	line, _ := block.PeekLine()
	m := cellTaskRe.FindSubmatchIndex(line)
	if m == nil {
		return nil
	}
	block.Advance(m[1])
	return east.NewTaskCheckBox(line[m[2]] != ' ')
}

// markTasks numbers checkboxes in render order with the file offset of their "[";
// off is where body starts in the file.
func markTasks(doc ast.Node, body []byte, off int) int {
	n := 0
	_ = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering || node.Kind() != east.KindTaskCheckBox {
			return ast.WalkContinue, nil
		}
		if p := taskStart(node, body); p >= 0 {
			node.SetAttributeString("data-idx", strconv.Itoa(n))
			node.SetAttributeString("data-off", strconv.Itoa(p+off))
			n++
		}
		return ast.WalkContinue, nil
	})
	return n
}

// taskStart finds the box at the start of its list item or table cell, -1 when it is not there.
func taskStart(n ast.Node, src []byte) int {
	b := n.Parent()
	if b == nil || b.Type() != ast.TypeBlock || b.Lines().Len() == 0 {
		return -1
	}
	p := b.Lines().At(0).Start
	blank := func() {
		for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
			p++
		}
	}
	blank()
	if _, cell := b.(*east.TableCell); cell && p < len(src) && src[p] == '-' {
		p++
		blank()
	}
	if p+2 < len(src) && src[p] == '[' && src[p+2] == ']' {
		return p
	}
	return -1
}

// taskRenderer writes marked checkboxes as active inputs for the task script; others stay disabled.
type taskRenderer struct{}

func (taskRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(east.KindTaskCheckBox, renderTask)
}

func renderTask(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	_, _ = w.WriteString("<input")
	if n.(*east.TaskCheckBox).IsChecked {
		_, _ = w.WriteString(" checked")
	}
	_, _ = w.WriteString(` type="checkbox"`)
	idx, ok1 := n.AttributeString("data-idx")
	off, ok2 := n.AttributeString("data-off")
	if ok1 && ok2 {
		_, _ = w.WriteString(` class="vt-task" data-idx="` + idx.(string) + `" data-off="` + off.(string) + `"`)
	} else {
		_, _ = w.WriteString(" disabled")
	}
	_, _ = w.WriteString("> ")
	return ast.WalkContinue, nil
}
