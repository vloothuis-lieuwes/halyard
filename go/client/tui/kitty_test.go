package tui

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

// fakeTerm is a terminal: it keeps the cells and the images of what the app
// writes, and answers its requests.
type fakeTerm struct {
	t       *testing.T
	answers *io.PipeWriter
	name    string // answer to XTVERSION
	test    string // answer to the test image
	profile colorprofile.Profile
	env     map[string]string
	stdout  io.Writer // when set, f is the output of an option

	mu       sync.Mutex
	w, h     int
	cells    [][]uv.Cell
	x, y     int
	top, bot int // the scroll region
	wrap     bool
	last     string // for REP
	pen      uv.Style
	alt      bool
	entered  bool // the alternate screen was on
	raw      []byte
	images   map[int]sentImage // of the alternate screen
	main     map[int]sentImage // of the main screen
	loading  *sentImage
	sent     int
	unknown  []string
}

type sentImage struct {
	opts kitty.Options
	data []byte
	img  image.Image
}

func newFakeTerm(t *testing.T, w, h int, answers *io.PipeWriter) *fakeTerm {
	f := &fakeTerm{t: t, answers: answers, name: "ghostty 1.4.0", test: "OK", profile: colorprofile.TrueColor, images: map[int]sentImage{}, main: map[int]sentImage{}}
	f.resize(w, h)
	return f
}

func (f *fakeTerm) resize(w, h int) {
	f.w, f.h, f.top, f.bot = w, h, 0, h-1
	f.cells = make([][]uv.Cell, h)
	for y := range f.cells {
		f.cells[y] = f.blank()
	}
}

func (f *fakeTerm) blank() []uv.Cell {
	row := make([]uv.Cell, f.w)
	for x := range row {
		row[x] = uv.EmptyCell
	}
	return row
}

func (f *fakeTerm) answer(s string) { go f.answers.Write([]byte(s)) }

func (f *fakeTerm) Write(b []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.raw = append(f.raw, b...)
	p := ansi.NewParser()
	var state byte
	reply := ""
	for s := string(b); s != ""; {
		seq, width, n, next := ansi.DecodeSequence(s, state, p)
		state, s = next, s[n:]
		switch {
		case width > 0:
			f.print(seq, width)
		case ansi.HasApcPrefix(seq):
			reply += f.graphics(strings.TrimSuffix(strings.TrimPrefix(seq, "\x1b_G"), "\x1b\\"))
		case ansi.HasCsiPrefix(seq):
			reply += f.csi(seq, ansi.Cmd(p.Command()), p.Params())
		case seq == "\r":
			f.x, f.wrap = 0, false
		case seq == "\b":
			f.x, f.wrap = max(0, f.x-1), false
		case seq == "\n":
			f.lineFeed()
		case seq == "\x1bM":
			if f.y == f.top {
				f.scroll(f.top, -1)
			} else {
				f.y = max(0, f.y-1)
			}
		case ansi.HasOscPrefix(seq):
		default:
			f.unknown = append(f.unknown, seq)
		}
	}
	if reply != "" {
		f.answer(reply)
	}
	return len(b), nil
}

func (f *fakeTerm) lineFeed() {
	if f.y == f.bot {
		f.scroll(f.top, 1)
	} else {
		f.y = min(f.h-1, f.y+1)
	}
	f.wrap = false
}

func (f *fakeTerm) print(s string, width int) {
	if f.wrap {
		f.x = 0
		f.lineFeed()
	}
	f.cells[f.y][f.x] = uv.Cell{Content: s, Width: width, Style: f.pen}
	for i := 1; i < width && f.x+i < f.w; i++ {
		f.cells[f.y][f.x+i] = uv.Cell{}
	}
	f.last = s
	if f.x += width; f.x >= f.w {
		f.x, f.wrap = f.w-1, true
	}
}

// scroll moves the rows from row from to the end of the region n up.
func (f *fakeTerm) scroll(from, n int) {
	for ; n > 0; n-- {
		copy(f.cells[from:f.bot+1], f.cells[from+1:f.bot+1])
		f.cells[f.bot] = f.blank()
	}
	for ; n < 0; n++ {
		copy(f.cells[from+1:f.bot+1], f.cells[from:f.bot])
		f.cells[from] = f.blank()
	}
}

