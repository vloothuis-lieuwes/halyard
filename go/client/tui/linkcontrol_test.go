package tui

import (
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

var linkManifest = func() *manifest.Manifest {
	m, err := manifest.Parse([]byte(`{"halyardManifest":1,"vocabulary":"lk",
		"links":{"file@1":{"doc":"A file."}}}`))
	if err != nil {
		panic(err)
	}
	return m
}()

// A link control is a cursor stop that enter runs: on its `to` block when
// that block is inside markup, so the block's name shows once, else on its
// own row. A link without a control is drawn but is no stop.
func TestLinkControl(t *testing.T) {
	var mu sync.Mutex
	var ran []string
	r := NewRenderers()
	r.Vocabulary(linkManifest)
	Link(r, "lk.file@1", func(it LinkItem) string {
		if it.OnBlock {
			return "⤓"
		}
		return "FILE " + it.To
	})
	LinkEnter(r, "lk.file@1", func(l *halyard.Link) func(LensEnv) tea.Cmd {
		path, _ := l.Props["path"].(string)
		if path == "" {
			return nil
		}
		return func(env LensEnv) tea.Cmd {
			if env.Save == nil {
				t.Error("no Save in the env")
			}
			mu.Lock()
			ran = append(ran, path)
			mu.Unlock()
			return nil
		}
	})
	file := func(id, from, to, path string) halyard.Link {
		return halyard.Link{ID: id, Kind: "lk.file@1", From: from, To: to, Props: halyard.Props{"path": path}}
	}
	p := testPage("/p", "P", entry("s", "Subject"), entry("x1", "Export A"), entry("x2", "Export B"), entry("top", "Top file"))
	p.Markup = []halyard.Markup{{ID: "sec", Kind: baseline.TypeSectionV1, Label: "Exports", Start: "x1", End: "x2"}}
	p.Links = []halyard.Link{
		file("l1", "s", "x1", "/a"),
		file("l2", "s", "x2", "/b"),
		{ID: "l3", Kind: "lk.file@1", Label: "Get C", From: "s", To: "top", Props: halyard.Props{"path": "/c"}},
		file("l4", "s", "top", ""),
	}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, r)
	screen := plain(h.until("FILE Top file"))
	// The footer names the control by its `to` block.
	for _, want := range []string{"Export A ⤓", "Export B ⤓", "enter Export A"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("screen lacks %q:\n%s", want, screen)
		}
	}
	if n := strings.Count(screen, "Export A ⤓") + strings.Count(screen, "FILE Export A"); n != 1 {
		t.Fatalf("Export A drawn %d times:\n%s", n, screen)
	}
	h.key("enter")
	for range 3 {
		h.key("j")
		h.key("enter")
	}
	// A label of its own names the control.
	if screen := plain(h.m.render()); !strings.Contains(screen, "enter Get C") {
		t.Fatalf("footer lacks the link label:\n%s", screen)
	}
	mu.Lock()
	defer mu.Unlock()
	// The link without a control is no stop: the cursor stays on /c.
	if got := strings.Join(ran, " "); got != "/a /b /c /c" {
		t.Fatalf("enter ran %q", got)
	}
}
