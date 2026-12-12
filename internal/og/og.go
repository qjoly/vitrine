// Package og renders the 1200×630 card image that link unfurlers (Slack, Teams…) show for a page.
package og

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

const (
	Width  = 1200
	Height = 630
	// revision changes the keys, so unfurlers refetch after a design change.
	revision = "1"
)

var (
	//go:embed fonts/Inter-Regular.ttf
	regularTTF []byte
	//go:embed fonts/Inter-SemiBold.ttf
	semiboldTTF []byte

	regular  = mustParse(regularTTF)
	semibold = mustParse(semiboldTTF)
)

var (
	paper  = color.RGBA{0xF4, 0xF3, 0xEF, 0xFF}
	ink    = color.RGBA{0x1B, 0x1A, 0x17, 0xFF}
	muted  = color.RGBA{0x6B, 0x67, 0x60, 0xFF}
	accent = color.RGBA{0xE2, 0x55, 0x3A, 0xFF}
)

// Card is what one image shows. Owner and Locked pick the footer.
type Card struct {
	Instance    string `json:"i"`
	Host        string `json:"h"`
	Accent      string `json:"a"` // #RRGGBB
	Title       string `json:"t"`
	Description string `json:"d"`
	Owner       string `json:"o"`
	Locked      bool   `json:"l"`
}

// Key identifies the rendered image, for ETags and cache-busting URLs.
func (c Card) Key() string {
	b, _ := json.Marshal(c)
	sum := sha256.Sum256(append([]byte(revision), b...))
	return hex.EncodeToString(sum[:8])
}

var cache = struct {
	sync.Mutex
	m map[string][]byte
}{m: map[string][]byte{}}

// PNG renders c, memoised by key.
func PNG(c Card) ([]byte, error) {
	k := c.Key()
	cache.Lock()
	b, ok := cache.m[k]
	cache.Unlock()
	if ok {
		return b, nil
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, Render(c)); err != nil {
		return nil, err
	}
	cache.Lock()
	if len(cache.m) >= 256 {
		clear(cache.m)
	}
	cache.m[k] = buf.Bytes()
	cache.Unlock()
	return buf.Bytes(), nil
}

// Render draws c.
func Render(c Card) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, Width, Height))
	acc := parseHex(c.Accent, accent)
	background(img, acc)
	watermark(img, acc)

	const padX, padY, markSize = 80.0, 64.0, 60.0
	right := Width - padX

	// Header: mark and instance name.
	mark(img, padX, padY, markSize)
	name := newFace(semibold, 30, -0.01)
	name.draw(img, name.fit(clean(semibold, c.Instance), fixed.I(560)), padX+markSize+20, padY+markSize/2+name.capHalf(), ink)

	// Footer: the owner, a lock or the organization badge, and the host.
	const avatar = 60.0
	footY := Height - padY - avatar/2
	host := newFace(regular, 24, 0)
	hostText := host.fit(clean(regular, c.Host), fixed.I(420))
	hostW := float64(host.width(hostText)) / 64
	host.draw(img, hostText, right-hostW, footY+host.capHalf(), muted)
	label := newFace(semibold, 26, -0.005)
	labelMax := fixed.Int26_6((right - hostW - 48 - padX - avatar - 18) * 64)
	switch {
	case c.Owner != "":
		circle(img, padX+avatar/2, footY, avatar/2, acc)
		ini := newFace(semibold, 24, 0)
		txt := initials(c.Owner)
		ini.draw(img, txt, padX+avatar/2-float64(ini.width(txt))/128, footY+ini.capHalf(), contrastOn(acc))
		label.draw(img, label.fit(clean(semibold, c.Owner), labelMax), padX+avatar+18, footY+label.capHalf(), ink)
	case c.Locked:
		circle(img, padX+avatar/2, footY, avatar/2, color.RGBA{0xE6, 0xE3, 0xDB, 0xFF})
		lock(img, padX+avatar/2, footY, muted)
		label.draw(img, "Sign in to open it", padX+avatar+18, footY+label.capHalf(), muted)
	default:
		circle(img, padX+avatar/2, footY, avatar/2, lerp(paper, acc, 0.16))
		people(img, padX+avatar/2, footY, acc)
		label.draw(img, "Shared with the organization", padX+avatar+18, footY+label.capHalf(), muted)
	}

	// Title and description, centred between header and footer.
	width := fixed.I(int(right - padX))
	title := clean(semibold, c.Title)
	if title == "" {
		title = "Untitled"
	}
	var tf *face
	var lines []string
	for _, opt := range []struct {
		size float64
		max  int
	}{{72, 2}, {60, 3}} {
		tf = newFace(semibold, opt.size, -0.022)
		var cut bool
		if lines, cut = tf.wrap(title, width, opt.max); !cut {
			break
		}
	}
	df := newFace(regular, 30, -0.006)
	var desc []string
	if len(lines) <= 2 {
		desc, _ = df.wrap(clean(regular, c.Description), width, 2)
	}

	tLead, dLead, gap := tf.size*1.12, df.size*1.42, tf.size*0.62
	h := tf.capHeight() + float64(len(lines)-1)*tLead
	if len(desc) > 0 {
		h += gap + df.capHeight() + float64(len(desc)-1)*dLead
	}
	top, bottom := padY+markSize, footY-avatar/2
	y := top + (bottom-top-h)/2 + tf.capHeight()
	for _, l := range lines {
		tf.draw(img, l, padX, y, ink)
		y += tLead
	}
	y += gap + df.capHeight() - tLead
	for _, l := range desc {
		df.draw(img, l, padX, y, muted)
		y += dLead
	}
	return img
}

