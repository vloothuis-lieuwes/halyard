package picture

import (
	"bytes"
	"fmt"
	"image/png"
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/srwiley/rasterx"
)

const scanFigure = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 200"><defs>
<linearGradient id="l"><stop offset="0" stop-color="#f00"/><stop offset="1" stop-color="#00f" stop-opacity=".5"/></linearGradient>
<linearGradient id="u" gradientUnits="userSpaceOnUse" x1="250" y1="0" x2="390" y2="60"><stop offset="0" stop-color="#0a0"/><stop offset="1" stop-color="#fff"/></linearGradient>
<radialGradient id="r"><stop offset="0" stop-color="#ff0"/><stop offset="1" stop-color="#083"/></radialGradient>
<marker id="a" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto"><path d="M0 0L10 5L0 10z"/></marker>
<clipPath id="c"><rect x="210" y="110" width="60" height="50"/></clipPath></defs>
<rect x="10" y="10" width="80" height="50" rx="8" fill="#cfe" stroke="#333" stroke-width="3"/>
<circle cx="80" cy="50" r="30" fill="#c00" opacity=".4"/>
<path d="M120 20C160 90 200 -40 235 60" fill="none" stroke="#06c" stroke-width="5" stroke-dasharray="9 5" stroke-opacity=".7"/>
<rect x="250" y="5" width="140" height="55" fill="url(#u)"/>
<rect x="20" y="80" width="90" height="40" fill="url(#l)" transform="rotate(12 60 100)"/>
<ellipse cx="160" cy="120" rx="40" ry="25" fill="url(#r)" stroke="#000"/>
<line x1="20" y1="180" x2="190" y2="150" stroke="#000" stroke-width="2" marker-end="url(#a)" marker-start="url(#a)"/>
<g clip-path="url(#c)"><circle cx="230" cy="130" r="45" fill="url(#l)"/><path d="M150 100L300 170" stroke="#f0f" stroke-width="9"/></g>
<path d="M-60 190L460 170L420 260z" fill="#8a2" fill-opacity=".5"/><circle cx="395" cy="120" r="40" stroke="#555" fill="none" stroke-width="7"/>
<path d="M320 90h40v40h-40zM330 100v20h20v-20z" fill="#407"/></svg>`

// The scanner gives the image of the one of rasterx, which goes over the
// whole image for each path.
func TestScannerAsRasterx(t *testing.T) {
	figures := []string{scanFigure}
	rnd := rand.New(rand.NewSource(1))
	for range 6 {
		var b strings.Builder
		b.WriteString(scanFigure[:strings.Index(scanFigure, "<rect x=\"10\"")])
		for range 12 {
			n := func() int { return rnd.Intn(520) - 60 }
			fmt.Fprintf(&b, `<path d="M%d %dC%d %d %d %d %d %dL%d %d" fill="%s" fill-opacity=".6" stroke="#%06x" stroke-width="%d" transform="rotate(%d)"/>`,
				n(), n(), n(), n(), n(), n(), n(), n(), n(), n(),
				[]string{"none", "#3a7", "url(#l)", "url(#u)", "url(#r)"}[rnd.Intn(5)], rnd.Intn(1<<24), rnd.Intn(9), rnd.Intn(30))
		}
		figures = append(figures, b.String()+"</svg>")
	}
	for i, f := range figures {
		for _, w := range []int{150, 1100} { // both ways of vector to count
			if i > 2 && w > 512 {
				continue // slow under -race
			}
			p, err := Decode([]byte(f))
			if err != nil {
				t.Fatal(err)
			}
			got, want := white(w, w/2), white(w, w/2)
			end := time.Now().Add(time.Hour) // the one of rasterx is slow
			p.svg.drawOn(got, newScanner(got), true, end)
			p.svg.drawOn(want, rasterx.NewScannerGV(w, w/2, want, want.Bounds()), true, end)
			most, at := 0.0, 0
			for j := range got.Pix {
				if d := math.Abs(float64(got.Pix[j]) - float64(want.Pix[j])); d > most {
					most, at = d, j
				}
			}
			if i == 0 {
				t.Logf("width %d: the largest difference is %v", w, most)
			}
			if most > 8 {
				t.Errorf("figure %d, width %d: %v of 255 at %d,%d", i, w, most, at%got.Stride/4, at/got.Stride)
			}
		}
	}
}

func boxes(n int) string {
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1000 500"><rect width="1000" height="500" fill="#fff"/>`)
	for i := range n {
		x, y := i%10*100, i/10*80
		fmt.Fprintf(&b, `<rect x="%d" y="%d" width="90" height="40" rx="6" fill="#cfe" stroke="#333"/><text x="%d" y="%d" font-size="14">Box %d</text>`, x, y, x+10, y+25, i)
	}
	return b.String() + "</svg>"
}

