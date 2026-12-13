package picture

import (
	"cmp"
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"strings"

	"github.com/rivo/uniseg"
)

// quadrants are the block characters by the points they fill: 8 is the top
// left, 4 the top right, 2 the bottom left and 1 the bottom right.
var quadrants = [16]string{" ", "▗", "▖", "▄", "▝", "▐", "▞", "▟", "▘", "▚", "▌", "▙", "▀", "▜", "▛", "█"}

// rgb is a colour with channels 0 to 255.
type rgb [3]float64

// cell is one character with its colours. A character of two cells leaves
// the second with an empty text.
type cell struct {
	text   string
	fg, bg rgb
	bold   bool
	label  bool
}

// grid is a drawing in cells.
type grid struct {
	cells      [][]cell
	img        *image.RGBA
	cols, rows int
}

// newGrid divides img over cols by rows cells. Each cell has four points
// and two colours: the points are split in the two groups that differ
// least from their mean.
func newGrid(img *image.RGBA, cols, rows int) grid {
	g := grid{img: img, cols: cols, rows: rows, cells: make([][]cell, rows)}
	pw, ph := img.Bounds().Dx()/(cols*2), img.Bounds().Dy()/(rows*2)
	for y := range g.cells {
		g.cells[y] = make([]cell, cols)
		for x := range g.cells[y] {
			var pts [4]rgb
			for i := range pts {
				px, py := (x*2+i%2)*pw, (y*2+i/2)*ph
				pts[i] = point(img, image.Rect(px, py, px+pw, py+ph))
			}
			g.cells[y][x] = split(pts)
		}
	}
	return g
}

// split picks the block character and colours for four points. Masks of 8
// and up are the others with the colours swapped.
func split(pts [4]rgb) cell {
	best := math.Inf(1)
	var out cell
	for mask := range 8 {
		var sum [2]rgb
		var n [2]float64
		for i, p := range pts {
			k := mask >> (3 - i) & 1
			n[k]++
			for c := range p {
				sum[k][c] += p[c]
			}
		}
		for k := range sum {
			for c := range sum[k] {
				sum[k][c] /= max(1, n[k])
			}
		}
		e := 0.0
		for i, p := range pts {
			e += diff(p, sum[mask>>(3-i)&1])
		}
		// The margin keeps a flat cell a blank.
		if e < best-1 {
			best, out = e, cell{text: quadrants[mask], fg: sum[1], bg: sum[0]}
		}
	}
	return out
}

// point is the colour of one point of a cell: the mean of its pixels,
// moved towards the quarter that differs most from it. A line thinner than
// a point would otherwise be too faint to see.
func point(img *image.RGBA, r image.Rectangle) rgb {
	m := mean(img, r)
	n := r.Dx() * r.Dy()
	if n < 4 {
		return m
	}
	px := make([]rgb, 0, n)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			i := img.PixOffset(x, y)
			px = append(px, rgb{float64(img.Pix[i]), float64(img.Pix[i+1]), float64(img.Pix[i+2])})
		}
	}
	slices.SortFunc(px, func(a, b rgb) int { return cmp.Compare(diff(b, m), diff(a, m)) })
	var far rgb
	for _, p := range px[:n/4] {
		for c := range far {
			far[c] += p[c] / float64(n/4)
		}
	}
	for c := range m {
		m[c] += (far[c] - m[c]) * thinLines
	}
	return m
}

// thinLines is how far a point moves towards its most different pixels.
const thinLines = 0.5

func mean(img *image.RGBA, r image.Rectangle) (s rgb) {
	r = r.Intersect(img.Bounds())
	if r.Empty() {
		return rgb{255, 255, 255}
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			i := img.PixOffset(x, y)
			for c := range s {
				s[c] += float64(img.Pix[i+c])
			}
		}
	}
	for c := range s {
		s[c] /= float64(r.Dx() * r.Dy())
	}
	return s
}

func diff(a, b rgb) (d float64) {
	for c := range a {
		d += (a[c] - b[c]) * (a[c] - b[c])
	}
	return d
}

