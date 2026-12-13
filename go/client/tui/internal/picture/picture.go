// Package picture turns an image file into lines of styled text: block
// characters with two colours per cell, and the labels of an SVG as real
// characters. It reads no file and no network.
package picture

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"time"

	"github.com/srwiley/rasterx"
	xdraw "golang.org/x/image/draw"
)

// Limits on an image file. The caller limits a fetch to MaxBytes.
const (
	MaxBytes    = 4 << 20
	maxSVGBytes = 1 << 20
	// maxPixels is the most pixels a bitmap may decode to.
	maxPixels = 16 << 20
	// keepSide is the longest side of the bitmap that is kept.
	keepSide = 1024
)

// drawTime is the most time drawing an SVG may take. A variable so tests
// can lower it.
var drawTime = 3 * time.Second

var (
	errFormat = errors.New("picture: unknown image format")
	errLarge  = errors.New("picture: image too large")
	errSlow   = errors.New("picture: drawing takes too long")
)

// Picture is a decoded image.
type Picture struct {
	svg  *svgDoc
	img  *image.RGBA // a bitmap on white
	w, h float64     // its own size in CSS pixels
}

// Decode reads a PNG, JPEG, GIF (its first frame) or SVG file. The type
// comes from the bytes, never from a name or a header.
func Decode(data []byte) (p *Picture, err error) {
	defer func() {
		if r := recover(); r != nil {
			p, err = nil, fmt.Errorf("picture: decoder panicked: %v", r)
		}
	}()
	if len(data) > MaxBytes {
		return nil, errLarge
	}
	config, decode := png.DecodeConfig, png.Decode
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
	case bytes.HasPrefix(data, []byte("\xff\xd8\xff")):
		config, decode = jpeg.DecodeConfig, jpeg.Decode
	case bytes.HasPrefix(data, []byte("GIF8")):
		config, decode = gif.DecodeConfig, gif.Decode
	case bytes.Contains(data[:min(len(data), 4096)], []byte("<svg")):
		if len(data) > maxSVGBytes {
			return nil, errLarge
		}
		doc, err := parseSVG(data)
		if err != nil {
			return nil, err
		}
		w, h := doc.size()
		return &Picture{svg: doc, w: w, h: h}, nil
	default:
		return nil, errFormat
	}
	c, err := config(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if c.Width < 1 || c.Height < 1 || c.Width > maxPixels/c.Height {
		return nil, errLarge
	}
	src, err := decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	scale := min(1, keepSide/float64(max(c.Width, c.Height)))
	img := white(atLeast1(float64(c.Width)*scale), atLeast1(float64(c.Height)*scale))
	xdraw.BiLinear.Scale(img, img.Bounds(), src, src.Bounds(), draw.Over, nil)
	return &Picture{img: img, w: float64(c.Width), h: float64(c.Height)}, nil
}

// maxRaster is the most pixels of a raster.
const maxRaster = 4 << 20

// Raster draws the picture with its texts as large as fits in w by h
// pixels, as a PNG file of at most size bytes. To fit in size it draws fewer
// pixels, which the reader must enlarge. A bitmap is not enlarged. All tries
// together take about drawTime at most.
func (p *Picture) Raster(w, h, size int) (file []byte, px image.Point, err error) {
	defer func() {
		if r := recover(); r != nil {
			file, err = nil, fmt.Errorf("picture: drawing panicked: %v", r)
		}
	}()
	if w < 1 || h < 1 || w > 1<<15 || h > 1<<15 {
		return nil, px, errLarge
	}
	scale := min(float64(w)/p.w, float64(h)/p.h)
	if p.img != nil {
		scale = min(scale, float64(p.img.Rect.Dx())/p.w)
	}
	scale = min(scale, math.Sqrt(maxRaster/p.w/p.h))
	var buf bytes.Buffer
	end := time.Now().Add(drawTime) // of all tries
	for range 8 {
		px = image.Pt(atLeast1(p.w*scale), atLeast1(p.h*scale))
		var img *image.RGBA
		if p.svg != nil {
			img = white(px.X, px.Y)
			p.svg.drawOn(img, newScanner(img), true, end)
		} else {
			img = white(px.X, px.Y)
			xdraw.CatmullRom.Scale(img, img.Bounds(), p.img, p.img.Bounds(), draw.Src, nil)
		}
		if time.Now().After(end) {
			return nil, px, errSlow // an SVG may not be whole
		}
		buf.Reset()
		if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, img); err != nil {
			return nil, px, err
		}
		if buf.Len() <= size {
			return buf.Bytes(), px, nil
		}
		scale *= min(0.8, 0.9*math.Sqrt(float64(size)/float64(buf.Len())))
	}
	return nil, px, errLarge
}

