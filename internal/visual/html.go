package visual

import (
	"bytes"
	"errors"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

var (
	voidTags = set("area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "source", "track", "wbr",
		"param", "keygen", "basefont", "bgsound", "frame")
	// Never targets: invisible, document structure, or parts of another element.
	skipTags = set("html", "head", "body", "script", "style", "template", "noscript", "title", "meta", "link", "base",
		"br", "wbr", "frameset", "frame", "param", "source", "track", "col", "colgroup")
	// Their descendants are never targets.
	opaqueTags = set("head", "script", "style", "template", "noscript", "textarea", "svg", "math", "select", "iframe",
		"object", "title", "xmp", "plaintext", "noembed", "noframes", "picture", "video", "audio")
	// Text inside these may be edited in place along with the text around them.
	phrasingTags = set("a", "abbr", "b", "bdi", "bdo", "br", "cite", "code", "data", "del", "dfn", "em", "i", "ins",
		"kbd", "mark", "q", "s", "samp", "small", "span", "strong", "sub", "sup", "time", "u", "var", "wbr")
	noTextTags = set("textarea", "select", "option", "optgroup", "pre", "svg", "math", "iframe", "object", "video",
		"audio", "canvas", "picture", "table", "thead", "tbody", "tfoot", "tr", "ul", "ol", "dl")
)

func set(names ...string) map[string]bool {
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}
	return m
}

const scanAttr = "data-vitrine-k"

type token struct {
	tt         html.TokenType
	start, end int
	name       string // lower-case tag name
	text       string // decoded text of text tokens
}

type elem struct {
	tag        string
	open, shut int // token indexes; shut == open for void elements, -1 while unclosed
	start, end int
	up         *elem // tokenizer parent
	opaque     bool
	void       bool

	id      int
	dom     *html.Node
	count   int
	decided bool
	valid   bool
	text    bool
	sig     string
	node    *node
}

type htmlDoc struct {
	file    string
	src     []byte
	toks    []token
	cands   []*elem
	tree    *html.Node
	root    *node
	byRange map[span]*elem
}

// AnnotateHTML marks editable elements with their source range, or returns the page unchanged if it cannot be scanned.
func AnnotateHTML(file string, src []byte) []byte {
	if len(src) > maxScan {
		return src
	}
	d, err := scanHTML(file, src)
	if err != nil {
		return src
	}
	return d.annotated()
}

func scanHTML(file string, src []byte) (*htmlDoc, error) {
	d := &htmlDoc{file: file, src: src, byRange: map[span]*elem{}}
	if err := d.tokenize(); err != nil {
		return nil, err
	}
	tree, err := html.Parse(bytes.NewReader(d.marked()))
	if err != nil {
		return nil, err
	}
	d.tree = tree
	d.verify()
	d.build()
	return d, nil
}

// tokenize splits the source into tokens and pairs start and end tags into elements.
func (d *htmlDoc) tokenize() error {
	z := html.NewTokenizer(bytes.NewReader(d.src))
	var stack []*elem
	var all []*elem
	off, foreign := 0, 0
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		n := len(z.Raw())
		tk := token{tt: tt, start: off, end: off + n}
		off = tk.end
		switch tt {
		case html.TextToken:
			tk.text = string(z.Text())
		case html.StartTagToken, html.SelfClosingTagToken, html.EndTagToken:
			name, _ := z.TagName()
			tk.name = string(name)
		}
		i := len(d.toks)
		d.toks = append(d.toks, tk)
		switch tt {
		case html.StartTagToken, html.SelfClosingTagToken:
			e := &elem{tag: tk.name, open: i, shut: -1, start: tk.start}
			if len(stack) > 0 {
				e.up = stack[len(stack)-1]
				e.opaque = e.up.opaque || opaqueTags[e.up.tag]
			}
			all = append(all, e)
			if voidTags[tk.name] || (tt == html.SelfClosingTagToken && foreign > 0) {
				e.shut, e.end, e.void = i, tk.end, true
				continue
			}
			stack = append(stack, e)
			if tk.name == "svg" || tk.name == "math" {
				foreign++
			}
		case html.EndTagToken:
			for k := len(stack) - 1; k >= 0; k-- {
				if stack[k].tag != tk.name {
					continue
				}
				for _, x := range stack[k:] {
					if x.tag == "svg" || x.tag == "math" {
						foreign--
					}
				}
				stack[k].shut, stack[k].end = i, tk.end
				stack = stack[:k]
				break
			}
		}
	}
	if off != len(d.src) {
		return errors.New("the page could not be read")
	}
	for _, e := range all {
		if e.shut >= 0 && !skipTags[e.tag] && !e.opaque {
			e.id = len(d.cands)
			d.cands = append(d.cands, e)
		}
	}
	return nil
}