// label puts l on the drawing as characters. When its place is taken by
// another label it moves a row or a few columns; when nothing near is free
// it is left out whole, as half a number is wrong.
func (g grid) label(l label) {
	chars, w := clusters(l.text)
	if w == 0 || w > g.cols {
		return
	}
	cw, ch := float64(g.img.Bounds().Dx())/float64(g.cols), float64(g.img.Bounds().Dy())/float64(g.rows)
	y := int(math.Floor((l.y - 0.35*l.size) / ch))
	x := int(math.Round((l.x+l.width/2)/cw - float64(w)/2))
	switch l.anchor {
	case "start":
		x = int(math.Floor(l.x/cw + 0.3))
	case "end":
		x = int(math.Round((l.x+l.width)/cw)) - w
	}
	if y < 0 || y >= g.rows {
		return
	}
	x = min(max(x, 0), g.cols-w)
	// First with a blank between labels, so that "2" and "1" do not read as 21.
	for _, gap := range []int{1, 0} {
		for _, d := range [][2]int{{0, 0}, {0, 1}, {0, -1}, {1, 0}, {-1, 0}, {2, 0}, {-2, 0}} {
			if g.free(x+d[0], y+d[1], w, gap) {
				g.put(l, chars, x+d[0], y+d[1])
				return
			}
		}
	}
}

// free reports whether w cells from x on row y, and gap cells on both
// sides, hold no label.
func (g grid) free(x, y, w, gap int) bool {
	if x < 0 || y < 0 || y >= g.rows || x+w > g.cols {
		return false
	}
	for i := max(0, x-gap); i < min(g.cols, x+w+gap); i++ {
		if g.cells[y][i].label {
			return false
		}
	}
	return true
}

func (g grid) put(l label, chars []cluster, x, y int) {
	cw, ch := g.img.Bounds().Dx()/g.cols, g.img.Bounds().Dy()/g.rows
	for _, c := range chars {
		for i := range c.width {
			bg := mean(g.img, image.Rect((x+i)*cw, y*ch, (x+i+1)*cw, (y+1)*ch))
			nc := cell{bg: bg, fg: readable(l.color, bg), bold: l.bold, label: true}
			if i == 0 {
				nc.text = c.text
			}
			g.cells[y][x+i] = nc
		}
		x += c.width
	}
}

// cluster is a character as drawn.
type cluster struct {
	text  string
	width int
}

// clusters splits s in characters and returns their width in cells.
// Characters without a width of 1 or 2 are left out.
func clusters(s string) (out []cluster, width int) {
	state := -1
	for s != "" {
		var c string
		var w int
		c, s, w, state = uniseg.FirstGraphemeClusterInString(s, state)
		if w == 1 || w == 2 {
			out = append(out, cluster{c, w})
			width += w
		}
	}
	return out, width
}

// readable is colour c, or black or white when c does not stand out on bg.
func readable(c color.RGBA, bg rgb) rgb {
	fg := rgb{float64(c.R), float64(c.G), float64(c.B)}
	if contrast(fg, bg) >= 3 {
		return fg
	}
	black, white := rgb{}, rgb{255, 255, 255}
	if contrast(black, bg) >= contrast(white, bg) {
		return black
	}
	return white
}

// contrast is the contrast ratio of WCAG 2.
func contrast(a, b rgb) float64 {
	lum := func(c rgb) float64 {
		for i, v := range c {
			if v /= 255; v <= 0.04045 {
				c[i] = v / 12.92
			} else {
				c[i] = math.Pow((v+0.055)/1.055, 2.4)
			}
		}
		return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]
	}
	x, y := lum(a), lum(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// lines draws the cells as text. Colours are rounded to steps of step.
// Escape sequences are built here only, from numbers.
func (g grid) lines(step int) []string {
	out := make([]string, len(g.cells))
	for y, row := range g.cells {
		var sb strings.Builder
		var fg, bg [3]uint8
		bold, hasFG, hasBG := false, false, false
		for _, c := range row {
			f, b := c.fg.round(step), c.bg.round(step)
			if c.text == "" {
				continue // the second cell of the character before
			}
			if !hasBG || b != bg {
				fmt.Fprintf(&sb, "\x1b[48;2;%d;%d;%dm", b[0], b[1], b[2])
				bg, hasBG = b, true
			}
			if c.text != " " && (!hasFG || f != fg) {
				fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%dm", f[0], f[1], f[2])
				fg, hasFG = f, true
			}
			if c.bold != bold {
				sb.WriteString(map[bool]string{true: "\x1b[1m", false: "\x1b[22m"}[c.bold])
				bold = c.bold
			}
			sb.WriteString(c.text)
		}
		out[y] = sb.String() + "\x1b[m"
	}
	return out
}

func (c rgb) round(step int) (out [3]uint8) {
	for i, v := range c {
		n := int(math.Round(v/float64(step))) * step
		out[i] = uint8(min(255, max(0, n)))
	}
	return out
}
