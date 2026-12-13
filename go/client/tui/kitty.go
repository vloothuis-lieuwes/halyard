package tui

import (
	"encoding/base64"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/vloothuis-lieuwes/halyard/go/client/tui/internal/picture"
)

// Images with the graphics protocol of kitty (DESIGN.md 4.1.3). An image is
// sent once, with a virtual placement. The cells that show it are text: a
// placeholder character with its row and column in the image as combining
// characters, and the image id as its colour.
//
// The model owns all that goes to the terminal: one command at a time, from
// a queue, and none while another program has the terminal.

const (
	// maxKittyCells bounds the text of an image to what a row may hold, and
	// maxKittySide is the number of marks for a row or a column.
	maxKittyCells = 5000
	maxKittySide  = 297
	// maxKittySend is the most base64 of one image.
	maxKittySend = 1 << 20
	// The app asks at most altPolls times whether the alternate screen is on.
	altPolls = 100
	altPoll  = 20 * time.Millisecond
)

// maxKittyMemory is the most bytes that the images take in the terminal, at
// 4 a pixel. A variable so tests can lower it.
var maxKittyMemory = 128 << 20

// graphics is what [Images] knows about a terminal that shows images. The
// mutex of Images guards it.
type graphics struct {
	shows bool // the terminal shows images
	deep  bool // it has 24-bit colour, which holds the id of an image
	// cellW and cellH are the pixels of a cell.
	cellW, cellH int
	lastID       uint32
	live         map[uint32]bool // the ids that may be in the terminal
	memory       int             // bytes of the images sent or queued
	dropped      []*drawing      // to free when no page holds them
	queue        []*kittyCommand
	// emptied and full are set when the images passed maxKittyMemory once
	// and twice since the last navigation. While full, other images are
	// drawn with block characters.
	emptied, full bool
}

// sending is what a drawing has for a terminal that shows it.
type sending struct {
	id      uint32
	command string   // sends the image
	cells   []string // show it
	memory  int
	queued  bool // it counts in graphics.memory
	written bool
	dropped bool
}

// kittyCommand sends an image, or frees it. As the value of a [tea.RawMsg]
// it is written with its String method.
type kittyCommand struct {
	d    *drawing
	free bool
}

func (c *kittyCommand) String() string {
	if c.free {
		return freeImage(c.d.id)
	}
	return c.d.command
}

func freeImage(id uint32) string {
	return ansi.KittyGraphics(nil, "a=d", "d=I", "q=2", fmt.Sprint("i=", id))
}

// sizeOf is the size to draw pic at.
func (im *Images) sizeOf(pic *picture.Picture, width, rows int) drawSize {
	if !im.shows || !im.deep {
		return blockSize(pic, width, rows)
	}
	cell := float64(im.cellH) / float64(im.cellW)
	width, rows = min(width, maxKittySide), min(rows, maxKittySide)
	w, h := pic.Fit(width, rows, cell)
	if w*h > maxKittyCells {
		less := math.Sqrt(float64(maxKittyCells) / float64(w*h))
		w, h = pic.Fit(max(1, int(float64(w)*less)), max(1, int(float64(h)*less)), cell)
	}
	return drawSize{w, h, im.cellW, im.cellH}
}

// place draws d for the terminal.
func (d *drawing) place() error {
	s := d.size
	file, px, err := d.of.pic.Raster(s.cols*s.cellW, s.rows*s.cellH, maxKittySend/4*3)
	if err != nil {
		return err
	}
	data := base64.StdEncoding.AppendEncode(nil, file)
	// Only the PNG made here and numbers are in the command. q=2: the
	// terminal gives no answer, which could be read as keys.
	opts := []string{"a=T", "U=1", "q=2", "f=100", fmt.Sprint("i=", d.id), fmt.Sprint("c=", s.cols), fmt.Sprint("r=", s.rows)}
	var sb strings.Builder
	for len(data) > 0 {
		n := min(len(data), kitty.MaxChunkSize)
		more := "m=0"
		if n < len(data) {
			more = "m=1"
		}
		sb.WriteString(ansi.KittyGraphics(data[:n], append(opts, more)...))
		data, opts = data[n:], []string{"q=2"}
	}
	d.command, d.cells, d.memory = sb.String(), placeholders(d.id, s.cols, s.rows), px.X*px.Y*4
	return nil
}

