package picture

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func svg(body string) string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 200">` + body + `</svg>`
}

// render draws src in a box of 80 by 25 cells, and returns its rows with
// and without styles.
func render(t *testing.T, src string) (raw, plain []string) {
	t.Helper()
	p, err := Decode([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	cols, rows := p.Fit(80, 25, 2)
	raw, err = p.Draw(cols, rows, Quadrants)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range raw {
		plain = append(plain, ansi.Strip(l))
	}
	return raw, plain
}

func pngOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestFitKeepsAspectAndLimits(t *testing.T) {
	cases := []struct {
		w, h             float64
		maxCols, maxRows int
		cols, rows       int
	}{
		{400, 200, 80, 25, 80, 20},
		{400, 400, 80, 25, 50, 25},
		{400, 800, 80, 25, 25, 25},
		{16, 16, 80, 25, 4, 2},    // an icon stays small
		{4000, 10, 80, 25, 80, 1}, // never no row
	}
	for _, c := range cases {
		p := &Picture{w: c.w, h: c.h}
		if cols, rows := p.Fit(c.maxCols, c.maxRows, 2); cols != c.cols || rows != c.rows {
			t.Errorf("%v x %v: got %d x %d, want %d x %d", c.w, c.h, cols, rows, c.cols, c.rows)
		}
	}
}

// Labels are real characters, whole, each at its place.
func TestSVGLabels(t *testing.T) {
	_, rows := render(t, svg(`<rect width="400" height="200" fill="#fff"/>
		<text x="20" y="30">links</text>
		<text x="380" y="30" text-anchor="end">rechts</text>
		<g transform="translate(200 100)"><text text-anchor="middle">mid<tspan>den</tspan> &amp; é</text></g>
		<text x="200" y="180" text-anchor="middle">12</text><text x="200" y="180" text-anchor="middle">34</text>`))
	all := strings.Join(rows, "\n")
	for _, want := range []string{"links", "rechts", "mid", "den", "& é", "12", "34"} {
		if !strings.Contains(all, want) {
			t.Errorf("no label %q in:\n%s", want, all)
		}
	}
	for y, r := range rows {
		if i := strings.Index(r, "links"); i >= 0 && (y > 4 || len([]rune(r[:i])) > 8) {
			t.Errorf("links at row %d, byte %d", y, i)
		}
		if ansi.StringWidth(r) != 80 {
			t.Errorf("row %d is %d wide", y, ansi.StringWidth(r))
		}
	}
}

// Only colours leave the file as escape sequences, and labels only as
// printable characters.
func TestOnlyStylesReachTheTerminal(t *testing.T) {
	raw, _ := render(t, svg(`<rect width="400" height="200" fill="red"/>
		<text x="20" y="60">a&#x9b;31mb&#x202e;c&#x2028;d&#x85;e]52;c;x</text>
		<text x="20" y="120" fill="&#x9b;1m" font-family="x">f</text>`))
	sgr := regexp.MustCompile(`\x1b\[[0-9;]*m`)
	for _, r := range sgr.ReplaceAllString(strings.Join(raw, ""), "") {
		if r < 0x20 || r >= 0x7f && r < 0xa0 || r == 0x202e || r == 0x2028 {
			t.Fatalf("character %U", r)
		}
	}
	if _, err := Decode([]byte(svg("<text>\x1b]52;c;eA==\a</text>"))); err == nil {
		t.Error("a raw escape is not XML")
	}
}

func TestSVGClip(t *testing.T) {
	p, err := Decode([]byte(svg(`<clipPath id="c"><rect x="0" y="0" width="100" height="200"/></clipPath>
		<g clip-path="url(#c)"><rect width="400" height="200" fill="#000"/></g>`)))
	if err != nil {
		t.Fatal(err)
	}
	img, _ := p.svg.draw(400, 200, false)
	if in, out := img.RGBAAt(50, 100), img.RGBAAt(200, 100); in.R != 0 || out.R != 255 {
		t.Errorf("inside %v, outside %v", in, out)
	}
}

// Line width, dashes and an arrow head follow the transform.
func TestSVGStrokesAndMarkers(t *testing.T) {
	p, err := Decode([]byte(svg(`<marker id="m" viewBox="0 0 10 10" refX="5" refY="5" markerWidth="4" markerHeight="4"
		orient="auto"><path d="M0 0L10 5L0 10z"/></marker>
		<line x1="10" y1="10" x2="60" y2="10" stroke="#000" stroke-width="5" transform="scale(4)" marker-end="url(#m)"/>`)))
	if err != nil {
		t.Fatal(err)
	}
	img, _ := p.svg.draw(400, 200, false)
	if c := img.RGBAAt(100, 48); c.R > 20 {
		t.Errorf("line of 20 pixels too thin: %v", c)
	}
	if c := img.RGBAAt(225, 60); c.R > 120 {
		t.Errorf("no arrow head: %v", c)
	}
}

func TestRefused(t *testing.T) {
	// The header promises more pixels than allowed.
	bomb := pngOf(t, image.NewGray(image.Rect(0, 0, 1, 1)))
	binary.BigEndian.PutUint32(bomb[16:], 100_000)
	binary.BigEndian.PutUint32(bomb[20:], 100_000)
	binary.BigEndian.PutUint32(bomb[29:], crc32.ChecksumIEEE(bomb[12:29]))

	cases := map[string]string{
		"pixels":        string(bomb),
		"empty":         "",
		"other type":    "%PDF-1.7",
		"HTML":          "<!doctype html><title>x</title>",
		"big SVG":       svg(strings.Repeat(" ", maxSVGBytes)),
		"big file":      "\x89PNG\r\n\x1a\n" + strings.Repeat("x", MaxBytes),
		"deep":          svg(strings.Repeat("<g>", 100) + strings.Repeat("</g>", 100)),
		"many elements": svg(strings.Repeat("<g/>", maxElements)),
		"no size":       `<svg></svg>`,
		"entity": `<!DOCTYPE svg [<!ENTITY a "aaaa"><!ENTITY b "&a;&a;">]>` +
			svg(`<text x="9" y="50">&b;</text>`),
		"external entity": `<!DOCTYPE svg [<!ENTITY x SYSTEM "file:///etc/passwd">]>` +
			svg(`<text x="9" y="50">&x;</text>`),
	}
	for name, src := range cases {
		if _, err := Decode([]byte(src)); err == nil {
			t.Errorf("%s: not refused", name)
		}
	}
}

// What names another file, or is code, is not drawn and not read.
func TestNoReferences(t *testing.T) {
	_, rows := render(t, svg(`<style>@import "http://x.example/a.css";</style>
		<script>alert(1)</script><image href="http://x.example/a.png" width="400" height="200"/>
		<use href="file:///etc/passwd#x"/><foreignObject><p>html</p></foreignObject>
		<rect width="400" height="200" fill="url(http://x.example/#g)"/>`))
	if s := strings.TrimSpace(strings.Join(rows, "")); s != "" {
		t.Errorf("drawn: %q", s)
	}
}

// Hostile drawings end soon.
func TestHostileDrawingsEnd(t *testing.T) {
	cases := map[string]string{
		"far path":   `<path d="M0 0` + strings.Repeat("L99999 99999L0 -99999", 2000) + `" stroke="#000"/>`,
		"scale":      `<g transform="scale(9999)"><circle r="9999" stroke="#000" stroke-width="9999"/></g>`,
		"nested":     `<g transform="scale(99999)"><g transform="scale(99999)"><g transform="scale(99999)"><circle r="1"/></g></g></g>`,
		"dashes":     `<line x2="9999" y2="9999" stroke="#000" stroke-dasharray=".0001"/>`,
		"many":       strings.Repeat(`<circle cx="200" cy="100" r="300" stroke="#000" stroke-dasharray="1"/>`, 4000),
		"packed arc": `<path d="` + strings.Repeat("a1 1 0 00.5.5", 5000) + `"/>`,
		"NaN":        `<circle cx="NaN" cy="Inf" r="1e999"/><text x="NaN" y="1e999" font-size="NaN">x</text>`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			p, err := Decode([]byte(svg(body)))
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			if _, err := p.Draw(80, 20, Octants); err != nil {
				t.Error(err)
			}
			if d := time.Since(start); d > 4*drawTime {
				t.Errorf("took %v", d)
			}
		})
	}
}

