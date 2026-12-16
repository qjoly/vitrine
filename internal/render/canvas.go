package render

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"path"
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

// CanvasPage is what a canvas shows outside the viewer (a new tab, an embed): its groups as
// sections, with their notes, pictures and links to the pages on them, in reading order.
func CanvasPage(title string, src []byte) []byte {
	var doc struct {
		Nodes []CanvasNode `json:"nodes"`
	}
	if err := json.Unmarshal(src, &doc); err != nil {
		return ErrorPage(title, "This canvas is not valid JSON Canvas: "+err.Error())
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
	var b bytes.Buffer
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
					fmt.Fprintf(&b, `<p><img src="%s" alt="%s"></p>`, href, html.EscapeString(path.Base(f)))
				} else {
					fmt.Fprintf(&b, `<p><a href="%s">%s</a></p>`, href, html.EscapeString(strings.TrimSuffix(path.Base(f), path.Ext(f))))
				}
			case "link":
				if strings.HasPrefix(n.URL, "https://") || strings.HasPrefix(n.URL, "http://") {
					fmt.Fprintf(&b, `<p><a href="%s" target="_blank" rel="noopener">%s</a></p>`, html.EscapeString(n.URL), html.EscapeString(n.URL))
				}
			}
		}
	}
	write(sections[0])
	for i, g := range groups {
		if g.Label != "" {
			fmt.Fprintf(&b, "<h2>%s</h2>", html.EscapeString(g.Label))
		}
		write(sections[i+1])
	}
	return shell(title, `<style>img{max-width:100%}</style>`,
		`<body class="vt"><main class="vt-page vt-container"><article class="vt-prose"><h1>`+html.EscapeString(title)+`</h1>`+b.String()+`</article></main></body>`)
}