// placeholders are the lines that show image id. Every cell has its row and
// column, so any part of a line shows the right part of the image.
func placeholders(id uint32, cols, rows int) []string {
	lines := make([]string, rows)
	for y := range lines {
		var sb strings.Builder
		fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%dm", id>>16&0xff, id>>8&0xff, id&0xff)
		for x := range cols {
			sb.WriteRune(kitty.Placeholder)
			sb.WriteRune(kitty.Diacritic(y))
			sb.WriteRune(kitty.Diacritic(x))
		}
		lines[y] = sb.String() + "\x1b[m"
	}
	return lines
}

// hidePlaceholders replaces the placeholder cells of plain text s by blanks.
func hidePlaceholders(s string) string {
	if !strings.ContainsRune(s, kitty.Placeholder) {
		return s
	}
	var sb strings.Builder
	marks := 0
	for _, r := range s {
		switch {
		case r == kitty.Placeholder:
			sb.WriteByte(' ')
			marks = 2
		case marks > 0:
			marks--
		default:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

// drop says that d is no longer in the cache. Pages may still hold its
// cells, so a sent image is freed by the next sweep.
func (im *Images) drop(d *drawing) {
	if d.dropped {
		return
	}
	d.dropped = true
	if d.queued {
		im.graphics.dropped = append(im.graphics.dropped, d)
	}
}

// sweep queues the commands that free the dropped images: all of them, or
// only those that were on no page when the screen was last drawn.
func (im *Images) sweep(all bool) {
	var keep []*drawing
	for _, d := range im.graphics.dropped {
		if !all && d.pass >= im.viewed {
			keep = append(keep, d)
			continue
		}
		im.memory -= d.memory
		if i := slices.IndexFunc(im.queue, func(c *kittyCommand) bool { return c.d == d }); i >= 0 && !d.written {
			im.queue = slices.Delete(im.queue, i, i+1)
			delete(im.live, d.id)
			continue
		}
		im.queue = append(im.queue, &kittyCommand{d: d, free: true})
	}
	im.graphics.dropped = keep
}

// enqueue queues the command that sends d. When the images then take too
// much memory, it drops them all, once; after that d is drawn with block
// characters. It reports whether the pages must be drawn again.
func (im *Images) enqueue(d *drawing) (redraw bool) {
	im.mu.Lock()
	defer im.mu.Unlock()
	if !im.wanted(d) {
		return false
	}
	if im.memory+d.memory > maxKittyMemory {
		// Old sizes of the images make room first.
		im.dropQueued(func(o *drawing) bool { return o.pass < im.viewed })
		im.sweep(false)
	}
	if im.memory+d.memory > maxKittyMemory {
		if im.full = im.emptied; !im.full {
			im.emptied = true
			im.dropQueued(func(*drawing) bool { return true })
		}
		im.forgetDrawing(d)
		return true
	}
	d.queued = true
	im.memory += d.memory
	im.live[d.id] = true
	im.queue = append(im.queue, &kittyCommand{d: d})
	return false
}

// dropQueued drops the drawings that count in memory and for which f holds.
func (im *Images) dropQueued(f func(*drawing) bool) {
	for _, it := range im.items {
		it.drawings = slices.DeleteFunc(it.drawings, func(o *drawing) bool {
			if !o.queued || !f(o) {
				return false
			}
			im.drop(o)
			return true
		})
	}
}

// navigated says that the user went to another page. It reports whether
// images that were drawn with block characters may now be sent.
func (im *Images) navigated() bool {
	if im == nil {
		return false
	}
	im.mu.Lock()
	defer im.mu.Unlock()
	was := im.full
	im.emptied, im.full, im.crowded = false, false, false
	return was
}

// setDepth says whether the terminal has 24-bit colour. It reports whether
// drawings may change.
func (im *Images) setDepth(deep bool) bool {
	if im == nil {
		return false
	}
	im.mu.Lock()
	defer im.mu.Unlock()
	was := im.deep
	im.deep = deep
	return was != deep && im.shows && len(im.items) > 0
}

// freeAll removes the images from the terminal after the app has ended.
// They belong to the alternate screen, which Bubble Tea has left by then. A
// command that waited when the app ended was written to the main screen.
func (im *Images) freeAll(w io.Writer) {
	if im == nil {
		return
	}
	im.mu.Lock()
	defer im.mu.Unlock()
	if len(im.live) == 0 {
		return
	}
	var sb strings.Builder
	for id := range im.live {
		sb.WriteString(freeImage(id))
	}
	free := sb.String()
	io.WriteString(w, free+ansi.SetModeAltScreenSaveCursor+free+ansi.ResetModeAltScreenSaveCursor)
}

// kittyState is how far the app is with a terminal that may show images.
type kittyState int

const (
	kittyOff     kittyState = iota // never ask
	kittyNaming                    // asked for its name
	kittyWaiting                   // known to show images; waits for the alternate screen
	kittyTesting                   // sent a test image
	kittyOn
)

// kittyModel is the part of the model for such a terminal.
type kittyModel struct {
	state kittyState
	never bool   // the app does not know where its output goes
	any   bool   // whatever name the terminal has
	test  uint32 // the id of the test image
	// away is set while another program may have the terminal, until the
	// alternate screen is on again. polling is set while the app asks for
	// that, polls times so far.
	away, polling bool
	polls         int
	busy          bool        // a command is on its way
	pages         []*pageView // what is on the screen
}

// placedMsg is an image that is ready to be sent.
type placedMsg struct{ d *drawing }

// altPollMsg asks again whether the alternate screen is on.
type altPollMsg struct{}

// asked writes a request to the terminal. Bubble Tea keeps no track of raw
// requests, but it reads the answers to its own before it gives the
// terminal back, and a terminal answers in order.
func asked(request string) tea.Cmd {
	return tea.Sequence(tea.Raw(request), tea.RequestTerminalVersion)
}

// askTerminal asks the terminal for its name, or a known one for the size of
// its cells. tmux, screen and Zellij do not pass placeholders on, and a
// review capture must be readable elsewhere, so these keep block characters.
func (m *model) askTerminal(getenv func(string) string) tea.Cmd {
	k := &m.kitty
	for _, v := range []string{"TMUX", "STY", "ZELLIJ"} {
		if getenv(v) != "" {
			return nil
		}
	}
	if m.r.images == nil || m.reviewDir != "" || k.never {
		return nil
	}
	switch getenv(imagesEnv) {
	case "octants", "sextants", "quadrants":
		return nil
	case "kitty":
		k.any = true
	}
	switch k.state {
	case kittyOff, kittyNaming:
		k.state = kittyNaming
		return tea.RequestTerminalVersion
	case kittyOn:
		if !k.away {
			return asked(ansi.WindowOp(16))
		}
	}
	return nil
}

// terminalNamed handles the name of the terminal. A general question for the
// graphics protocol is not enough: some terminals agree and ignore the
// placeholders.
func (m *model) terminalNamed(name string) tea.Cmd {
	k := &m.kitty
	if k.state != kittyNaming {
		return nil
	}
	if !k.any && !strings.HasPrefix(name, "ghostty ") && !strings.HasPrefix(name, "kitty(") {
		k.state = kittyOff
		return nil
	}
	k.state = kittyWaiting
	return m.pollAlt()
}

// pollAlt waits for the alternate screen. Each screen has its own images,
// and Bubble Tea writes a raw command before the frame that enters the
// alternate screen.
func (m *model) pollAlt() tea.Cmd {
	m.kitty.polling, m.kitty.polls = true, 1
	return asked(ansi.RequestModeAltScreenSaveCursor)
}

// screenMode handles the answer whether the alternate screen is on.
func (m *model) screenMode(msg tea.ModeReportMsg) tea.Cmd {
	k := &m.kitty
	if msg.Mode != ansi.ModeAltScreenSaveCursor || !k.polling {
		return nil
	}
	if !msg.Value.IsSet() {
		if k.polls >= altPolls || !msg.Value.IsReset() {
			k.polling, k.state = false, kittyOff
			m.setShows(false)
			return nil
		}
		return tea.Tick(altPoll, func(time.Time) tea.Msg { return altPollMsg{} })
	}
	k.polling, k.away = false, false
	if k.state != kittyWaiting {
		return nil
	}
	k.state = kittyTesting
	// 24 bits, so that the colour holds it, and above the 256 colours of a
	// palette.
	k.test = 1<<16 + rand.Uint32N(1<<23)
	return asked(ansi.WindowOp(16) +
		ansi.KittyGraphics([]byte("AAAA"), "a=T", "U=1", "c=1", "r=1", "f=24", "s=1", "v=1", "i="+strconv.Itoa(int(k.test))) +
		freeImage(k.test))
}

func (m *model) pollAgain() tea.Cmd {
	if !m.kitty.polling {
		return nil
	}
	m.kitty.polls++
	return asked(ansi.RequestModeAltScreenSaveCursor)
}

// kittyAnswer handles the answer to the test image.
func (m *model) kittyAnswer(ev uv.KittyGraphicsEvent) {
	k := &m.kitty
	if k.state != kittyTesting || ev.Options.ID != int(k.test) {
		return
	}
	if string(ev.Payload) != "OK" {
		k.state = kittyOff
		return
	}
	k.state = kittyOn
	im := m.r.images
	im.mu.Lock()
	im.lastID = max(im.lastID, k.test)
	im.mu.Unlock()
	m.setShows(true)
}

// setShows says whether the terminal shows images.
func (m *model) setShows(on bool) {
	im := m.r.images
	im.mu.Lock()
	was := im.shows
	im.shows = on
	if im.cellW == 0 {
		im.cellW, im.cellH = 10, 20
	}
	im.mu.Unlock()
	if was != on {
		m.redrawImages()
	}
}

// cellSized handles the size of a cell in pixels.
func (m *model) cellSized(c uv.CellSizeEvent) {
	im := m.r.images
	if im == nil || c.Width < 4 || c.Width > 100 || c.Height < 4 || c.Height > 200 {
		return
	}
	im.mu.Lock()
	changed := im.cellW != c.Width || im.cellH != c.Height
	im.cellW, im.cellH = c.Width, c.Height
	shows := im.shows
	im.mu.Unlock()
	if changed && shows {
		m.redrawImages()
	}
}

// leaveTerminal says that another program gets the terminal: no command is
// written until the alternate screen is on again.
func (m *model) leaveTerminal() { m.kitty.away, m.kitty.polling = true, false }

// backInTerminal says that the other program has ended.
func (m *model) backInTerminal() tea.Cmd {
	k := &m.kitty
	switch k.state {
	case kittyOff:
		k.away = false
		return nil
	case kittyTesting:
		k.state = kittyWaiting // its answer may be lost
	case kittyNaming:
		k.away = false
		return tea.RequestTerminalVersion
	}
	return m.pollAlt()
}

// written handles a command that Bubble Tea has put before the next frame.
func (m *model) written(c *kittyCommand) {
	k, im := &m.kitty, m.r.images
	k.busy = false
	im.mu.Lock()
	if k.away {
		// It may have gone to the main screen: write it again later.
		im.queue = slices.Insert(im.queue, 0, c)
		im.mu.Unlock()
		return
	}
	if c.free {
		delete(im.live, c.d.id)
		im.mu.Unlock()
		return
	}
	c.d.command = ""
	if !c.d.dropped {
		c.d.lines = c.d.cells
	}
	im.mu.Unlock()
	m.redrawImages()
}

// nextCommand writes the next command of the queue, when the last one has
// been written.
func (m *model) nextCommand() tea.Cmd {
	k, im := &m.kitty, m.r.images
	if im == nil || k.busy || k.away {
		return nil
	}
	im.mu.Lock()
	defer im.mu.Unlock()
	for len(im.queue) > 0 {
		c := im.queue[0]
		im.queue = im.queue[1:]
		if !c.free {
			if !c.d.written && !im.wanted(c.d) {
				// No page holds its cells, so it needs no sweep.
				im.graphics.dropped = slices.DeleteFunc(im.graphics.dropped, func(d *drawing) bool { return d == c.d })
				im.memory -= c.d.memory
				delete(im.live, c.d.id)
				continue
			}
			c.d.written = true
		}
		k.busy = true
		return tea.Raw(c)
	}
	return nil
}

// afterUpdate follows what a message changed for the images.
func (m *model) afterUpdate() tea.Cmd {
	pages := []*pageView{m.top()}
	for _, rg := range m.regions {
		pages = append(pages, rg.pv)
	}
	if !slices.Equal(pages, m.kitty.pages) {
		m.kitty.pages = pages
		if m.r.images.navigated() {
			m.redrawImages()
		}
	}
	return m.nextCommand()
}