// background is warm paper with a soft accent glow in the top-right corner.
func background(img *image.RGBA, acc color.RGBA) {
	for y := range Height {
		for x := range Width {
			a := glow(x, y, 1150, -90, 760, 0.30) + glow(x, y, -160, 760, 620, 0.06)
			i := img.PixOffset(x, y)
			img.Pix[i] = mix(paper.R, acc.R, a)
			img.Pix[i+1] = mix(paper.G, acc.G, a)
			img.Pix[i+2] = mix(paper.B, acc.B, a)
			img.Pix[i+3] = 0xFF
		}
	}
}

func glow(x, y int, cx, cy, r, peak float64) float64 {
	d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy) / r
	if d >= 1 {
		return 0
	}
	t := 1 - d
	return peak * t * t
}

func mix(a, b uint8, t float64) uint8 {
	return uint8(float64(a) + (float64(b)-float64(a))*t + 0.5)
}

// paint covers the pixels inside the signed distance field sd (negative inside), antialiased.
func paint(img *image.RGBA, box image.Rectangle, sd func(x, y float64) float64, col func(x, y float64) color.RGBA, opacity float64) {
	box = box.Intersect(img.Rect)
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			a := math.Min(1, 0.5-sd(px, py))
			if a <= 0 {
				continue
			}
			c := col(px, py)
			i := img.PixOffset(x, y)
			a *= opacity
			img.Pix[i] = mix(img.Pix[i], c.R, a)
			img.Pix[i+1] = mix(img.Pix[i+1], c.G, a)
			img.Pix[i+2] = mix(img.Pix[i+2], c.B, a)
		}
	}
}

func solid(c color.RGBA) func(x, y float64) color.RGBA {
	return func(float64, float64) color.RGBA { return c }
}

func bounds(x0, y0, x1, y1 float64) image.Rectangle {
	return image.Rect(int(math.Floor(x0))-1, int(math.Floor(y0))-1, int(math.Ceil(x1))+1, int(math.Ceil(y1))+1)
}

