package picture

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

// Limits on an SVG document.
const (
	maxElements = 5000
	maxDepth    = 64
	maxLabels   = 500
	maxLabel    = 200      // code points of one text
	maxAttr     = 64 << 10 // bytes of one attribute
	maxCoord    = 1e5      // a larger number is refused
	maxReach    = 20000    // pixels a shape may reach from the corner
	maxWork     = 5e8      // rows walked by the lines of one shape
	maxDrawn    = 20000    // elements drawn, with those of markers
)

// svgNode is an element of the drawing.
type svgNode struct {
	name  string
	attrs map[string]string
	kids  []*svgNode
	text  string // character data, for text and tspan: name "#text"
}

// svgDoc is a parsed SVG document.
type svgDoc struct {
	root       *svgNode
	x, y, w, h float64 // view box
	ids        map[string]*svgNode
}

// svgAttrs are the attributes read. Others, such as href, event handlers,
// filters and class, are dropped, so nothing they name is ever used.
var svgAttrs = func() map[string]bool {
	m := map[string]bool{}
	for _, a := range strings.Fields(`id viewbox width height x y x1 y1 x2 y2 cx cy r rx ry dx dy d points
		transform fill stroke stroke-width stroke-linecap stroke-linejoin stroke-miterlimit
		stroke-dasharray stroke-dashoffset opacity fill-opacity stroke-opacity display visibility
		clip-path marker-end marker-start refx refy markerwidth markerheight markerunits orient
		font-size font-weight font-style text-anchor offset stop-color stop-opacity
		gradientunits gradienttransform spreadmethod fx fy`) {
		m[a] = true
	}
	return m
}()

var errSVG = errors.New("picture: not a usable SVG")

// parseSVG reads an SVG document. A DTD is skipped and no entity other
// than the five of XML is known, so nothing expands or is fetched.
func parseSVG(data []byte) (*svgDoc, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	doc := &svgDoc{ids: map[string]*svgNode{}}
	var stack []*svgNode
	n := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			if doc.root != nil && len(stack) == 0 {
				break // the end, or text after the root
			}
			return nil, fmt.Errorf("%w: %v", errSVG, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if n++; n > maxElements || len(stack) >= maxDepth {
				return nil, fmt.Errorf("%w: too large", errSVG)
			}
			nd := &svgNode{name: t.Name.Local, attrs: readAttrs(t.Attr)}
			if len(stack) > 0 {
				p := stack[len(stack)-1]
				p.kids = append(p.kids, nd)
			} else if doc.root != nil || nd.name != "svg" {
				return nil, errSVG
			} else {
				doc.root = nd
			}
			if id := nd.attrs["id"]; id != "" && doc.ids[id] == nil {
				doc.ids[id] = nd
			}
			stack = append(stack, nd)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) > 0 {
				if p := stack[len(stack)-1]; p.name == "text" || p.name == "tspan" {
					p.kids = append(p.kids, &svgNode{name: "#text", text: string(t)})
				}
			}
		}
	}
	a := doc.root.attrs
	if vb := floats(a["viewbox"]); len(vb) == 4 {
		doc.x, doc.y, doc.w, doc.h = vb[0], vb[1], vb[2], vb[3]
	} else {
		doc.w, doc.h = length(a["width"]), length(a["height"])
	}
	if !(doc.w > 0 && doc.h > 0 && doc.w/doc.h <= 200 && doc.h/doc.w <= 200) {
		return nil, fmt.Errorf("%w: no size", errSVG)
	}
	return doc, nil
}

// size is the document's own size in CSS pixels, with the aspect of its
// view box.
func (doc *svgDoc) size() (w, h float64) {
	if w = length(doc.root.attrs["width"]); w == 0 {
		w = doc.w
		if h := length(doc.root.attrs["height"]); h != 0 {
			w = h * doc.w / doc.h
		}
	}
	return w, w * doc.h / doc.w
}

func readAttrs(as []xml.Attr) map[string]string {
	m := map[string]string{}
	for _, a := range as {
		k := strings.ToLower(a.Name.Local)
		if a.Name.Space == "" && svgAttrs[k] && len(a.Value) <= maxAttr {
			m[k] = strings.TrimSpace(a.Value)
		}
	}
	for _, a := range as {
		if a.Name.Local == "style" && len(a.Value) <= maxAttr {
			for _, d := range strings.Split(a.Value, ";") {
				k, v, ok := strings.Cut(d, ":")
				if k = strings.ToLower(strings.TrimSpace(k)); ok && svgAttrs[k] {
					m[k] = strings.TrimSpace(v)
				}
			}
		}
	}
	return m
}

