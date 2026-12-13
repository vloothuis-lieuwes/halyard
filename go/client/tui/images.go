package tui

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/vloothuis-lieuwes/halyard/go/client/tui/internal/picture"
)

// Limits on images. Variables so tests can lower them.
var (
	maxImageBytes = picture.MaxBytes
	imageTimeout  = 10 * time.Second
	// imageRetry is how long a failed image is not asked for again.
	imageRetry = 30 * time.Second
	// imageSettle is how long a new size of the window must last before
	// images are drawn for it.
	imageSettle = 100 * time.Millisecond
)

const (
	maxImages       = 32 // in the cache
	maxImageFetches = 4  // at a time
	maxDrawings     = 3  // sizes kept of one image
	// An image gets at least this room; with less its alt text shows.
	minImageRows, minImageCols = 6, 8
	// imageInUse is how long after its last use an image is not dropped for
	// another, so a page with more images than the cache holds does not
	// fetch them in turns for ever.
	imageInUse = 5 * time.Second
)

// Images draws images of the server as text for block views, see
// [Item.Images]. All its methods work on nil, which draws nothing.
//
// A drawing is ordinary styled text, so it scrolls, is cut and goes away as
// other text does. It is of block characters, with the labels of an SVG as
// real characters, or of cells in which the terminal shows an image it was
// sent (kitty.go).
type Images struct {
	fetch func(path string) ([]byte, error)
	// changed is called, from any goroutine, when a drawing is ready.
	changed func()
	blocks  picture.Blocks
	// placed is called, from any goroutine, with an image for the terminal.
	placed func(*drawing)

	mu    sync.Mutex
	on    bool
	rows  int // the most rows of the images of one text
	items map[string]*imageItem
	// pass counts the times that every page was drawn again. A drawing that
	// no view asked for in this pass is on no page.
	pass int
	// viewed is the last pass in which the screen was drawn. Until the
	// screen is drawn in a new pass, the one before it tells what is wanted.
	viewed int
	// settled is when the window has its size long enough.
	settled time.Time
	// crowded is set when a view got no drawing of its size because the
	// other sizes of the image are in use.
	crowded bool
	graphics

	fetches chan struct{}
	draws   chan struct{}
}

// imageItem is an image in the cache.
type imageItem struct {
	pic      *picture.Picture // nil while it loads or when it failed
	failed   time.Time
	used     time.Time
	drawings []*drawing // newest last
}

// drawing is an image drawn at one size. lines is nil until it is ready,
// and stays nil when it failed.
type drawing struct {
	of    *imageItem
	size  drawSize
	pass  int // the last one in which a view asked for it
	lines []string
	sending
}

// drawSize is a size in cells. cellW and cellH are the pixels of a cell for
// an image that the terminal shows, and 0 for block characters.
type drawSize struct{ cols, rows, cellW, cellH int }

func newImages(fetch func(string) ([]byte, error), changed func()) *Images {
	return &Images{fetch: fetch, changed: changed, items: map[string]*imageItem{}, graphics: graphics{live: map[uint32]bool{}},
		fetches: make(chan struct{}, maxImageFetches), draws: make(chan struct{}, 1)}
}

// setScreen says whether the terminal draws colour and how high it is. It
// reports whether drawings may change.
func (im *Images) setScreen(on bool, height int) bool {
	if im == nil {
		return false
	}
	im.mu.Lock()
	defer im.mu.Unlock()
	rows := height / 2
	if im.on == on && im.rows == rows {
		return false
	}
	im.on, im.rows = on, rows
	return len(im.items) > 0
}

// forget empties the cache, so images are fetched again. It reports
// whether there were any.
func (im *Images) forget() bool {
	if im == nil {
		return false
	}
	im.mu.Lock()
	defer im.mu.Unlock()
	had := len(im.items) > 0
	for p := range im.items {
		im.forgetItem(p)
	}
	return had
}

func (im *Images) forgetItem(path string) {
	for _, d := range im.items[path].drawings {
		im.drop(d)
	}
	delete(im.items, path)
}