func (f *fakeTerm) erase(y, from, to int) {
	for x := max(0, from); x < min(f.w, to); x++ {
		f.cells[y][x] = uv.EmptyCell
	}
}

func (f *fakeTerm) csi(seq string, cmd ansi.Cmd, ps ansi.Params) (reply string) {
	arg := func(i, def int) int {
		if v, _, ok := ps.Param(i, def); ok && v != 0 {
			return v
		}
		return def
	}
	n := arg(0, 1)
	at := func(x, y int) { f.x, f.y, f.wrap = min(max(x, 0), f.w-1), min(max(y, 0), f.h-1), false }
	if cmd.Prefix() != 0 || cmd.Intermediate() != 0 {
		switch {
		case seq == ansi.RequestNameVersion && f.name != "":
			return "\x1bP>|" + f.name + "\x1b\\"
		case seq == ansi.SetModeAltScreenSaveCursor:
			// The images with a virtual placement stay, as in Ghostty and kitty.
			f.alt, f.entered = true, true
			f.resize(f.w, f.h)
		case seq == ansi.ResetModeAltScreenSaveCursor:
			f.alt = false
		case seq == ansi.RequestModeAltScreenSaveCursor:
			return fmt.Sprintf("\x1b[?1049;%d$y", map[bool]int{true: 1, false: 2}[f.alt])
		}
		return ""
	}
	switch cmd.Final() {
	case 'm':
		uv.ReadStyle(ps, &f.pen)
	case 'H':
		at(arg(1, 1)-1, n-1)
	case 'G', '`':
		at(n-1, f.y)
	case 'd':
		at(f.x, n-1)
	case 'A':
		at(f.x, f.y-n)
	case 'B':
		at(f.x, f.y+n)
	case 'C':
		at(f.x+n, f.y)
	case 'D':
		at(f.x-n, f.y)
	case 'X':
		f.erase(f.y, f.x, f.x+n)
	case 'K':
		switch arg(0, 0) {
		case 0:
			f.erase(f.y, f.x, f.w)
		case 1:
			f.erase(f.y, 0, f.x+1)
		case 2:
			f.erase(f.y, 0, f.w)
		}
	case 'J':
		from := 0
		if arg(0, 0) == 0 {
			f.erase(f.y, f.x, f.w)
			from = f.y + 1
		}
		for y := from; y < f.h; y++ {
			f.erase(y, 0, f.w)
		}
	case 'b':
		for range n {
			f.print(f.last, 1)
		}
	case 'r':
		f.top, f.bot = n-1, arg(1, f.h)-1
		at(0, 0)
	case 'S':
		f.scroll(f.top, n)
	case 'T':
		f.scroll(f.top, -n)
	case 'M':
		f.scroll(f.y, n)
	case 'L':
		f.scroll(f.y, -n)
	case '@':
		row := f.cells[f.y]
		copy(row[min(f.w, f.x+n):], row[f.x:])
		f.erase(f.y, f.x, f.x+n)
	case 'P':
		row := f.cells[f.y]
		copy(row[f.x:], row[min(f.w, f.x+n):])
		f.erase(f.y, f.w-n, f.w)
	case 't':
		if n == 16 {
			return "\x1b[6;38;18t"
		}
	default:
		f.unknown = append(f.unknown, seq)
	}
	return ""
}

// graphics handles a command of the graphics protocol, without its frame.
func (f *fakeTerm) graphics(cmd string) (reply string) {
	keys, data, _ := strings.Cut(cmd, ";")
	if !f.entered {
		f.t.Errorf("graphics before the alternate screen: %q", keys)
	}
	images := f.images
	if !f.alt {
		images = f.main
	}
	if len(data) > kitty.MaxChunkSize {
		f.t.Errorf("a chunk of %d bytes", len(data))
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		f.t.Errorf("chunk: %v", err)
	}
	var o kitty.Options
	o.UnmarshalText([]byte(keys))
	more := strings.HasSuffix(keys, "m=1")
	switch {
	case f.loading != nil:
		f.loading.data = append(f.loading.data, raw...)
	case strings.Contains(keys, "a=d"):
		delete(images, o.ID)
		return ""
	default:
		f.loading = &sentImage{opts: o, data: raw}
	}
	if more {
		return ""
	}
	im := *f.loading
	f.loading = nil
	if im.opts.Format == kitty.RGB {
		return fmt.Sprintf("\x1b_Gi=%d;%s\x1b\\", im.opts.ID, f.test)
	}
	if im.img, err = png.Decode(bytes.NewReader(im.data)); err != nil {
		f.t.Errorf("image %d: %v", im.opts.ID, err)
	}
	images[im.opts.ID] = im
	f.sent++
	return ""
}