// length reads a size in CSS pixels, or 0 for anything else.
func length(s string) float64 {
	if fs := floats(s); len(fs) == 1 && fs[0] > 0 {
		return fs[0]
	}
	return 0
}

// floats reads the numbers of a list.
func floats(s string) []float64 {
	var out []float64
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		f, err := strconv.ParseFloat(strings.TrimSuffix(p, "px"), 64)
		if err != nil || math.Abs(f) > maxCoord || math.IsNaN(f) {
			return nil
		}
		out = append(out, f)
	}
	return out
}

// num reads attribute k of n as a number, or def.
func (n *svgNode) num(k string, def float64) float64 {
	if fs := floats(n.attrs[k]); len(fs) == 1 {
		return fs[0]
	}
	return def
}

// ref is the element that url(#id) in attribute v names, or nil.
func (d *svgDoc) ref(v, name string) *svgNode {
	id, ok := strings.CutPrefix(strings.ReplaceAll(strings.ReplaceAll(v, `"`, ""), "'", ""), "url(#")
	if !ok {
		return nil
	}
	if n := d.ids[strings.TrimSuffix(id, ")")]; n != nil && n.name == name {
		return n
	}
	return nil
}

// svgState is what an element inherits.
type svgState struct {
	m rasterx.Matrix2D
	// style holds the inherited presentation attributes, opacity the
	// product of the opacities.
	style   map[string]string
	opacity float64
	clip    image.Rectangle
}

// inherited are the presentation attributes that children inherit.
var inherited = strings.Fields(`fill stroke stroke-width stroke-linecap stroke-linejoin stroke-miterlimit
	stroke-dasharray stroke-dashoffset fill-opacity stroke-opacity visibility marker-end marker-start
	font-size font-weight font-style text-anchor`)

// label is a text of a drawing, in its pixels.
type label struct {
	text         string
	x, y         float64 // the start of the baseline
	size         float64
	width        float64 // in the built-in font
	anchor       string  // "start", "middle" or "end"
	bold, italic bool
	color        color.RGBA // not premultiplied
}

// svgDraw draws a document.
type svgDraw struct {
	doc    *svgDoc
	img    *image.RGBA
	scan   *rasterx.ScannerGV
	dash   *rasterx.Dasher
	labels []label
	n      int
	text   bool // draw text into img
	late   func() bool
}

func (d *svgDraw) children(n *svgNode, st svgState, depth int) {
	for _, k := range n.kids {
		d.node(k, st, depth)
	}
}

// node draws n. depth guards markers in markers.
func (d *svgDraw) node(n *svgNode, st svgState, depth int) {
	if d.n++; d.n > maxDrawn || d.late() || n.attrs["display"] == "none" {
		return
	}
	st = d.enter(n, st)
	if st.style["visibility"] == "hidden" || st.opacity <= 0 || st.clip.Empty() {
		return
	}
	switch n.name {
	case "g", "svg", "a", "switch":
		d.children(n, st, depth)
	case "text":
		d.drawText(n, st)
	case "rect", "circle", "ellipse", "line", "polyline", "polygon", "path":
		d.shape(n, st)
		if depth == 0 {
			d.markers(n, st)
		}
	}
}

// enter returns the state inside n.
func (d *svgDraw) enter(n *svgNode, st svgState) svgState {
	style := make(map[string]string, len(st.style))
	for k, v := range st.style {
		style[k] = v
	}
	for _, k := range inherited {
		if v := n.attrs[k]; v != "" && v != "inherit" {
			style[k] = v
		}
	}
	st.style = style
	if o, err := strconv.ParseFloat(n.attrs["opacity"], 64); err == nil {
		st.opacity *= min(1, max(0, o))
	}
	if t := n.attrs["transform"]; t != "" {
		st.m = st.m.Mult(transform(t))
	}
	if c := d.doc.ref(n.attrs["clip-path"], "clipPath"); c != nil && len(c.kids) == 1 && c.kids[0].name == "rect" {
		// Only a clip to one rectangle is drawn exactly; a turned one clips
		// to its bounds.
		r := c.kids[0]
		x, y, w, h := r.num("x", 0), r.num("y", 0), r.num("width", 0), r.num("height", 0)
		st.clip = st.clip.Intersect(bounds(st.m, x, y, w, h))
	}
	return st
}