// resized says that the size of the window changes. It reports whether
// drawings may change.
func (im *Images) resized() bool {
	if im == nil {
		return false
	}
	im.mu.Lock()
	defer im.mu.Unlock()
	im.settled, im.crowded = time.Now().Add(imageSettle), false
	return len(im.items) > 0
}

// nextPass says that every page is drawn again.
func (im *Images) nextPass() {
	if im == nil {
		return
	}
	im.mu.Lock()
	defer im.mu.Unlock()
	im.pass++
	im.sweep(true)
}

// seen says that the screen was drawn.
func (im *Images) seen() {
	if im == nil {
		return
	}
	im.mu.Lock()
	defer im.mu.Unlock()
	im.viewed = im.pass
}

// Draw returns the image at path, a path under the server base, as lines of
// at most width cells. share is the number of images in the same text: they
// share half the height of the screen, so the text stays in view.
//
// It returns at once. ok is false while the image loads, when it failed,
// when the terminal has no colour and when there is no room; the view then
// shows the alt text. The app draws the page again when the image is
// ready.
func (im *Images) Draw(path string, width, share int) (lines []string, ok bool) {
	if im == nil {
		return nil, false
	}
	im.mu.Lock()
	defer im.mu.Unlock()
	rows := im.rows / max(1, share)
	if !im.on || rows < minImageRows || width < minImageCols {
		return nil, false
	}
	now := time.Now()
	it := im.items[path]
	if it != nil && it.pic == nil && !it.failed.IsZero() && now.Sub(it.failed) >= imageRetry {
		im.forgetItem(path)
		it = nil
	}
	if it == nil {
		if !im.makeRoom(now) {
			return nil, false
		}
		it = &imageItem{used: now}
		im.items[path] = it
		go im.load(path, it)
		return nil, false
	}
	it.used = now
	if it.pic == nil {
		return nil, false
	}
	size := im.sizeOf(it.pic, width, rows)
	if size.cellW > 0 && im.full && it.drawn(size) == nil {
		size = blockSize(it.pic, width, rows)
	}
	if d := it.drawn(size); d != nil {
		d.pass = im.pass
		if d.lines != nil {
			return d.lines, true
		}
		return im.fitting(it, width, rows)
	}
	if len(it.drawings) >= maxDrawings {
		i := slices.IndexFunc(it.drawings, func(d *drawing) bool { return d.pass < im.pass })
		if i < 0 {
			// All may be on a page. Drawing every page again shows which are,
			// once: more than fit may be.
			if !im.crowded {
				im.crowded = true
				go im.changed()
			}
			return im.fitting(it, width, rows)
		}
		im.drop(it.drawings[i])
		it.drawings = slices.Delete(it.drawings, i, i+1)
		im.crowded = false
	}
	d := &drawing{of: it, size: size, pass: im.pass}
	it.drawings = append(it.drawings, d)
	go im.draw(d)
	return im.fitting(it, width, rows)
}

func blockSize(pic *picture.Picture, width, rows int) drawSize {
	cols, rows := pic.Fit(width, rows, 2)
	return drawSize{cols: cols, rows: rows}
}

// drawn is the drawing of a size, ready or not, or nil.
func (it *imageItem) drawn(size drawSize) *drawing {
	for _, d := range it.drawings {
		if d.size == size {
			return d
		}
	}
	return nil
}

// fitting returns the newest ready drawing that fits, to show while one of
// the right size is made.
func (im *Images) fitting(it *imageItem, width, rows int) ([]string, bool) {
	for _, d := range slices.Backward(it.drawings) {
		if d.lines != nil && d.size.cols <= width && d.size.rows <= rows {
			d.pass = im.pass
			return d.lines, true
		}
	}
	return nil, false
}

// wanted reports whether a view still asks for d, which is not ready. One
// that no view asks for is forgotten, so it is made again when one does.
func (im *Images) wanted(d *drawing) bool {
	if d.dropped {
		return false
	}
	if d.pass >= im.viewed {
		return true
	}
	im.forgetDrawing(d)
	return false
}

