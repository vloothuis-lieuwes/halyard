package picture

import (
	"image"
	"image/color"
	"math"

	"github.com/srwiley/rasterx"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// scanner fills paths on dst. The scanner of rasterx goes over the whole
// image for each path; this one keeps the points of a path and goes over
// its bounds only.
type scanner struct {
	dst    *image.RGBA
	r      vector.Rasterizer
	points []scanPoint
	extent fixed.Rectangle26_6
	clip   image.Rectangle // empty for none
	src    image.Image
}

// fixedSize is the largest mask that package vector counts in fixed point.
// Over many rows that moves an edge by up to a pixel, so in a large image
// the mask of a small shape gets extra rows.
const fixedSize = 512

type scanPoint struct {
	x, y  float32
	start bool // of a closed path
}

var _ rasterx.Scanner = (*scanner)(nil)

func newScanner(dst *image.RGBA) *scanner {
	s := &scanner{dst: dst, src: image.Black}
	s.Clear()
	return s
}

func (s *scanner) Start(p fixed.Point26_6) { s.add(p, true) }
func (s *scanner) Line(p fixed.Point26_6)  { s.add(p, false) }

func (s *scanner) add(p fixed.Point26_6, start bool) {
	e := &s.extent
	e.Min.X, e.Min.Y = min(e.Min.X, p.X), min(e.Min.Y, p.Y)
	e.Max.X, e.Max.Y = max(e.Max.X, p.X), max(e.Max.Y, p.Y)
	s.points = append(s.points, scanPoint{float32(p.X) / 64, float32(p.Y) / 64, start})
}

// Draw fills the paths since the last Clear.
func (s *scanner) Draw() {
	if len(s.points) == 0 {
		return
	}
	e := s.extent
	box := image.Rect(e.Min.X.Floor(), e.Min.Y.Floor(), e.Max.X.Ceil(), e.Max.Y.Ceil()).Intersect(s.dst.Bounds())
	if !s.clip.Empty() {
		box = box.Intersect(s.clip)
	}
	if box.Empty() {
		return
	}
	h := box.Dy()
	if c := s.dst.Bounds(); max(c.Dx(), c.Dy()) > fixedSize {
		h = max(h, fixedSize+1)
	}
	s.r.Reset(box.Dx(), h)
	x, y := float32(box.Min.X), float32(box.Min.Y)
	for _, p := range s.points {
		if p.start {
			s.r.MoveTo(p.x-x, p.y-y)
		} else {
			s.r.LineTo(p.x-x, p.y-y)
		}
	}
	// A gradient is a function of the place on dst.
	s.r.Draw(s.dst, box, s.src, box.Min)
}

func (s *scanner) Clear() {
	s.points = s.points[:0]
	const most = fixed.Int26_6(math.MaxInt32)
	s.extent = fixed.Rectangle26_6{Min: fixed.Point26_6{X: most, Y: most}, Max: fixed.Point26_6{X: -most, Y: -most}}
}

func (s *scanner) GetPathExtent() fixed.Rectangle26_6 { return s.extent }

func (s *scanner) SetColor(c any) {
	switch c := c.(type) {
	case color.Color:
		s.src = image.NewUniform(c)
	case rasterx.ColorFunc:
		s.src = funcImage(c)
	}
}

func (s *scanner) SetClip(r image.Rectangle) { s.clip = r }

// SetBounds does nothing: the bounds are those of dst.
func (s *scanner) SetBounds(int, int) {}

// SetWinding does nothing, as in the scanner of rasterx.
func (s *scanner) SetWinding(bool) {}

// funcImage is an image without bounds with the colours of a function.
type funcImage rasterx.ColorFunc

func (f funcImage) At(x, y int) color.Color { return f(x, y) }
func (funcImage) ColorModel() color.Model   { return color.RGBA64Model }
func (funcImage) Bounds() image.Rectangle {
	return image.Rect(-1e9, -1e9, 1e9, 1e9)
}