// bounds is the pixel rectangle around a rectangle under m.
func bounds(m rasterx.Matrix2D, x, y, w, h float64) image.Rectangle {
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range [][2]float64{{x, y}, {x + w, y}, {x, y + h}, {x + w, y + h}} {
		px, py := m.Transform(p[0], p[1])
		minX, maxX = min(minX, px), max(maxX, px)
		minY, maxY = min(minY, py), max(maxY, py)
	}
	lim := func(f float64) int { return int(min(maxCoord, max(-maxCoord, math.Round(f)))) }
	return image.Rect(lim(minX), lim(minY), lim(maxX), lim(maxY))
}

// transform reads a transform attribute.
func transform(s string) rasterx.Matrix2D {
	m := rasterx.Identity
	for s != "" {
		name, rest, ok := strings.Cut(s, "(")
		if !ok {
			break
		}
		args, after, ok := strings.Cut(rest, ")")
		if !ok {
			break
		}
		s = after
		a := floats(args)
		if len(a) == 0 {
			continue
		}
		switch strings.Trim(name, ", \t\r\n") {
		case "translate":
			a = append(a, 0)
			m = m.Translate(a[0], a[1])
		case "scale":
			a = append(a, a[0])
			m = m.Scale(a[0], a[1])
		case "rotate":
			r := a[0] * math.Pi / 180
			if len(a) == 3 {
				m = m.Translate(a[1], a[2]).Rotate(r).Translate(-a[1], -a[2])
			} else {
				m = m.Rotate(r)
			}
		case "skewX":
			m = m.SkewX(a[0] * math.Pi / 180)
		case "skewY":
			m = m.SkewY(a[0] * math.Pi / 180)
		case "matrix":
			if len(a) == 6 {
				m = m.Mult(rasterx.Matrix2D{A: a[0], B: a[1], C: a[2], D: a[3], E: a[4], F: a[5]})
			}
		}
	}
	return m
}

// scaleOf is the size of one unit under m.
func scaleOf(m rasterx.Matrix2D) float64 { return math.Sqrt(math.Abs(m.A*m.D - m.B*m.C)) }