// tagNameEnd is where attributes may be inserted in a start tag.
func tagNameEnd(raw []byte) int {
	i := 1
	for i < len(raw) && !strings.ContainsRune(" \t\n\f\r/>", rune(raw[i])) {
		i++
	}
	return i
}

// insertAttrs copies the source with extra attributes after the tag name of each listed element.
func (d *htmlDoc) insertAttrs(list []*elem, attrs func(*elem) string) []byte {
	var b bytes.Buffer
	b.Grow(len(d.src) + 64*len(list))
	last := 0
	for _, e := range list {
		at := e.start + tagNameEnd(d.src[e.start:d.toks[e.open].end])
		b.Write(d.src[last:at])
		b.WriteString(attrs(e))
		last = at
	}
	b.Write(d.src[last:])
	return b.Bytes()
}

func (d *htmlDoc) marked() []byte {
	return d.insertAttrs(d.cands, func(e *elem) string { return " " + scanAttr + `="` + strconv.Itoa(e.id) + `"` })
}

func (d *htmlDoc) byNode(n *html.Node) *elem {
	for _, a := range n.Attr {
		if a.Key == scanAttr && a.Namespace == "" {
			if id, err := strconv.Atoi(a.Val); err == nil && id >= 0 && id < len(d.cands) {
				return d.cands[id]
			}
		}
	}
	return nil
}

// verify keeps elements the browser builds exactly from their source: once, in <body>, same parent, same subtree alone.
func (d *htmlDoc) verify() {
	var count func(*html.Node)
	count = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode {
				if e := d.byNode(c); e != nil {
					e.count++
					e.dom = c
				}
			}
			count(c)
		}
	}
	count(d.tree)
	memo := map[*html.Node]string{}
	var walk func(n *html.Node, anc *elem, inBody bool)
	walk = func(n *html.Node, anc *elem, inBody bool) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			next, body := anc, inBody || (c.Namespace == "" && c.Data == "body")
			if e := d.byNode(c); e != nil && !e.decided {
				e.decided = true
				e.valid = body && e.count == 1 && d.modelParent(e) == anc && fragmentMatches(d.src[e.start:e.end], c)
				if e.valid {
					next = e
					e.sig = sigOf(c, memo)
					e.text = d.textEditable(e)
				}
			}
			walk(c, next, body)
		}
	}
	walk(d.tree, nil, false)
}

var undecided = &elem{}

// modelParent is the nearest valid candidate around e in the source.
func (d *htmlDoc) modelParent(e *elem) *elem {
	for p := e.up; p != nil; p = p.up {
		if p.shut < 0 || skipTags[p.tag] || p.opaque {
			continue
		}
		if !p.decided {
			return undecided
		}
		if p.valid {
			return p
		}
	}
	return nil
}

// fragmentMatches parses an element's source alone, in its parent's context, and compares it with the page's tree.
func fragmentMatches(src []byte, n *html.Node) bool {
	ctx := n.Parent
	if ctx == nil || ctx.Type != html.ElementNode {
		return false
	}
	nodes, err := html.ParseFragment(bytes.NewReader(src), ctx)
	return err == nil && len(nodes) == 1 && sameTree(nodes[0], n)
}

func sameTree(a, b *html.Node) bool {
	if a.Type != b.Type || a.Data != b.Data || a.Namespace != b.Namespace || !sameAttrs(a.Attr, b.Attr) {
		return false
	}
	x, y := a.FirstChild, b.FirstChild
	for ; x != nil && y != nil; x, y = x.NextSibling, y.NextSibling {
		if !sameTree(x, y) {
			return false
		}
	}
	return x == nil && y == nil
}

