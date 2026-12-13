package tui

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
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
// A drawing is ordinary styled text of block characters, with the labels
// of an SVG as real characters. So it scrolls, is cut and goes away as
// other text does. A graphics protocol such as sixel gives a sharper
// image, but the renderer of Bubble Tea does not keep one in step with the
// cells around it.
type Images struct {
	fetch func(path string) ([]byte, error)
	// changed is called, from any goroutine, when a drawing is ready.
	changed func()
	blocks  picture.Blocks

	mu    sync.Mutex
	on    bool
	rows  int // the most rows of the images of one text
	items map[string]*imageItem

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
	cols, rows int
	lines      []string
}

func newImages(fetch func(string) ([]byte, error), changed func()) *Images {
	return &Images{fetch: fetch, changed: changed, items: map[string]*imageItem{},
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
	clear(im.items)
	return had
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
		delete(im.items, path)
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
	cols, rows := it.pic.Fit(width, rows)
	for _, d := range it.drawings {
		if d.cols == cols && d.rows == rows {
			if d.lines != nil {
				return d.lines, true
			}
			return it.fitting(width, rows)
		}
	}
	d := &drawing{cols: cols, rows: rows}
	if it.drawings = append(it.drawings, d); len(it.drawings) > maxDrawings {
		it.drawings = it.drawings[1:]
	}
	go im.draw(it, d)
	return it.fitting(width, rows)
}

// fitting returns the newest ready drawing that fits, to show while one of
// the right size is made after a resize.
func (it *imageItem) fitting(width, rows int) ([]string, bool) {
	for i := len(it.drawings) - 1; i >= 0; i-- {
		if d := it.drawings[i]; d.lines != nil && d.cols <= width && d.rows <= rows {
			return d.lines, true
		}
	}
	return nil, false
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
	delete(im.items, oldest)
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

func (im *Images) draw(it *imageItem, d *drawing) {
	im.draws <- struct{}{}
	defer func() { <-im.draws }()
	lines, err := it.pic.Draw(d.cols, d.rows, im.blocks)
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
}

// syncImages tells the images about the screen, and draws again what they
// may change.
func (m *model) syncImages() {
	if m.r.images.setScreen(m.hasProfile && !m.noColor, m.height) {
		m.redrawImages()
	}
}

// redrawImages draws every open page again. A lens keeps rows it drew, so
// it gets its page again, as after an update.
func (m *model) redrawImages() {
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