// A bitmap of noise is the worst case for the size of a drawing. It gets
// fewer colours and cells, and no row is cut.
func TestDrawingSize(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	img := image.NewRGBA(image.Rect(0, 0, 600, 400))
	for i := range img.Pix {
		img.Pix[i] = uint8(rnd.Intn(256)) | 1<<7*uint8(i%4/3)
	}
	p, err := Decode(pngOf(t, img))
	if err != nil {
		t.Fatal(err)
	}
	if side := max(p.img.Rect.Dx(), p.img.Rect.Dy()); side > keepSide {
		t.Errorf("keeps %d points", side)
	}
	lines, err := p.Draw(150, 50, Octants)
	if err != nil || size(lines) > maxDrawing || len(lines) < 10 {
		t.Fatalf("%d bytes, %d rows, %v", size(lines), len(lines), err)
	}
	for _, l := range lines {
		if !strings.HasSuffix(l, "\x1b[m") || ansi.StringWidth(l) != ansi.StringWidth(lines[0]) {
			t.Fatalf("row not whole: %q", l)
		}
	}
}

// The points of a cell keep their place and colour.
// The characters by mask, made from the names in Unicode 16, such as
// BLOCK OCTANT-1357.
func TestBlockCharacters(t *testing.T) {
	for kind, want := range map[Blocks]string{
		Quadrants: " ▘▝▀▖▌▞▛▗▚▐▜▄▙▟█",
		Sextants:  " 🬀🬁🬂🬃🬄🬅🬆🬇🬈🬉🬊🬋🬌🬍🬎🬏🬐🬑🬒🬓▌🬔🬕🬖🬗🬘🬙🬚🬛🬜🬝🬞🬟🬠🬡🬢🬣🬤🬥🬦🬧▐🬨🬩🬪🬫🬬🬭🬮🬯🬰🬱🬲🬳🬴🬵🬶🬷🬸🬹🬺🬻█",
		Octants:   " 𜺨𜺫🮂𜴀▘𜴁𜴂𜴃𜴄▝𜴅𜴆𜴇𜴈▀𜴉𜴊𜴋𜴌🯦𜴍𜴎𜴏𜴐𜴑𜴒𜴓𜴔𜴕𜴖𜴗𜴘𜴙𜴚𜴛𜴜𜴝𜴞𜴟🯧𜴠𜴡𜴢𜴣𜴤𜴥𜴦𜴧𜴨𜴩𜴪𜴫𜴬𜴭𜴮𜴯𜴰𜴱𜴲𜴳𜴴𜴵🮅𜺣𜴶𜴷𜴸𜴹𜴺𜴻𜴼𜴽𜴾𜴿𜵀𜵁𜵂𜵃𜵄▖𜵅𜵆𜵇𜵈▌𜵉𜵊𜵋𜵌▞𜵍𜵎𜵏𜵐▛𜵑𜵒𜵓𜵔𜵕𜵖𜵗𜵘𜵙𜵚𜵛𜵜𜵝𜵞𜵟𜵠𜵡𜵢𜵣𜵤𜵥𜵦𜵧𜵨𜵩𜵪𜵫𜵬𜵭𜵮𜵯𜵰𜺠𜵱𜵲𜵳𜵴𜵵𜵶𜵷𜵸𜵹𜵺𜵻𜵼𜵽𜵾𜵿𜶀𜶁𜶂𜶃𜶄𜶅𜶆𜶇𜶈𜶉𜶊𜶋𜶌𜶍𜶎𜶏▗𜶐𜶑𜶒𜶓▚𜶔𜶕𜶖𜶗▐𜶘𜶙𜶚𜶛▜𜶜𜶝𜶞𜶟𜶠𜶡𜶢𜶣𜶤𜶥𜶦𜶧𜶨𜶩𜶪𜶫▂𜶬𜶭𜶮𜶯𜶰𜶱𜶲𜶳𜶴𜶵𜶶𜶷𜶸𜶹𜶺𜶻𜶼𜶽𜶾𜶿𜷀𜷁𜷂𜷃𜷄𜷅𜷆𜷇𜷈𜷉𜷊𜷋𜷌𜷍𜷎𜷏𜷐𜷑𜷒𜷓𜷔𜷕𜷖𜷗𜷘𜷙𜷚▄𜷛𜷜𜷝𜷞▙𜷟𜷠𜷡𜷢▟𜷣▆𜷤𜷥█",
	} {
		if got := strings.Join(blockKinds[kind].chars, ""); got != want {
			t.Errorf("kind %d: got %q, want %q", kind, got, want)
		}
	}
}

// A bitmap with a blue point at the top right and one at the bottom left.
func TestBlocks(t *testing.T) {
	for kind, char := range map[Blocks]string{Quadrants: "▞", Sextants: "🬑", Octants: "𜴷"} {
		h := blockKinds[kind].rows
		img := image.NewRGBA(image.Rect(0, 0, 2, h))
		for y := range h {
			for x := range 2 {
				c := color.RGBA{R: 255, A: 255}
				if x == 1 && y == 0 || x == 0 && y == h-1 {
					c = color.RGBA{B: 255, A: 255}
				}
				img.SetRGBA(x, y, c)
			}
		}
		p, err := Decode(pngOf(t, img))
		if err != nil {
			t.Fatal(err)
		}
		got := p.grid(1, 1, blockKinds[kind]).lines(1)[0]
		want := fmt.Sprintf("\x1b[48;2;255;0;0m\x1b[38;2;0;0;255m%s\x1b[m", char)
		if got != want {
			t.Errorf("kind %d: got %q, want %q", kind, got, want)
		}
	}
}