func ownAttrs(as []html.Attribute) []html.Attribute {
	out := as[:0:0]
	for _, a := range as {
		if !strings.HasPrefix(a.Key, "data-vitrine-") {
			out = append(out, a)
		}
	}
	return out
}

func sameAttrs(a, b []html.Attribute) bool {
	a, b = ownAttrs(a), ownAttrs(b)
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// textEditable: only text and inline formatting inside, and the browser sees the same text runs as the source.
func (d *htmlDoc) textEditable(e *elem) bool {
	if e.void || noTextTags[e.tag] || e.shut <= e.open {
		return false
	}
	var runs []string
	some := false
	for _, tk := range d.toks[e.open+1 : e.shut] {
		switch tk.tt {
		case html.TextToken:
			runs = append(runs, tk.text)
			some = some || strings.TrimSpace(tk.text) != ""
		case html.CommentToken:
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			if !phrasingTags[tk.name] {
				return false
			}
		default:
			return false
		}
	}
	nodes := textNodes(e.dom)
	if !some || len(nodes) != len(runs) {
		return false
	}
	for i, n := range nodes {
		if n.Data != runs[i] {
			return false
		}
	}
	return true
}

func textNodes(n *html.Node) []*html.Node {
	var out []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch c.Type {
		case html.TextNode:
			out = append(out, c)
		case html.ElementNode:
			out = append(out, textNodes(c)...)
		}
	}
	return out
}

// sigOf hashes an element's tags and text, whitespace aside; edit.js computes the same to spot script changes.
func sigOf(n *html.Node, memo map[*html.Node]string) string {
	if s, ok := memo[n]; ok {
		return s
	}
	var b strings.Builder
	b.WriteString(n.Data)
	b.WriteByte('(')
	first := true
	if n.Namespace != "" || n.Data != "template" {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			item := ""
			switch c.Type {
			case html.ElementNode:
				item = sigOf(c, memo)
			case html.TextNode:
				if t := stripSpace(c.Data); t != "" {
					item = "'" + t
				}
			}
			if item == "" {
				continue
			}
			if !first {
				b.WriteByte(',')
			}
			first = false
			b.WriteString(item)
		}
	}
	b.WriteByte(')')
	h := fnv.New32a()
	h.Write([]byte(b.String()))
	s := fmt.Sprintf("%08x", h.Sum32())
	memo[n] = s
	return s
}

func stripSpace(s string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' {
			return -1
		}
		return r
	}, s)
}

// build splits the source into nodes for the valid elements and raw tokens between them.
func (d *htmlDoc) build() {
	d.root = &node{id: -1, start: 0, end: len(d.src)}
	starts, ends := map[int]*elem{}, map[int]*elem{}
	for _, e := range d.cands {
		if e.valid {
			e.node = &node{id: e.id, start: e.start, end: e.end}
			starts[e.open] = e
			ends[e.shut] = e
			d.byRange[span{e.start, e.end}] = e
		}
	}
	stack := []*node{d.root}
	for i, tk := range d.toks {
		top := stack[len(stack)-1]
		raw := d.src[tk.start:tk.end]
		if e := starts[i]; e != nil {
			e.node.open, e.node.parent = raw, top
			top.parts = append(top.parts, &part{node: e.node})
			if !e.void {
				stack = append(stack, e.node)
			}
			continue
		}
		if e := ends[i]; e != nil && e.node == top {
			top.close = raw
			stack = stack[:len(stack)-1]
			continue
		}
		top.parts = append(top.parts, &part{raw: raw, isText: tk.tt == html.TextToken, text: tk.text})
	}
}

func (d *htmlDoc) annotated() []byte {
	var list []*elem
	for _, e := range d.cands {
		if e.valid {
			list = append(list, e)
		}
	}
	file := html.EscapeString(d.file)
	return d.insertAttrs(list, func(e *elem) string {
		s := fmt.Sprintf(` data-vitrine-src="%s:%d-%d" data-vitrine-sig="%s"`, file, e.start, e.end, e.sig)
		if e.text {
			s += ` data-vitrine-edit="text"`
		}
		return s
	})
}

