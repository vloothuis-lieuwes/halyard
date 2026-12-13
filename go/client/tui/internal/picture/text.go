package picture

import (
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// fonts are the built-in fonts: regular, bold, italic and bold italic.
var fonts = sync.OnceValue(func() (out [4]*opentype.Font) {
	for i, ttf := range [][]byte{goregular.TTF, gobold.TTF, goitalic.TTF, gobolditalic.TTF} {
		out[i], _ = opentype.Parse(ttf)
	}
	return out
})

func face(size float64, bold, italic bool) font.Face {
	i := 0
	if bold {
		i++
	}
	if italic {
		i += 2
	}
	f := fonts()[i]
	if f == nil || !(size >= 1 && size <= 2000) {
		return nil
	}
	fc, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72})
	if err != nil {
		return nil
	}
	return fc
}

// drawText draws a text element: the built-in font on a level baseline.
// A turned text is drawn level at its place.
func (d *svgDraw) drawText(n *svgNode, st svgState) {
	x, y := first(n, "x", 0)+first(n, "dx", 0), first(n, "y", 0)+first(n, "dy", 0)
	d.texts(n, st, &x, &y, 0)
}

// first is the first number of attribute k: x and y may be lists.
func first(n *svgNode, k string, def float64) float64 {
	if fs := floats(n.attrs[k]); len(fs) > 0 {
		return fs[0]
	}
	return def
}

func (d *svgDraw) texts(n *svgNode, st svgState, x, y *float64, depth int) {
	for i, k := range n.kids {
		if k.name == "tspan" && depth < 8 && k.attrs["display"] != "none" {
			in := d.enter(k, st)
			*x, *y = first(k, "x", *x)+first(k, "dx", 0), first(k, "y", *y)+first(k, "dy", 0)
			d.texts(k, in, x, y, depth+1)
			continue
		}
		if k.name != "#text" || len(d.labels) >= maxLabels {
			continue
		}
		text := labelText(k.text, i == 0, i == len(n.kids)-1)
		if text == "" || st.style["fill"] == "none" {
			continue
		}
		px, py := st.m.Transform(*x, *y)
		l := label{text: text, x: px, y: py, size: fontSize(st.style["font-size"]) * scaleOf(st.m),
			anchor: st.style["text-anchor"], bold: bold(st.style["font-weight"]),
			italic: st.style["font-style"] == "italic" || st.style["font-style"] == "oblique"}
		fc := face(l.size, l.bold, l.italic)
		if fc == nil || math.Abs(px) > maxCoord || math.Abs(py) > maxCoord {
			continue
		}
		fill, ok := parseColor(st.style["fill"])
		if !ok {
			fill = color.RGBA{A: 255}
		}
		l.color = fill
		l.width = float64(font.MeasureString(fc, text)) / 64
		*x += l.width / scaleOf(st.m)
		switch l.anchor {
		case "middle":
			l.x -= l.width / 2
		case "end":
			l.x -= l.width
		default:
			l.anchor = "start"
		}
		d.labels = append(d.labels, l)
		if d.text {
			dr := font.Drawer{Dst: d.img, Src: image.NewUniform(fill), Face: fc,
				Dot: fixed.Point26_6{X: fixed.Int26_6(l.x * 64), Y: fixed.Int26_6(l.y * 64)}}
			dr.DrawString(text)
		}
	}
}

// labelText is character data as it shows: white space runs become one
// blank, and other characters that do not print are dropped.
func labelText(s string, trimL, trimR bool) string {
	var sb strings.Builder
	blank, n := false, 0
	for _, r := range s {
		if unicode.IsSpace(r) {
			blank = true
			continue
		}
		if !unicode.IsPrint(r) {
			continue
		}
		if n++; n > maxLabel {
			break
		}
		if blank && (sb.Len() > 0 || !trimL) {
			sb.WriteByte(' ')
		}
		blank = false
		sb.WriteRune(r)
	}
	if blank && !trimR && sb.Len() > 0 {
		sb.WriteByte(' ')
	}
	return sb.String()
}

func fontSize(s string) float64 {
	if f, err := strconv.ParseFloat(strings.TrimSuffix(s, "px"), 64); err == nil && f > 0 && f < 2000 {
		return f
	}
	return 16
}

func bold(s string) bool {
	n, err := strconv.Atoi(s)
	return s == "bold" || s == "bolder" || err == nil && n >= 600
}
