package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

const figure = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 200">
	<rect width="400" height="200" fill="#fff"/><text x="200" y="100" text-anchor="middle">label 12</text></svg>`

// imageStore is an Images with a fetch of the test and a channel that gets
// a value for each drawing that is ready.
func imageStore(fetch func(string) ([]byte, error)) (*Images, chan struct{}) {
	ready := make(chan struct{}, 1000)
	im := newImages(fetch, func() { ready <- struct{}{} })
	im.setScreen(true, 50)
	return im, ready
}

// readyImage calls Draw until the image is ready.
func readyImage(t *testing.T, im *Images, ready chan struct{}, path string, width, share int) []string {
	t.Helper()
	for {
		if lines, ok := im.Draw(path, width, share); ok {
			return lines
		}
		select {
		case <-ready:
		case <-time.After(30 * time.Second):
			t.Fatal("never ready")
		}
	}
}

func TestImagesLimits(t *testing.T) {
	im, ready := imageStore(func(string) ([]byte, error) { return []byte(figure), nil })
	if got := readyImage(t, im, ready, "/a", 200, 1); len(got) != 25 {
		t.Errorf("%d rows, want half the screen", len(got))
	}
	if got := readyImage(t, im, ready, "/b", 200, 3); len(got) != 8 {
		t.Errorf("%d rows, want a third of half the screen", len(got))
	}
	if got := readyImage(t, im, ready, "/c", 20, 1); len(got) != 5 {
		t.Errorf("%d rows at 20 columns, want 5", len(got))
	}
	for _, c := range [][2]int{{200, 5}, {7, 1}} {
		if _, ok := im.Draw("/a", c[0], c[1]); ok {
			t.Errorf("drawn at width %d, share %d", c[0], c[1])
		}
	}
	for range 10 * maxDrawings {
		readyImage(t, im, ready, "/a", 20+len(ready)%10, 1)
	}
	im.mu.Lock()
	defer im.mu.Unlock()
	if n := len(im.items["/a"].drawings); n > maxDrawings {
		t.Errorf("keeps %d drawings", n)
	}
}

// Without colour, on a nil Images and after NoImages nothing is fetched.
func TestImagesOff(t *testing.T) {
	im, _ := imageStore(func(string) ([]byte, error) { t.Error("fetched"); return nil, nil })
	im.setScreen(false, 50)
	for _, im := range []*Images{nil, im} {
		if _, ok := im.Draw("/a", 80, 1); ok {
			t.Error("drawn")
		}
	}
	(*Images)(nil).forget()
	(*Images)(nil).setScreen(true, 50)
}

// A failed image is asked for once, and again after a while.
func TestImageFailureIsKept(t *testing.T) {
	calls := make(chan string, 10)
	im, _ := imageStore(func(p string) ([]byte, error) { calls <- p; return nil, errors.New("no") })
	im.Draw("/a", 80, 1)
	<-calls
	for failed := false; !failed; time.Sleep(time.Millisecond) {
		im.mu.Lock()
		failed = !im.items["/a"].failed.IsZero()
		im.mu.Unlock()
	}
	im.Draw("/a", 80, 1)
	im.mu.Lock()
	im.items["/a"].failed = time.Now().Add(-imageRetry)
	im.mu.Unlock()
	im.Draw("/a", 80, 1)
	<-calls
	if len(calls) != 0 {
		t.Error("asked again too soon")
	}
}

// Draw never waits, fetches are few at a time, and the cache is bounded.
func TestImagesAreBounded(t *testing.T) {
	var mu sync.Mutex
	now, most := 0, 0
	hold := make(chan struct{})
	im, _ := imageStore(func(string) ([]byte, error) {
		mu.Lock()
		now++
		most = max(most, now)
		mu.Unlock()
		<-hold
		mu.Lock()
		now--
		mu.Unlock()
		return []byte(figure), nil
	})
	for i := range 10 * maxImages {
		im.Draw(fmt.Sprint("/", i), 80, 1)
	}
	im.mu.Lock()
	n := len(im.items)
	im.items["/3"].used = time.Now().Add(-time.Hour)
	im.mu.Unlock()
	if n != maxImages {
		t.Errorf("%d images kept, want %d", n, maxImages)
	}
	im.Draw("/new", 80, 1)
	im.mu.Lock()
	if im.items["/3"] != nil || im.items["/new"] == nil || len(im.items) != maxImages {
		t.Error("the image used longest ago did not make room")
	}
	im.mu.Unlock()
	close(hold)
	mu.Lock()
	defer mu.Unlock()
	if most > maxImageFetches {
		t.Errorf("%d fetches at a time", most)
	}
}

func TestImageFetch(t *testing.T) {
	var foreign []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		foreign = append(foreign, r.URL.Path+" "+r.Header.Get("Authorization"))
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/a.svg":
			if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer secret" {
				t.Errorf("%s with %q", r.Method, r.Header.Get("Authorization"))
			}
			io.WriteString(w, figure)
		case "/api/moved":
			http.Redirect(w, r, "/api/a.svg", http.StatusFound)
		case "/api/away":
			http.Redirect(w, r, other.URL+"/x", http.StatusFound)
		case "/api/loop":
			http.Redirect(w, r, "/api/loop", http.StatusFound)
		case "/api/big":
			io.WriteString(w, strings.Repeat("x", 2000))
		case "/api/slow":
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		default:
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, figure)
		}
	}))
	defer srv.Close()
	defer func(n int, d time.Duration) { maxImageBytes, imageTimeout = n, d }(maxImageBytes, imageTimeout)
	maxImageBytes, imageTimeout = 1000, 500*time.Millisecond

	base, _ := url.Parse(srv.URL + "/api")
	// A client that follows every redirect, as the app may be given one.
	x := &transfer{base: base, hc: &http.Client{}, token: "secret"}
	for _, p := range []string{"/a.svg", "/moved"} {
		if b, err := x.image(context.Background(), p); err != nil || string(b) != figure {
			t.Errorf("%s: %v", p, err)
		}
	}
	host := strings.TrimPrefix(other.URL, "http://")
	for _, p := range []string{"/away", "/loop", "/big", "/slow", "/none", "", "a.svg", "//" + host + "/x",
		other.URL + "/x", "/../a.svg", "/a.svg#x", `/\` + host, "/a\x1b.svg", "javascript:alert(1)", "data:image/png;base64,x", "file:///etc/passwd"} {
		if _, err := x.image(context.Background(), p); err == nil {
			t.Errorf("%q not refused", p)
		}
	}
	if len(foreign) > 0 {
		t.Errorf("requests to another origin: %q", foreign)
	}
}

// imageRenderers draw an entry as its label and the image /a.svg, with
// [alt] as the alt text.
func imageRenderers() *Renderers {
	r := NewRenderers()
	Block(r, baseline.TypeEntryV1, baseline.DecodeEntryV1, func(it Item[baseline.EntryV1]) string {
		if lines, ok := it.Images.Draw("/a.svg", it.Width, 1); ok {
			return it.Block.Label + "\n" + strings.Join(lines, "\n")
		}
		return it.Block.Label + " [alt]"
	})
	return r
}

// imageHarness shows a page with an entry that draws the image /a.svg.
func imageHarness(t *testing.T, r *Renderers, files map[string]string, blocks ...halyard.Block) *harness {
	t.Helper()
	s := &server{pages: map[string]*halyard.Page{"/": testPage("/", "Home", blocks...)}, files: files}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/"}
	h := newMulti(t, s, r)
	h.m.useImages()
	h.m.Update(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	return h
}

// The page shows the alt text first, then the image, and again the alt
// text in a terminal without colour. No row passes the column.
func TestImageOnPage(t *testing.T) {
	r := imageRenderers()
	h := imageHarness(t, r, map[string]string{"/a.svg": figure}, entry("e1", "One"), entry("e2", "Two"))
	out := h.until("label 12")
	if strings.Contains(out, "[alt]") {
		t.Errorf("alt text beside the image:\n%s", out)
	}
	h.m.Update(tea.WindowSizeMsg{Width: 60, Height: 14})
	h.until("label 12")
	if n := strings.Count(h.m.render(), "\n") + 1; n > 14 {
		t.Errorf("%d rows in a screen of 14", n)
	}
	h.m.Update(tea.WindowSizeMsg{Width: 60, Height: 10})
	if out := h.m.render(); strings.Contains(out, "label 12") || !strings.Contains(out, "[alt]") {
		t.Errorf("no room, want the alt text:\n%s", out)
	}
	h.m.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	h.until("label 12")
	h.m.Update(tea.ColorProfileMsg{Profile: colorprofile.ASCII})
	if out := h.m.render(); strings.Contains(out, "label 12") || !strings.Contains(out, "[alt]") {
		t.Errorf("no colour, want the alt text:\n%s", out)
	}
}

func TestMissingImageKeepsAltText(t *testing.T) {
	h := imageHarness(t, imageRenderers(), nil, entry("e1", "One"))
	h.until("[alt]")
	im := h.m.r.images
	for failed := false; !failed; time.Sleep(time.Millisecond) {
		im.mu.Lock()
		failed = im.items["/a.svg"] != nil && !im.items["/a.svg"].failed.IsZero()
		im.mu.Unlock()
	}
	if out := h.m.render(); !strings.Contains(out, "[alt]") {
		t.Errorf("no alt text:\n%s", out)
	}
}

// Page down shows a high row that was cut at the bottom, whole, as the
// first row of the next screen.
func TestPageDownKeepsCutRow(t *testing.T) {
	r := imageRenderers()
	var blocks []halyard.Block
	for i := range 8 {
		blocks = append(blocks, entry(fmt.Sprint("e", i), fmt.Sprint("Entry ", i)))
	}
	h := imageHarness(t, r, map[string]string{"/a.svg": figure}, blocks...)
	h.until("label 12")
	pv := h.m.top()
	for pv.top < h.m.maxTop(pv) {
		h.m.render()
		_, last := h.m.visible(pv)
		before := pv.top
		h.m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
		if pv.top > last+1 || pv.top == before {
			t.Fatalf("from row %d with %d the last whole one to row %d", before, last, pv.top)
		}
	}
}