// shape draws one shape through oksvg, as a document of its own: oksvg
// knows no text, clip or marker, and drops a whole document on one bad
// attribute.
func (d *svgDraw) shape(n *svgNode, st svgState) {
	scale := scaleOf(st.m)
	if !(scale > 1e-6 && scale < 1e4) {
		return
	}
	e := &svgNode{name: n.name, attrs: map[string]string{}}
	reach, parts, curves := 0.0, 4, true
	for _, k := range []string{"x", "y", "x1", "y1", "x2", "y2", "cx", "cy", "r", "rx", "ry", "width", "height"} {
		v, ok := n.attrs[k]
		if !ok {
			continue
		}
		f, ok := d.coord(k, v)
		if !ok {
			return
		}
		e.attrs[k] = strconv.FormatFloat(f, 'f', -1, 64)
		reach += math.Abs(f)
	}
	switch n.name {
	case "rect":
		// One radius counts for both.
		if rx, ry := e.attrs["rx"], e.attrs["ry"]; rx == "" && ry != "" {
			e.attrs["rx"] = ry
		} else if ry == "" && rx != "" {
			e.attrs["ry"] = rx
		}
	case "polyline", "polygon":
		fs := floats(n.attrs["points"])
		if len(fs) < 4 || len(fs)%2 != 0 {
			return
		}
		for _, f := range fs {
			reach = max(reach, math.Abs(f))
		}
		e.attrs["points"], parts, curves = n.attrs["points"], len(fs)/2, false
	case "path":
		var ok bool
		if e.attrs["d"], parts, reach, ok = pathData(n.attrs["d"]); !ok {
			return
		}
	}
	width := 1.0
	if v := st.style["stroke-width"]; v != "" {
		fs := floats(v)
		if len(fs) != 1 || fs[0] < 0 {
			return
		}
		width = fs[0]
	}
	// The rasteriser walks every row a line crosses, also outside the
	// image, and cuts a curve in more lines the further it reaches.
	px := (reach+width)*scale + math.Abs(st.m.E) + math.Abs(st.m.F)
	work := px * float64(parts)
	if curves {
		work *= math.Sqrt(px)
	}
	if px > maxReach || work > maxWork {
		return
	}

	var defs *svgNode
	if v := st.style["fill"]; v == "" {
		e.attrs["fill"] = "#000000"
	} else if defs = d.doc.gradient(v); defs != nil {
		e.attrs["fill"] = "url(#" + defs.attrs["id"] + ")"
	} else {
		e.paint("fill", v)
	}
	e.paint("stroke", st.style["stroke"])
	for _, k := range []string{"fill-opacity", "stroke-opacity"} {
		if o, err := strconv.ParseFloat(st.style[k], 64); err == nil {
			a, has := e.num(k, 1), min(1, max(0, o))
			e.attrs[k] = strconv.FormatFloat(a*has, 'f', -1, 64)
		}
	}
	for _, k := range []string{"stroke-linecap", "stroke-linejoin", "stroke-miterlimit"} {
		if v := st.style[k]; v != "" {
			e.attrs[k] = v
		}
	}
	var b strings.Builder
	b.WriteString(`<svg viewBox="0 0 1 1">`)
	if defs != nil {
		defs.write(&b)
	}
	e.write(&b)
	b.WriteString(`</svg>`)
	icon, err := oksvg.ReadIconStream(strings.NewReader(b.String()))
	if err != nil {
		return
	}
	if st.clip != d.img.Bounds() {
		// A clip makes drawing slow, so it is set only where there is one.
		d.scan.SetClip(st.clip)
		defer d.scan.SetClip(image.Rectangle{})
	}
	for i := range icon.SVGPaths {
		p := &icon.SVGPaths[i]
		// rasterx does not scale strokes with the shape.
		p.LineWidth = width * scale
		p.Dash = dashes(st.style["stroke-dasharray"], scale, reach*float64(parts))
		p.DashOffset = 0
		if fs := floats(st.style["stroke-dashoffset"]); len(p.Dash) > 0 && len(fs) == 1 && math.Abs(fs[0]) < 1000 {
			p.DashOffset = fs[0] * scale
		}
		p.DrawTransformed(d.dash, st.opacity, st.m)
	}
}

// coord reads a coordinate or size; a percentage is of the view box.
func (d *svgDraw) coord(k, v string) (float64, bool) {
	p, pct := strings.CutSuffix(v, "%")
	fs := floats(p)
	if len(fs) != 1 {
		return 0, false
	}
	if !pct {
		return fs[0], true
	}
	whole := d.doc.w
	if strings.HasPrefix(k, "y") || k == "cy" || k == "ry" || k == "height" {
		whole = d.doc.h
	}
	return fs[0] / 100 * whole, true
}

// paint sets property k of e to colour v, written so that oksvg reads it.
// An unknown colour paints nothing.
func (n *svgNode) paint(k, v string) {
	c, ok := parseColor(v)
	if !ok {
		n.attrs[k] = "none"
		return
	}
	n.attrs[k] = fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	if c.A != 255 {
		n.attrs[k+"-opacity"] = strconv.FormatFloat(float64(c.A)/255, 'f', 3, 64)
	}
}

// parseColor reads a colour. The result is not premultiplied.
func parseColor(s string) (color.RGBA, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "", "none", "transparent":
		return color.RGBA{}, false
	case "currentcolor":
		return color.RGBA{A: 255}, true
	}
	alpha := uint8(255)
	if in, ok := strings.CutPrefix(s, "rgba("); ok {
		fs := floats(strings.ReplaceAll(strings.TrimSuffix(in, ")"), "/", " "))
		if len(fs) != 4 {
			return color.RGBA{}, false
		}
		alpha = uint8(min(1, max(0, fs[3])) * 255)
		s = fmt.Sprintf("rgb(%d,%d,%d)", int(fs[0]), int(fs[1]), int(fs[2]))
	} else if strings.HasPrefix(s, "#") && (len(s) == 9 || len(s) == 5) {
		k := (len(s) - 1) / 4
		a, err := strconv.ParseUint(strings.Repeat(s[len(s)-k:], 3-k), 16, 8)
		if err != nil {
			return color.RGBA{}, false
		}
		alpha, s = uint8(a), s[:len(s)-k]
	}
	c, err := oksvg.ParseSVGColor(s)
	if err != nil || c == nil {
		return color.RGBA{}, false
	}
	r, g, b, _ := c.RGBA()
	return color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), alpha}, true
}