func sdRoundRect(px, py, cx, cy, hw, hh, r float64) float64 {
	qx, qy := math.Abs(px-cx)-hw+r, math.Abs(py-cy)-hh+r
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

func sdSegment(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	t := math.Max(0, math.Min(1, ((px-ax)*dx+(py-ay)*dy)/(dx*dx+dy*dy)))
	return math.Hypot(px-ax-t*dx, py-ay-t*dy)
}

// watermark echoes the mark's two strokes, oversized, behind the top-right corner.
func watermark(img *image.RGBA, acc color.RGBA) {
	const s, x, y = 9.0, 800.0, -150.0
	at := func(u, v float64) (float64, float64) { return x + u*s, y + v*s }
	box := bounds(x, y, x+64*s, y+64*s)
	ax, ay := at(43.5, 15.5)
	bx, by := at(32, 48.5)
	paint(img, box, func(px, py float64) float64 { return sdSegment(px, py, ax, ay, bx, by) - 5.25*s },
		solid(color.RGBA{0xFF, 0xFF, 0xFF, 0xFF}), 0.4)
	ax, ay = at(20.5, 15.5)
	paint(img, box, func(px, py float64) float64 { return sdSegment(px, py, ax, ay, bx, by) - 5.25*s },
		solid(acc), 0.07)
}

// mark draws the Prisme mark (web/public/favicon.svg) with its top-left corner at x, y.
func mark(img *image.RGBA, x, y, size float64) {
	s := size / 64
	box := bounds(x, y, x+size, y+size)
	at := func(u, v float64) (float64, float64) { return x + u*s, y + v*s }
	cx, cy := at(32, 32)
	top, bot := color.RGBA{0x2B, 0x28, 0x25, 0xFF}, color.RGBA{0x15, 0x14, 0x12, 0xFF}
	paint(img, box, func(px, py float64) float64 { return sdRoundRect(px, py, cx, cy, 32*s, 32*s, 15*s) },
		func(_, py float64) color.RGBA { return lerp(top, bot, (py-y)/size) }, 1)
	paint(img, box, func(px, py float64) float64 {
		return math.Abs(sdRoundRect(px, py, cx, cy, 31.25*s, 31.25*s, 14.25*s)) - 0.75*s
	}, solid(color.RGBA{0xFF, 0xFF, 0xFF, 0xFF}), 0.08)
	ax, ay := at(43.5, 15.5)
	bx, by := at(32, 48.5)
	paint(img, box, func(px, py float64) float64 { return sdSegment(px, py, ax, ay, bx, by) - 5.25*s },
		solid(color.RGBA{0xFB, 0xFA, 0xF8, 0xFF}), 0.92)
	ax, ay = at(20.5, 15.5)
	from, to := color.RGBA{0xF6, 0xA8, 0x5E, 0xFF}, color.RGBA{0xE2, 0x55, 0x3A, 0xFF}
	paint(img, box, func(px, py float64) float64 { return sdSegment(px, py, ax, ay, bx, by) - 5.25*s },
		func(px, py float64) color.RGBA { return lerp(from, to, ((px-ax)/(bx-ax)+(py-ay)/(by-ay))/2) }, 0.94)
}

func circle(img *image.RGBA, cx, cy, r float64, c color.RGBA) {
	paint(img, bounds(cx-r, cy-r, cx+r, cy+r), func(px, py float64) float64 { return math.Hypot(px-cx, py-cy) - r }, solid(c), 1)
}

// lock draws a padlock centred on cx, cy.
func lock(img *image.RGBA, cx, cy float64, c color.RGBA) {
	box := bounds(cx-14, cy-16, cx+14, cy+16)
	paint(img, box, func(px, py float64) float64 { return sdRoundRect(px, py, cx, cy+5.5, 11, 8, 3) }, solid(c), 1)
	const r, w = 6.5, 2.8
	sy := cy - 6
	paint(img, box, func(px, py float64) float64 {
		d := math.Min(sdSegment(px, py, cx-r, sy, cx-r, cy), sdSegment(px, py, cx+r, sy, cx+r, cy))
		if py <= sy {
			d = math.Min(d, math.Abs(math.Hypot(px-cx, py-sy)-r))
		}
		return d - w/2
	}, solid(c), 1)
}

// people draws two head-and-shoulders silhouettes centred on cx, cy.
func people(img *image.RGBA, cx, cy float64, c color.RGBA) {
	box := bounds(cx-20, cy-20, cx+20, cy+20)
	person := func(px, py, x, y, head float64) float64 {
		h := math.Hypot(px-x, py-y) - head
		body := math.Max(math.Hypot(px-x, py-y-head*3.3)-head*2, py-(cy+11))
		return math.Min(h, body)
	}
	front := func(px, py float64) float64 { return person(px, py, cx-3.5, cy-5.5, 5.6) }
	paint(img, box, func(px, py float64) float64 {
		return math.Max(person(px, py, cx+8, cy-8, 4.5), 2.4-front(px, py))
	}, solid(c), 0.6)
	paint(img, box, front, solid(c), 1)
}

func lerp(a, b color.RGBA, t float64) color.RGBA {
	t = math.Max(0, math.Min(1, t))
	return color.RGBA{mix(a.R, b.R, t), mix(a.G, b.G, t), mix(a.B, b.B, t), 0xFF}
}

func parseHex(s string, def color.RGBA) color.RGBA {
	if len(s) != 7 || s[0] != '#' {
		return def
	}
	v, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		return def
	}
	return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 0xFF}
}