func atLeast1(f float64) int { return max(1, int(math.Round(f))) }

// white is an image of w by h pixels on white: figures are made for a
// light page.
func white(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	return img
}

// Fit returns the size in cells of the picture in a box of maxCols by
// maxRows cells. It keeps the aspect; a cell counts as 1 wide and cell high.
// The picture is at most twice its own size, at 8 pixels per column, so an
// icon stays small.
func (p *Picture) Fit(maxCols, maxRows int, cell float64) (cols, rows int) {
	w := min(float64(maxCols), p.w/4, float64(maxRows)*cell*p.w/p.h)
	return min(maxCols, atLeast1(w)), min(maxRows, atLeast1(w*p.h/p.w/cell))
}

// maxDrawing is the most bytes of one drawing, so the limits on the text
// of a row never cut one.
const maxDrawing = 40 << 10

// Draw draws the picture in cols by rows cells of blocks, one string per
// row. A drawing that would pass maxDrawing gets coarser colours, and then fewer
// cells.
func (p *Picture) Draw(cols, rows int, blocks Blocks) (lines []string, err error) {
	defer func() {
		if r := recover(); r != nil {
			lines, err = nil, fmt.Errorf("picture: drawing panicked: %v", r)
		}
	}()
	if cols < 1 || rows < 1 || cols*rows > 1<<15 {
		return nil, errLarge
	}
	for {
		g := p.grid(cols, rows, blockKinds[blocks])
		for step := 4; step <= 32; step *= 2 {
			if lines = g.lines(step); size(lines) <= maxDrawing {
				return lines, nil
			}
		}
		cols, rows = max(1, cols*3/4), max(1, rows*3/4)
	}
}

func size(lines []string) int {
	n := 0
	for _, l := range lines {
		n += len(l) + 1
	}
	return n
}

// cellW is the pixels per column that an SVG is drawn at before its points
// are averaged.
const cellW = 8

// grid draws the picture into cells.
func (p *Picture) grid(cols, rows int, kind blockKind) grid {
	if p.svg == nil {
		img := white(cols*2, rows*kind.rows)
		xdraw.BiLinear.Scale(img, img.Bounds(), p.img, p.img.Bounds(), draw.Src, nil)
		return newGrid(img, cols, rows, kind)
	}
	img, labels := p.svg.draw(cols*cellW, rows*kind.cellH, false)
	g := newGrid(img, cols, rows, kind)
	for _, l := range labels {
		g.label(l)
	}
	return g
}

// draw draws the document in w by h pixels and returns its texts. With
// text set it also draws them, in the built-in fonts.
func (doc *svgDoc) draw(w, h int, text bool) (*image.RGBA, []label) {
	img := white(w, h)
	return img, doc.drawOn(img, newScanner(img), text, time.Now().Add(drawTime))
}

// drawOn draws on img until end; what is left then is not drawn.
func (doc *svgDoc) drawOn(img *image.RGBA, scan rasterx.Scanner, text bool, end time.Time) []label {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	d := &svgDraw{doc: doc, img: img, scan: scan, dash: rasterx.NewDasher(w, h, scan), text: text,
		late: func() bool { return time.Now().After(end) }}
	m := rasterx.Identity.Scale(float64(w)/doc.w, float64(h)/doc.h).Translate(-doc.x, -doc.y)
	st := d.enter(doc.root, svgState{m: m, style: map[string]string{}, opacity: 1, clip: img.Bounds()})
	d.children(doc.root, st, 0)
	return d.labels
}
