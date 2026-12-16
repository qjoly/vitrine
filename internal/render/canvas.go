package render

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"path"
	"regexp"
	"sort"
	"strings"
)

// CanvasNode is a JSON Canvas node (https://jsoncanvas.org/spec/1.0/).
type CanvasNode struct {
	ID     string  `json:"id"`
	Type   string  `json:"type"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	Text   string  `json:"text"`
	File   string  `json:"file"`
	URL    string  `json:"url"`
	Label  string  `json:"label"`
}

// CanvasFiles lists the canvases at the artifact root in the order the viewer shows them as tabs:
// index.canvas first, then by name, numbers in names compared as numbers ("2 Search" before "10 Admin").
func CanvasFiles(paths []string) []string {
	var out []string
	for _, p := range paths {
		if !strings.Contains(p, "/") && strings.EqualFold(path.Ext(p), ".canvas") {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i] == "index.canvas") != (out[j] == "index.canvas") {
			return out[i] == "index.canvas"
		}
		return naturalLess(strings.ToLower(out[i]), strings.ToLower(out[j]))
	})
	return out
}

var orderPrefix = regexp.MustCompile(`^\d+[\s._-]*`)

// CanvasLabel names a canvas tab: its file name without the extension or a leading order number.
func CanvasLabel(p string) string {
	name := strings.TrimSuffix(p, path.Ext(p))
	if name == "index" {
		return "Overview"
	}
	if l := orderPrefix.ReplaceAllString(name, ""); l != "" {
		return l
	}
	return name
}

func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		da, db := digits(a), digits(b)
		if da > 0 && db > 0 {
			na, nb := strings.TrimLeft(a[:da], "0"), strings.TrimLeft(b[:db], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[da:], b[db:]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func digits(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

// CanvasDoc is one canvas of an artifact, for CanvasPage.
type CanvasDoc struct {
	Label string
	Src   []byte
}

// CanvasPage is what a canvas artifact shows outside the viewer (a new tab, an embed): each canvas
// with its groups as sections, their notes, pictures and links to the pages on them, in reading order.
func CanvasPage(title string, canvases []CanvasDoc) []byte {
	var b bytes.Buffer
	for _, c := range canvases {
		if len(canvases) > 1 {
			fmt.Fprintf(&b, "<h2>%s</h2>", html.EscapeString(c.Label))
		}
		writeCanvas(&b, c.Src, len(canvases) > 1)
	}
	return shell(title, `<style>img{max-width:100%}</style>`,
		`<body class="vt"><main class="vt-page vt-container"><article class="vt-prose"><h1>`+html.EscapeString(title)+`</h1>`+b.String()+`</article></main></body>`)
}

func writeCanvas(b *bytes.Buffer, src []byte, nested bool) {
	var doc struct {
		Nodes []CanvasNode `json:"nodes"`
	}
	if err := json.Unmarshal(src, &doc); err != nil {
		fmt.Fprintf(b, `<p>This canvas is not valid JSON Canvas: %s</p>`, html.EscapeString(err.Error()))
		return
	}
	heading := "h2"
	if nested {
		heading = "h3"
	}
	inside := func(n, g CanvasNode) bool {
		return n.ID != g.ID && n.X >= g.X && n.Y >= g.Y && n.X+n.Width <= g.X+g.Width && n.Y+n.Height <= g.Y+g.Height
	}
	var groups []CanvasNode
	for _, n := range doc.Nodes {
		if n.Type == "group" {
			groups = append(groups, n)
		}
	}
	// Each node goes to the smallest group holding it.
	owner := func(n CanvasNode) int {
		best := -1
		for i, g := range groups {
			if inside(n, g) && (best < 0 || g.Width*g.Height < groups[best].Width*groups[best].Height) {
				best = i
			}
		}
		return best
	}
	sections := make([][]CanvasNode, len(groups)+1)
	for _, n := range doc.Nodes {
		if n.Type == "group" {
			continue
		}
		i := owner(n) + 1
		sections[i] = append(sections[i], n)
	}
	write := func(nodes []CanvasNode) {
		sort.SliceStable(nodes, func(i, j int) bool {
			if nodes[i].Y != nodes[j].Y {
				return nodes[i].Y < nodes[j].Y
			}
			return nodes[i].X < nodes[j].X
		})
		for _, n := range nodes {
			switch n.Type {
			case "text":
				if out, err := MarkdownSnippet([]byte(n.Text), false); err == nil {
					b.WriteString(out)
				}
			case "file":
				f := strings.TrimPrefix(n.File, "/")
				href := html.EscapeString("./" + f)
				if strings.HasPrefix(ContentType(f), "image/") {
					fmt.Fprintf(b, `<p><img src="%s" alt="%s"></p>`, href, html.EscapeString(path.Base(f)))
				} else {
					fmt.Fprintf(b, `<p><a href="%s">%s</a></p>`, href, html.EscapeString(strings.TrimSuffix(path.Base(f), path.Ext(f))))
				}
			case "link":
				if strings.HasPrefix(n.URL, "https://") || strings.HasPrefix(n.URL, "http://") {
					fmt.Fprintf(b, `<p><a href="%s" target="_blank" rel="noopener">%s</a></p>`, html.EscapeString(n.URL), html.EscapeString(n.URL))
				}
			}
		}
	}
	write(sections[0])
	for i, g := range groups {
		if g.Label != "" {
			fmt.Fprintf(b, "<%s>%s</%[1]s>", heading, html.EscapeString(g.Label))
		}
		write(sections[i+1])
	}
}