// contrastOn picks ink or white text for an accent background (WCAG relative luminance).
func contrastOn(c color.RGBA) color.RGBA {
	lin := func(v uint8) float64 {
		f := float64(v) / 255
		if f <= 0.03928 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	l := 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
	if (l+0.05)/0.05 > 1.05/(l+0.05) {
		return ink
	}
	return color.RGBA{0xFF, 0xFF, 0xFF, 0xFF}
}

// initials mirrors the web app's avatars.
func initials(name string) string {
	parts := strings.FieldsFunc(name, func(r rune) bool { return unicode.IsSpace(r) || r == '.' || r == '_' || r == '-' })
	var out []rune
	if len(parts) >= 2 {
		for _, p := range parts[:2] {
			r, _ := utf8.DecodeRuneInString(p)
			out = append(out, r)
		}
	} else {
		out = []rune(strings.TrimSpace(name))
		out = out[:min(2, len(out))]
	}
	if len(out) == 0 {
		return "?"
	}
	return strings.ToUpper(string(out))
}

// clean collapses whitespace and drops runes the font cannot draw (emoji, CJK).
func clean(f *sfnt.Font, s string) string {
	var buf sfnt.Buffer
	var b strings.Builder
	for _, r := range s {
		if unicode.IsSpace(r) {
			b.WriteRune(' ')
		} else if i, err := f.GlyphIndex(&buf, r); err == nil && i != 0 && unicode.IsPrint(r) {
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

type face struct {
	font.Face
	f     *sfnt.Font
	size  float64
	track fixed.Int26_6
}

func newFace(f *sfnt.Font, size, trackEm float64) *face {
	ff, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		panic(err)
	}
	return &face{Face: ff, f: f, size: size, track: fixed.Int26_6(trackEm * size * 64)}
}

// Inter's cap height is 1490/2048 em.
func (f *face) capHeight() float64 { return f.size * 1490 / 2048 }

// capHalf is the baseline offset that centres capitals on a line.
func (f *face) capHalf() float64 { return f.capHeight() / 2 }

func (f *face) width(s string) fixed.Int26_6 {
	var w fixed.Int26_6
	prev := rune(-1)
	for _, r := range s {
		if prev >= 0 {
			w += f.Kern(prev, r) + f.track
		}
		a, _ := f.GlyphAdvance(r)
		w += a
		prev = r
	}
	return w
}

func (f *face) draw(img *image.RGBA, s string, x, y float64, c color.RGBA) {
	src := image.NewUniform(c)
	dot := fixed.Point26_6{X: fixed.Int26_6(x * 64), Y: fixed.Int26_6(y * 64)}
	prev := rune(-1)
	for _, r := range s {
		if prev >= 0 {
			dot.X += f.Kern(prev, r) + f.track
		}
		dr, mask, mp, adv, ok := f.Glyph(dot, r)
		if ok {
			draw.DrawMask(img, dr, src, image.Point{}, mask, mp, draw.Over)
		}
		dot.X += adv
		prev = r
	}
}

// prefix counts the leading runes of r that fit in w.
func (f *face) prefix(r []rune, w fixed.Int26_6) int {
	var x fixed.Int26_6
	for i, c := range r {
		if i > 0 {
			x += f.Kern(r[i-1], c) + f.track
		}
		a, _ := f.GlyphAdvance(c)
		if x += a; x > w {
			return i
		}
	}
	return len(r)
}

// fit cuts s with an ellipsis to width w.
func (f *face) fit(s string, w fixed.Int26_6) string {
	if f.width(s) <= w {
		return s
	}
	r := []rune(s)
	cut := string(r[:f.prefix(r, w-f.width("…"))])
	return strings.TrimRightFunc(cut, func(c rune) bool { return unicode.IsSpace(c) || unicode.IsPunct(c) }) + "…"
}

// wrap breaks s into at most n lines of width w; cut reports that text was left out.
func (f *face) wrap(s string, w fixed.Int26_6, n int) (lines []string, cut bool) {
	cur := ""
	words := strings.Fields(s)
	for i := 0; i < len(words); i++ {
		next := words[i]
		if cur != "" {
			next = cur + " " + next
		}
		if f.width(next) <= w {
			cur = next
			continue
		}
		if cur != "" {
			lines, cur = append(lines, cur), ""
			i--
		} else {
			// A word wider than the line: break it where it overflows.
			r := []rune(words[i])
			k := max(1, f.prefix(r, w))
			lines = append(lines, string(r[:k]))
			words[i] = string(r[k:])
			i--
		}
		if len(lines) == n {
			lines[n-1] = f.ellipsis(lines[n-1], w)
			return lines, true
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines, false
}

// ellipsis ends a line that has more after it, dropping whole words to make room.
func (f *face) ellipsis(line string, w fixed.Int26_6) string {
	for {
		t := strings.TrimRightFunc(line, func(c rune) bool { return unicode.IsSpace(c) || unicode.IsPunct(c) }) + "…"
		if f.width(t) <= w {
			return t
		}
		i := strings.LastIndexByte(line, ' ')
		if i <= 0 {
			return f.fit(line, w)
		}
		line = line[:i]
	}
}

func mustParse(b []byte) *sfnt.Font {
	f, err := opentype.Parse(b)
	if err != nil {
		panic(err)
	}
	return f
}