// dashes reads a dash pattern in pixels, or nil for a plain line: also
// when the dashes are so short, or the line so long, that drawing them
// would cost much.
func dashes(s string, scale, length float64) []float64 {
	ds := floats(s)
	sum := 0.0
	for i, v := range ds {
		if v < 0 {
			return nil
		}
		sum += v
		ds[i] = v * scale
	}
	if len(ds) == 0 || len(ds) > 16 || sum*scale < 1 || length/sum > 50000 {
		return nil
	}
	return ds
}

// gradient is the gradient a fill names, or nil.
func (d *svgDoc) gradient(fill string) *svgNode {
	if g := d.ref(fill, "linearGradient"); g != nil {
		return g
	}
	return d.ref(fill, "radialGradient")
}

// write writes n as XML.
func (n *svgNode) write(b *strings.Builder) {
	name := n.name
	b.WriteString("<" + name)
	for k, v := range n.attrs {
		switch k {
		case "gradientunits":
			k = "gradientUnits"
		case "gradienttransform":
			k = "gradientTransform"
		case "spreadmethod":
			k = "spreadMethod"
		}
		b.WriteString(" " + k + `="`)
		_ = xml.EscapeText(b, []byte(v))
		b.WriteString(`"`)
	}
	b.WriteString(">")
	for _, k := range n.kids {
		if k.name != "#text" {
			k.write(b)
		}
	}
	b.WriteString("</" + name + ">")
}

// markers draws the markers at the ends of n, such as arrow heads. Ends
// of curves take the direction of the last two points.
func (d *svgDraw) markers(n *svgNode, st svgState) {
	end := d.doc.ref(st.style["marker-end"], "marker")
	start := d.doc.ref(st.style["marker-start"], "marker")
	if end == nil && start == nil {
		return
	}
	pts := points(n)
	if len(pts) < 2 {
		return
	}
	at := func(mk *svgNode, p, from [2]float64) {
		if mk == nil {
			return
		}
		sw := 1.0
		if mk.attrs["markerunits"] != "userSpaceOnUse" {
			if fs := floats(st.style["stroke-width"]); len(fs) == 1 {
				sw = fs[0]
			}
		}
		angle := mk.num("orient", 0) * math.Pi / 180
		if strings.HasPrefix(mk.attrs["orient"], "auto") {
			angle = math.Atan2(p[1]-from[1], p[0]-from[0])
		}
		w, h := mk.num("markerwidth", 3), mk.num("markerheight", 3)
		s := sw
		if vb := floats(mk.attrs["viewbox"]); len(vb) == 4 && vb[2] > 0 && vb[3] > 0 {
			s *= min(w/vb[2], h/vb[3])
		}
		in := svgState{
			m:       st.m.Translate(p[0], p[1]).Rotate(angle).Scale(s, s).Translate(-mk.num("refx", 0), -mk.num("refy", 0)),
			style:   map[string]string{},
			opacity: st.opacity, clip: st.clip,
		}
		for _, k := range mk.kids {
			d.node(k, in, 1)
		}
	}
	last := len(pts) - 1
	at(end, pts[last], pts[last-1])
	at(start, pts[0], pts[1])
}

// points are the points of a line, polyline or simple path with absolute
// commands, for its markers.
func points(n *svgNode) [][2]float64 {
	switch n.name {
	case "line":
		return [][2]float64{{n.num("x1", 0), n.num("y1", 0)}, {n.num("x2", 0), n.num("y2", 0)}}
	case "polyline", "path":
		s := n.attrs["points"]
		if n.name == "path" {
			s, _, _, _ = pathData(n.attrs["d"])
			if strings.ContainsFunc(s, func(r rune) bool { return unicode.IsLetter(r) && !strings.ContainsRune("MLCQ", r) }) {
				return nil
			}
			s = strings.NewReplacer("M", " ", "L", " ", "C", " ", "Q", " ").Replace(s)
		}
		fs := floats(s)
		var out [][2]float64
		for i := 0; i+1 < len(fs); i += 2 {
			out = append(out, [2]float64{fs[i], fs[i+1]})
		}
		return out
	}
	return nil
}