// shown returns the part of an image on the screen, read from the cells as
// a terminal does: the id from the colour, the place from the marks. Every
// cell must continue the one before it.
func (f *fakeTerm) shown() (id, left, top, cols, rows int, err error) {
	left = -1
	var x0, y0 int
	for y, row := range f.cells {
		n := 0
		for x, c := range row {
			rs := []rune(c.Content)
			if len(rs) == 0 || rs[0] != kitty.Placeholder {
				continue
			}
			if len(rs) != 3 || c.Width != 1 || c.Style.Fg == nil {
				return 0, 0, 0, 0, 0, fmt.Errorf("bad cell %q at %d,%d", c.Content, x, y)
			}
			r, g, b, _ := c.Style.Fg.RGBA()
			cid := int(r>>8<<16 | g>>8<<8 | b>>8)
			cr, cc := -1, -1
			for i := range 297 {
				if kitty.Diacritic(i) == rs[1] {
					cr = i
				}
				if kitty.Diacritic(i) == rs[2] {
					cc = i
				}
			}
			if left < 0 {
				id, left, top, x0, y0 = cid, cc, cr, x, y
			}
			if cid != id || cr-top != y-y0 || cc-left != x-x0 {
				return 0, 0, 0, 0, 0, fmt.Errorf("cell %d,%d shows %d,%d of image %d; the first is %d,%d at %d,%d", x, y, cc, cr, cid, left, top, x0, y0)
			}
			n++
			cols, rows = max(cols, n), y-y0+1
		}
	}
	return id, left, top, cols, rows, nil
}