func (d *htmlDoc) find(start, end int) (*elem, error) {
	e := d.byRange[span{start, end}]
	if e == nil {
		return nil, errUnknown
	}
	if e.node.gone {
		return nil, errGone
	}
	return e, nil
}

func (d *htmlDoc) apply(op Op) error {
	e, err := d.find(op.Start, op.End)
	if err != nil {
		return err
	}
	switch op.Op {
	case "text":
		return d.setText(e, op)
	case "delete":
		remove(e.node)
		e.dom.Parent.RemoveChild(e.dom)
	case "duplicate":
		duplicate(e.node)
		e.dom.Parent.InsertBefore(cloneDOM(e.dom), e.dom.NextSibling)
	case "move":
		if op.Ref == nil {
			return errors.New("move needs a ref")
		}
		ref, err := d.find(op.Ref.Start, op.Ref.End)
		if err != nil {
			return err
		}
		if e.dom.Parent != ref.dom.Parent {
			return errSiblings
		}
		if err := move(e.node, ref.node, op.Place); err != nil {
			return err
		}
		e.dom.Parent.RemoveChild(e.dom)
		at := ref.dom
		if op.Place == "after" {
			at = ref.dom.NextSibling
		}
		ref.dom.Parent.InsertBefore(e.dom, at)
	default:
		return fmt.Errorf("unknown change %q", op.Op)
	}
	return nil
}

func (d *htmlDoc) setText(e *elem, op Op) error {
	if !e.text || op.Markdown != nil {
		return errors.New("only the text of this element can change")
	}
	var parts []*part
	var walk func(*node)
	walk = func(n *node) {
		for _, p := range n.parts {
			if p.node != nil {
				walk(p.node)
			} else if p.isText {
				parts = append(parts, p)
			}
		}
	}
	walk(e.node)
	nodes := textNodes(e.dom)
	if len(op.Text) != len(parts) || len(parts) != len(nodes) {
		return errors.New("the text no longer matches this element")
	}
	for i, t := range op.Text {
		nodes[i].Data = t
		if parts[i].text != t {
			parts[i].raw, parts[i].text = []byte(escapeText(t)), t
		}
	}
	return nil
}

var textEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", " ", "&nbsp;", "\x00", "�")

// escapeText makes text safe as HTML content: it can never become markup.
func escapeText(s string) string { return textEscaper.Replace(s) }

func cloneDOM(n *html.Node) *html.Node {
	c := &html.Node{Type: n.Type, DataAtom: n.DataAtom, Data: n.Data, Namespace: n.Namespace, Attr: ownAttrs(n.Attr)}
	for k := n.FirstChild; k != nil; k = k.NextSibling {
		c.AppendChild(cloneDOM(k))
	}
	return c
}

// result serializes the edited source and checks the browser will build exactly the edited tree from it.
func (d *htmlDoc) result() ([]byte, error) {
	out := d.root.bytes()
	got, err := html.Parse(bytes.NewReader(out))
	if err != nil {
		return nil, err
	}
	want, have := flatten(d.tree), flatten(got)
	if len(want) != len(have) {
		return nil, errSideEffects
	}
	for i := range want {
		if want[i] != have[i] {
			return nil, errSideEffects
		}
	}
	return out, nil
}

var errSideEffects = errors.New("this change would also alter other parts of the page; ask your AI to make it instead")

// flatten lists a tree's elements and text, whitespace and comments aside.
func flatten(root *html.Node) []string {
	var out []string
	var text strings.Builder
	flush := func() {
		if t := strings.Join(strings.Fields(text.String()), " "); t != "" {
			out = append(out, "'"+t)
		}
		text.Reset()
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch c.Type {
			case html.TextNode:
				text.WriteString(c.Data)
			case html.ElementNode:
				flush()
				var b strings.Builder
				b.WriteString("<" + c.Namespace + ":" + c.Data)
				for _, a := range ownAttrs(c.Attr) {
					b.WriteString(" " + a.Namespace + ":" + a.Key + "=" + strconv.Quote(a.Val))
				}
				out = append(out, b.String())
				walk(c)
				flush()
				out = append(out, ">")
			}
		}
	}
	walk(root)
	flush()
	return out
}