func (im *Images) forgetDrawing(d *drawing) {
	im.drop(d)
	d.of.drawings = slices.DeleteFunc(d.of.drawings, func(o *drawing) bool { return o == d })
}

// makeRoom drops the image used longest ago when the cache is full. It
// reports whether there is room.
func (im *Images) makeRoom(now time.Time) bool {
	if len(im.items) < maxImages {
		return true
	}
	oldest := ""
	for p, it := range im.items {
		if oldest == "" || it.used.Before(im.items[oldest].used) {
			oldest = p
		}
	}
	if now.Sub(im.items[oldest].used) < imageInUse {
		return false
	}
	im.forgetItem(oldest)
	return true
}

func (im *Images) load(path string, it *imageItem) {
	im.fetches <- struct{}{}
	defer func() { <-im.fetches }()
	im.mu.Lock()
	wanted := im.items[path] == it
	im.mu.Unlock()
	if !wanted {
		return // dropped while it waited
	}
	var pic *picture.Picture
	data, err := im.fetch(path)
	if err == nil {
		pic, err = picture.Decode(data)
	}
	im.mu.Lock()
	if it.pic = pic; err != nil {
		it.failed = time.Now()
	}
	im.mu.Unlock()
	if err == nil {
		im.changed()
	}
}

func (im *Images) draw(d *drawing) {
	for {
		im.mu.Lock()
		wait := time.Until(im.settled)
		im.mu.Unlock()
		if wait <= 0 {
			break
		}
		time.Sleep(wait)
	}
	im.draws <- struct{}{}
	defer func() { <-im.draws }()
	im.mu.Lock()
	wanted := im.wanted(d)
	if wanted && d.size.cellW > 0 {
		im.lastID++
		d.id = im.lastID
	}
	im.mu.Unlock()
	if !wanted {
		return
	}
	if d.size.cellW > 0 && d.place() == nil {
		im.placed(d)
		return
	}
	// Block characters also show an image that the terminal cannot.
	lines, err := d.of.pic.Draw(d.size.cols, d.size.rows, im.blocks)
	if err != nil {
		return // the alt text stays
	}
	im.mu.Lock()
	d.lines = lines
	im.mu.Unlock()
	im.changed()
}

// image fetches the image at path with the user's credentials. The path
// follows the rules of a download (see at). Redirects to another origin are
// refused here, whatever client the app was given.
func (t *transfer) image(ctx context.Context, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, imageTimeout)
	defer cancel()
	req, err := t.request(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "image/svg+xml, image/png, image/jpeg, image/gif")
	hc := *t.hc
	hc.CheckRedirect = sameOriginRedirect
	res, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("tui: image not found")
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, int64(maxImageBytes)+1))
	if err == nil && len(b) > maxImageBytes {
		err = errTooLarge
	}
	return b, err
}

// imagesMsg says that an image is ready to be drawn.
type imagesMsg struct{}

// useImages lets block views draw images of the server.
func (m *model) useImages() {
	m.r.images = newImages(
		func(path string) ([]byte, error) { return m.xfer.image(m.ctx, path) },
		func() {
			if m.imagesReady.CompareAndSwap(false, true) {
				m.send(imagesMsg{})
			}
		})
	m.r.images.blocks = imageBlocks(os.Getenv)
	m.r.images.placed = func(d *drawing) { m.send(placedMsg{d}) }
}

// syncImages tells the images about the screen, and draws again what they
// may change.
func (m *model) syncImages() {
	if m.r.images.setScreen(m.hasProfile && !m.noColor, m.height) {
		m.redrawImages()
	}
}

// redrawImages draws every open page again, and frees the images that were
// dropped: no row holds their cells any more. A lens keeps rows it drew, so
// it gets its page again, as after an update.
func (m *model) redrawImages() {
	m.r.images.nextPass()
	m.redrawAll()
	pvs := m.stack
	for _, rg := range m.regions {
		if rg.pv != nil {
			pvs = append(pvs[:len(pvs):len(pvs)], rg.pv)
		}
	}
	for _, pv := range pvs {
		if pv.lens != nil && pv.page != nil {
			m.setLens(pv)
		}
	}
}