func BenchmarkRaster(b *testing.B) {
	p, err := Decode([]byte(boxes(60)))
	if err != nil {
		b.Fatal(err)
	}
	b.Run("draw", func(b *testing.B) {
		for b.Loop() {
			p.svg.draw(2160, 1080, true)
		}
	})
	b.Run("file", func(b *testing.B) {
		for b.Loop() {
			p.Raster(2160, 1080, 1<<20)
		}
	})
}

// A raster keeps the aspect, the limits on pixels and bytes, and the size
// of a bitmap, and is never a part of a drawing.
func TestRaster(t *testing.T) {
	p, _ := Decode([]byte(boxes(5)))
	for _, c := range []struct{ w, h, size, x, y int }{
		{1080, 570, 1 << 20, 1080, 540}, {3000, 200, 1 << 20, 400, 200}, {20000, 20000, 1 << 20, 2896, 1448},
	} {
		file, px, err := p.Raster(c.w, c.h, c.size)
		if err != nil || px.X != c.x || px.Y != c.y {
			t.Errorf("%+v: %v, %v", c, px, err)
		}
		if conf, err := png.DecodeConfig(bytes.NewReader(file)); err != nil || conf.Width != px.X || conf.Height != px.Y {
			t.Errorf("%+v: file of %v, %v", c, conf, err)
		}
	}
	file, px, err := p.Raster(2160, 1080, 9000)
	if err != nil || len(file) > 9000 || px.X >= 2160 || px.X < 100 {
		t.Errorf("%d bytes, %v, %v; want at most 9000", len(file), px, err)
	}
	var small bytes.Buffer
	png.Encode(&small, white(50, 40))
	p, _ = Decode(small.Bytes())
	if _, px, err := p.Raster(900, 900, 1<<20); err != nil || px.X != 50 || px.Y != 40 {
		t.Errorf("a bitmap of 50 by 40 became %v, %v", px, err)
	}
	for _, c := range [][2]int{{0, 5}, {5, -1}, {1 << 20, 5}} {
		if _, _, err := p.Raster(c[0], c[1], 1<<20); err == nil {
			t.Errorf("%v not refused", c)
		}
	}
	defer func(d time.Duration) { drawTime = d }(drawTime)
	drawTime = time.Nanosecond
	p, _ = Decode([]byte(boxes(60)))
	if _, _, err := p.Raster(2160, 1080, 1<<20); err == nil {
		t.Error("a drawing that was cut off is not refused")
	}
}

// One limit of time holds for all tries to fit a raster in its size, not
// for each.
func TestRasterTime(t *testing.T) {
	// Dashes take the same time at any size.
	p, err := Decode([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 200">` +
		strings.Repeat(`<circle cx="200" cy="100" r="90" fill="none" stroke="#000" stroke-dasharray="1"/>`, 200) + `</svg>`))
	if err != nil {
		t.Fatal(err)
	}
	defer func(d time.Duration) { drawTime = d }(drawTime)
	drawTime = time.Minute
	file, _, err := p.Raster(400, 200, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	p.Raster(400, 200, 1<<20)
	once := time.Since(start)
	drawTime = once * 7 / 5
	// The first try is a byte too large, and there is no time for a second.
	start = time.Now()
	_, _, err = p.Raster(400, 200, len(file)-1)
	took := time.Since(start)
	t.Logf("one try %v, all tries %v, %v", once, took, err)
	if err == nil || took > drawTime+once/2 {
		t.Errorf("took %v with a limit of %v, %v", took, drawTime, err)
	}
}