func (f *fakeTerm) text() string {
	var sb strings.Builder
	for _, row := range f.cells {
		for _, c := range row {
			sb.WriteString(c.Content)
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

// until waits until ok holds.
func (f *fakeTerm) until(what string, ok func() bool) {
	f.t.Helper()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		f.mu.Lock()
		done := ok()
		text := f.text()
		f.mu.Unlock()
		if done {
			return
		}
		if time.Now().After(end) {
			f.t.Fatalf("never: %s\n%s", what, text)
		}
	}
}

// runOn runs the real app, with Bubble Tea, on a fake terminal.
func runOn(t *testing.T, w, h int, set func(*fakeTerm), blocks ...halyard.Block) (f *fakeTerm, p *tea.Program, quit func()) {
	t.Helper()
	return runWith(t, w, h, set, imageRenderers(), blocks...)
}

func runWith(t *testing.T, w, h int, set func(*fakeTerm), r *Renderers, blocks ...halyard.Block) (f *fakeTerm, p *tea.Program, quit func()) {
	t.Helper()
	for _, k := range []string{"TMUX", "STY", "ZELLIJ", "SSH_TTY", imagesEnv, reviewEnv} {
		t.Setenv(k, "")
	}
	t.Setenv("TERM", "xterm-ghostty")
	s := &server{pages: map[string]*halyard.Page{"/": testPage("/", "Home", blocks...)}, files: map[string]string{"/a.svg": figure, "/b.svg": figure, "/c.svg": figure}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/"}
	srv := httptest.NewServer(http.HandlerFunc(s.handler))
	t.Cleanup(srv.Close)
	in, answers := io.Pipe()
	f = newFakeTerm(t, w, h, answers)
	if set != nil {
		set(f)
	}
	for k, v := range f.env {
		t.Setenv(k, v)
	}
	var out io.Writer = f
	if f.stdout != nil {
		out = f.stdout
	}
	done := make(chan error, 1)
	programs := make(chan *tea.Program, 1)
	go func() {
		done <- Run(context.Background(), Config{Server: srv.URL, Renderers: r, out: out, Options: []tea.ProgramOption{
			tea.WithInput(in), tea.WithWindowSize(w, h), tea.WithColorProfile(f.profile), tea.WithoutSignals(),
			func(p *tea.Program) {
				if f.stdout != nil {
					tea.WithOutput(f)(p)
				}
				programs <- p
			},
		}})
	}()
	p = <-programs
	// The program is whole once it writes.
	f.until("any output", func() bool { return len(f.raw) > 0 })
	return f, p, func() {
		t.Helper()
		p.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the app does not end")
		}
	}
}

// The app asks the terminal, sends the image once and shows it with
// placeholder cells that stay right when the page scrolls, is cut or is
// covered, and removes the image at the end.
func TestKittyImage(t *testing.T) {
	var blocks []halyard.Block
	for i := range 6 {
		blocks = append(blocks, entry(fmt.Sprint("e", i), fmt.Sprint("Entry ", i)))
	}
	// One image only: the first block.
	f, p, quit := runOn(t, 90, 30, nil, blocks[0])
	var id, cols, rows int
	f.until("an image on the screen", func() bool {
		var err error
		id, _, _, cols, rows, err = f.shown()
		return err == nil && rows > 0 && len(f.images) == 1
	})
	f.mu.Lock()
	im, ok := f.images[id]
	if !ok {
		t.Fatalf("the cells show image %d, sent are %v", id, f.images)
	}
	if o := im.opts; !o.VirtualPlacement || o.Columns != cols || o.Rows != rows || o.Format != kitty.PNG {
		t.Errorf("options %+v for %d by %d cells", o, cols, rows)
	}
	b := im.img.Bounds()
	if b.Dx() > cols*18 || b.Dy() > rows*38 || b.Dx() < cols*18 && b.Dy() < rows*38 {
		t.Errorf("%v pixels for %d by %d cells of 18 by 38", b, cols, rows)
	}
	dark := 0
	for y := range b.Dy() {
		for x := range b.Dx() {
			if r, _, _, _ := im.img.At(x, y).RGBA(); r < 0x4000 {
				dark++
			}
		}
	}
	if dark == 0 {
		t.Error("the image has no text")
	}
	if text := f.text(); strings.Contains(text, "[alt]") || strings.Contains(text, "label 12") || !strings.Contains(text, "Entry 0") {
		t.Errorf("screen:\n%s", text)
	}
	// Frames and images do not mix: between the first and the last chunk is
	// nothing else.
	raw := string(f.raw)
	from := strings.Index(raw, "\x1b_Ga=T,U=1,q=2,f=100")
	to := from + strings.Index(raw[from:], "m=0;")
	if s := regexpChunks(raw[from:to]); s != "" {
		t.Errorf("between the chunks: %q", s)
	}
	t.Logf("image %d: %d by %d cells, %v, %d bytes of PNG", id, cols, rows, b.Size(), len(im.data))
	f.mu.Unlock()

	// A lower screen draws the image again at its size, and is right too.
	f.mu.Lock()
	f.resize(90, 20)
	f.mu.Unlock()
	p.Send(tea.WindowSizeMsg{Width: 90, Height: 20})
	f.until("the image at its new size", func() bool {
		nid, _, _, _, nrows, err := f.shown()
		return err == nil && nid != id && nrows == 10 && f.images[nid].opts.Rows == 10
	})
	// A menu covers the page; the image comes back without being sent.
	sent := f.sent
	p.Send(tea.KeyPressMsg{Code: '?', Text: "?"})
	f.until("the help", func() bool { _, _, _, _, n, err := f.shown(); return err == nil && n == 0 })
	p.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	f.until("the image again", func() bool { _, _, _, _, n, err := f.shown(); return err == nil && n == 10 })
	quit()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sent != sent {
		t.Errorf("sent %d times, want %d", f.sent, sent)
	}
	if len(f.images)+len(f.main) != 0 || f.alt {
		t.Errorf("%d images left, alternate screen %v", len(f.images)+len(f.main), f.alt)
	}
	if len(f.unknown) > 0 {
		t.Errorf("the fake terminal does not know %q", f.unknown)
	}
}

// regexpChunks returns what is in s beside whole graphics commands.
func regexpChunks(s string) string {
	for {
		a, rest, ok := strings.Cut(s, "\x1b_G")
		if a != "" || !ok {
			return a
		}
		if _, s, ok = strings.Cut(rest, "\x1b\\"); !ok {
			return ""
		}
	}
}

// With many images, a step through the page shows parts of the same image,
// cut at the bottom, and sends nothing.
func TestKittyScroll(t *testing.T) {
	f, p, quit := runOn(t, 90, 30, nil, entry("e0", "Entry 0"), entry("e1", "Entry 1"), entry("e2", "Entry 2"))
	defer quit()
	parts := func() (n, cut int) {
		// Split the screen at the label of each entry.
		keep := f.cells
		defer func() { f.cells = keep }()
		start := 0
		for y := 0; y <= len(keep); y++ {
			line := ""
			if y < len(keep) {
				for _, c := range keep[y] {
					line += c.Content
				}
			}
			if y < len(keep) && !strings.Contains(line, "Entry ") {
				continue
			}
			f.cells = keep[start:y]
			id, left, top, cols, rows, err := f.shown()
			if err != nil {
				t.Error(err)
			}
			if rows > 0 {
				n++
				o := f.images[id].opts
				if left != 0 || top != 0 || cols != o.Columns {
					t.Errorf("shows from %d,%d, %d columns of %d", left, top, cols, o.Columns)
				}
				if rows < o.Rows {
					cut++
				}
			}
			start = y
		}
		return n, cut
	}
	f.until("two images, one cut", func() bool { n, cut := parts(); return n == 2 && cut == 1 && len(f.images) > 0 })
	sent := f.sent
	p.Send(tea.KeyPressMsg{Code: 'j', Text: "j"})
	p.Send(tea.KeyPressMsg{Code: 'j', Text: "j"})
	f.until("the third entry", func() bool { n, _ := parts(); return strings.Contains(f.text(), "Entry 2") && n > 0 })
	p.Send(tea.KeyPressMsg{Code: 'k', Text: "k"})
	p.Send(tea.KeyPressMsg{Code: 'k', Text: "k"})
	f.until("the first entry", func() bool { n, _ := parts(); return strings.Contains(f.text(), "Entry 0") && n > 0 })
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sent != sent {
		t.Errorf("a scroll sent %d images", f.sent-sent)
	}
}

// A terminal that refuses placeholders, as Zellij does, that has another
// name or that gives no answer gets block characters and no placeholder.
func TestKittyRefused(t *testing.T) {
	for name, set := range map[string]func(*fakeTerm){
		"refused": func(f *fakeTerm) { f.test = "ENOTSUPPORTED:unicode placeholders are not supported" },
		"other":   func(f *fakeTerm) { f.name = "WezTerm 20240203" },
		"silent":  func(f *fakeTerm) { f.name = "" },
		"colours": func(f *fakeTerm) { f.profile = colorprofile.ANSI256 },
		"tmux":    func(f *fakeTerm) { f.env = map[string]string{"TMUX": "/tmp/x,1,0"} },
		"octants": func(f *fakeTerm) { f.env = map[string]string{imagesEnv: "octants"} },
		"review":  func(f *fakeTerm) { f.env = map[string]string{reviewEnv: t.TempDir()} },
	} {
		t.Run(name, func(t *testing.T) {
			f, _, quit := runOn(t, 90, 30, set, entry("e0", "Entry 0"))
			f.until("a block drawing", func() bool {
				return strings.Contains(f.text(), "label 12") && (name != "refused" || bytes.Contains(f.raw, []byte("\x1b_G")))
			})
			quit()
			f.mu.Lock()
			defer f.mu.Unlock()
			if strings.ContainsRune(string(f.raw), kitty.Placeholder) || f.sent > 0 {
				t.Error("uses placeholders")
			}
			if asked := bytes.Contains(f.raw, []byte("\x1b_G")); name != "colours" && asked != (name == "refused") {
				t.Errorf("sent graphics commands: %v", asked)
			}
		})
	}
}

// HALYARD_IMAGES picks another terminal, or no images.
func TestKittyEnv(t *testing.T) {
	f, _, quit := runOn(t, 90, 30, func(f *fakeTerm) {
		f.name, f.env = "Other 1", map[string]string{imagesEnv: "kitty"}
	}, entry("e0", "Entry 0"))
	f.until("an image", func() bool { _, _, _, _, n, err := f.shown(); return err == nil && n > 0 })
	quit()
	f, _, quit = runOn(t, 90, 30, func(f *fakeTerm) { f.env = map[string]string{imagesEnv: "none"} }, entry("e0", "Entry 0"))
	f.until("the alt text", func() bool { return strings.Contains(f.text(), "[alt]") })
	time.Sleep(200 * time.Millisecond)
	quit()
	if strings.Contains(string(f.raw), "label 12") || bytes.Contains(f.raw, []byte("\x1b_G")) {
		t.Error("draws an image")
	}
}

// A window that changes size all the time gets one new image, not one for
// each size.
func TestKittyResize(t *testing.T) {
	f, p, quit := runOn(t, 90, 40, nil, entry("e0", "Entry 0"))
	defer quit()
	f.until("an image", func() bool { _, _, _, _, n, err := f.shown(); return err == nil && n > 0 })
	before := f.sent
	for h := 39; h >= 20; h-- {
		f.mu.Lock()
		f.resize(90, h)
		f.mu.Unlock()
		p.Send(tea.WindowSizeMsg{Width: 90, Height: h})
		time.Sleep(5 * time.Millisecond)
	}
	f.until("the image at its new size", func() bool { _, _, _, _, n, err := f.shown(); return err == nil && n == 10 })
	f.mu.Lock()
	defer f.mu.Unlock()
	// A slow machine may take a pause for the end of the change.
	if n := f.sent - before; n > 5 {
		t.Errorf("sent %d images for 20 sizes", n)
	}
}

// When the images take too much memory, some become block characters. The
// app does not go on sending them.
func TestKittyBudget(t *testing.T) {
	defer func(n int) { maxKittyMemory = n }(maxKittyMemory)
	maxKittyMemory = 2_500_000 // room for two of the three
	var blocks []halyard.Block
	for _, n := range []string{"a", "b", "c"} {
		blocks = append(blocks, entry(n, n))
	}
	r := NewRenderers()
	Block(r, baseline.TypeEntryV1, baseline.DecodeEntryV1, func(it Item[baseline.EntryV1]) string {
		if lines, ok := it.Images.Draw("/"+it.Block.Label+".svg", it.Width, 3); ok {
			return strings.Join(lines, "\n")
		}
		return "[alt]"
	})
	f, p, quit := runWith(t, 90, 60, nil, r, blocks...)
	// The first block drawings are from before the terminal answered, so
	// wait until nothing was sent for a while.
	last, since := -1, time.Now()
	f.until("two images beside block characters, and rest", func() bool {
		if f.sent != last {
			last, since = f.sent, time.Now()
		}
		text := f.text()
		return len(f.images) == 2 && strings.Count(text, "label 12") == 1 && strings.ContainsRune(text, kitty.Placeholder) &&
			time.Since(since) > 2*time.Second
	})
	sent := last
	if sent > 4 {
		t.Errorf("sent %d images", sent)
	}
	p.Send(tea.KeyPressMsg{Code: 'j', Text: "j"})
	time.Sleep(300 * time.Millisecond)
	quit()
	if f.sent != sent {
		t.Errorf("went on to send %d images", f.sent-sent)
	}
	if len(f.images)+len(f.main) > 0 {
		t.Error("images stay behind")
	}
}

// Old sizes of an image make room for the new one, so it does not become
// block characters after some changes of the window.
func TestKittyBudgetResize(t *testing.T) {
	defer func(n int) { maxKittyMemory = n }(maxKittyMemory)
	maxKittyMemory = 5 << 20 // the image takes 4.6 MB at its largest
	f, p, quit := runOn(t, 90, 40, nil, entry("e0", "Entry 0"))
	defer quit()
	for _, h := range []int{40, 38, 36, 34, 32, 30} {
		f.mu.Lock()
		f.resize(90, h)
		f.mu.Unlock()
		p.Send(tea.WindowSizeMsg{Width: 90, Height: h})
		f.until(fmt.Sprint("an image at height ", h), func() bool {
			_, _, _, _, n, err := f.shown()
			return err == nil && n == h/2 && len(f.images) == 1
		})
	}
}

// The app writes to the output of an option, if there is one. It cannot
// free images there, so it sends none, and it writes nothing to stdout.
func TestKittyOtherOutput(t *testing.T) {
	var stdout bytes.Buffer
	f, _, quit := runOn(t, 90, 30, func(f *fakeTerm) { f.stdout = &stdout }, entry("e0", "Entry 0"))
	f.until("a block drawing", func() bool { return strings.Contains(f.text(), "label 12") })
	time.Sleep(300 * time.Millisecond)
	quit()
	if bytes.Contains(f.raw, []byte("\x1b_G")) {
		t.Error("sends graphics to an output that it cannot clean")
	}
	if stdout.Len() > 0 {
		t.Errorf("writes %q to stdout", stdout.String())
	}
}

func kittyHarness(t *testing.T) *model {
	for _, k := range []string{"TMUX", "STY", "ZELLIJ", imagesEnv} {
		t.Setenv(k, "")
	}
	h := imageHarness(t, imageRenderers(), map[string]string{"/a.svg": figure}, entry("e1", "One"))
	return h.m
}

func altScreen(v ansi.ModeSetting) tea.ModeReportMsg {
	return tea.ModeReportMsg{Mode: ansi.ModeAltScreenSaveCursor, Value: v}
}

// While another program has the terminal, and until the alternate screen is
// on again, no image is written.
func TestKittyWaitsForEditor(t *testing.T) {
	m := kittyHarness(t)
	m.kitty.state = kittyOn
	im := m.r.images
	d := &drawing{of: &imageItem{}, sending: sending{id: 1 << 17, command: "x"}, pass: im.pass}
	if im.enqueue(d) {
		t.Fatal("no room")
	}
	m.leaveTerminal()
	if m.nextCommand() != nil {
		t.Error("writes while the editor has the terminal")
	}
	m.backInTerminal()
	m.screenMode(altScreen(ansi.ModeReset))
	if m.nextCommand() != nil {
		t.Error("writes to the main screen")
	}
	m.screenMode(altScreen(ansi.ModeSet))
	if m.nextCommand() == nil {
		t.Fatal("does not write after the editor")
	}
	// One that was under way when the editor started is written again.
	m.leaveTerminal()
	m.written(&kittyCommand{d: d})
	m.backInTerminal()
	m.screenMode(altScreen(ansi.ModeSet))
	if d.lines != nil || m.nextCommand() == nil {
		t.Error("the image that may have gone to the main screen is not written again")
	}
}

// Images wait in the queue while one is sent. The pages are drawn again for
// that one, which does not mean that the others are not wanted.
func TestKittyQueueSurvivesRedraw(t *testing.T) {
	m := kittyHarness(t)
	m.kitty.state = kittyOn
	im := m.r.images
	it := &imageItem{}
	for i := range 3 {
		d := &drawing{of: it, sending: sending{id: uint32(1<<17 + i), command: "x"}, pass: im.pass}
		it.drawings = append(it.drawings, d)
		im.enqueue(d)
	}
	m.View()
	a, b, c := it.drawings[0], it.drawings[1], it.drawings[2]
	m.Update(nil)
	if !a.written || b.written {
		t.Fatal("does not send one image first")
	}
	m.Update(tea.RawMsg{Msg: &kittyCommand{d: a}})
	if b.dropped || !b.written {
		t.Error("drops an image because of the redraw for another")
	}
	// Now the screen is drawn, and nothing on it asks for c.
	m.View()
	m.Update(tea.RawMsg{Msg: &kittyCommand{d: b}})
	if !c.dropped || c.written {
		t.Error("sends an image that is on no page")
	}
}

// The app does not wait for the alternate screen for ever.
func TestKittyPollEnds(t *testing.T) {
	m := kittyHarness(t)
	m.kitty.state = kittyNaming
	if m.terminalNamed("ghostty 1.4.0") == nil {
		t.Fatal("does not ask")
	}
	n := 0
	for m.screenMode(altScreen(ansi.ModeReset)) != nil {
		if n++; n > altPolls {
			t.Fatal("asks for ever")
		}
		m.pollAgain()
	}
	if m.kitty.state != kittyOff || m.pollAgain() != nil {
		t.Error("goes on")
	}
}

// Text of the server cannot show an image: it would name one by its colour.
func TestServerTextIsNoPlaceholder(t *testing.T) {
	p := string([]rune{kitty.Placeholder, kitty.Diacritic(0), kitty.Diacritic(0)})
	if isClean(p) || strings.ContainsRune(Clean("a"+p), kitty.Placeholder) || strings.ContainsRune(Line("a"+p), kitty.Placeholder) {
		t.Error("Clean keeps a placeholder")
	}
	for _, s := range []string{p, "&#x10EEEE;", "&#1109742;", "`" + p + "`", "```\n" + p + "\n```", "[a](/x&#x10EEEE;)", "# &#x10EEEE;"} {
		if out := RenderMarkdown(s, 60); strings.ContainsRune(out, kitty.Placeholder) {
			t.Errorf("markdown %q gives %q", s, out)
		}
	}
	f, _, quit := runOn(t, 90, 30, func(f *fakeTerm) { f.name = "" }, entry("e0", "Label "+p))
	f.until("the label", func() bool { return strings.Contains(f.text(), "Label") })
	quit()
	if strings.ContainsRune(string(f.raw), kitty.Placeholder) {
		t.Error("a label shows a placeholder")
	}
}

// Whenever the app ends, no image stays behind on either screen.
func TestKittyEndsEarly(t *testing.T) {
	sent := 0
	for i := range 20 {
		f, _, quit := runOn(t, 90, 30, nil, entry("e0", "Entry 0"))
		if i%2 == 1 {
			// From the test image on, so some end just as an image is sent.
			f.until("graphics", func() bool { return f.sent > 0 || i < 19 && bytes.Contains(f.raw, []byte("\x1b_G")) })
		}
		time.Sleep(time.Duration(i*8) * time.Millisecond)
		quit()
		time.Sleep(20 * time.Millisecond)
		f.mu.Lock()
		if n, m := len(f.images), len(f.main); n+m > 0 {
			t.Errorf("run %d: %d images on the alternate screen, %d on the main one", i, n, m)
		}
		sent += f.sent
		f.mu.Unlock()
	}
	if sent == 0 {
		t.Error("no run sent an image")
	}
}

// Every placeholder cell is one cell of width 1, with both ways to measure
// text that Bubble Tea uses.
func TestPlaceholderWidth(t *testing.T) {
	for _, m := range []ansi.Method{ansi.WcWidth, ansi.GraphemeWidth} {
		for y, l := range placeholders(0xfedcba, 297, 297) {
			cells := uv.NewStyledString(l).Lines(m)[0]
			if len(cells) != 297 || lipgloss.Width(l) != 297 {
				t.Fatalf("row %d: %d cells, width %d", y, len(cells), lipgloss.Width(l))
			}
			for x, c := range cells {
				if want := string([]rune{kitty.Placeholder, kitty.Diacritic(y), kitty.Diacritic(x)}); c.Content != want || c.Width != 1 {
					t.Fatalf("cell %d,%d is %q of width %d", x, y, c.Content, c.Width)
				}
			}
		}
	}
}

// A menu over an image leaves no placeholder behind: without its colour it
// would name another image.
func TestOverlayHidesImage(t *testing.T) {
	bg := "ab " + placeholders(0xfedcba, 10, 1)[0] + " cd\n" + placeholders(0xfedcba, 10, 2)[1]
	out := overlay(bg, "box", 20, 4, 0, 6)
	if strings.ContainsRune(out, kitty.Placeholder) || ansi.Strip(strings.Split(out, "\n")[0]) != "ab    box     cd    " {
		t.Errorf("%q", out)
	}
}
