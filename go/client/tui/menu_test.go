package tui

import (
	"fmt"
	"strings"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

// testEntry is one entry of a test menu page (spec 10.6).
type testEntry struct {
	label, path, key, region, weight, intent string
}

// testMenuPage is a menu page at path: one block per entry, each with its own
// entry action, in one section.
func testMenuPage(path string, es ...testEntry) *halyard.Page {
	p := &halyard.Page{Halyard: halyard.Version, Path: path, Title: "Menu", Position: "1", Blocks: []halyard.Block{}}
	for i, e := range es {
		id := fmt.Sprint("m", i)
		p.Blocks = append(p.Blocks, halyard.Block{ID: id, Type: baseline.TypeEntryV1, Label: e.label})
		p.Actions = append(p.Actions, halyard.Action{ID: "go-" + id, Kind: halyard.KindOpen, Label: "Open", To: e.path,
			Key: e.key, Region: e.region, Weight: e.weight, Intent: e.intent,
			Scope: halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{ID: id}}})
	}
	if len(es) > 0 {
		p.Markup = []halyard.Markup{{ID: "all", Kind: "halyard.section@1", Label: "Places", Start: "m0", End: fmt.Sprint("m", len(es)-1)}}
	}
	return p
}

// withMenu gives the shell of s the menu page /_menu with entries es.
func withMenu(s *server, es ...testEntry) {
	s.shell.Menu = "/_menu"
	s.pages["/_menu"] = testMenuPage("/_menu", es...)
}

func menuServer() *server {
	s := &server{pages: map[string]*halyard.Page{
		"/p": testPage("/p", "P", entry("a", "Alpha")),
		"/x": testPage("/x", "X", entry("x", "Xray")),
	}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	withMenu(s, testEntry{label: "Home", path: "/p", key: "h", weight: "main"}, testEntry{label: "Elsewhere", path: "/x", key: "x"})
	return s
}

// The menu is drawn as the first leading column, loaded with the first
// page, and marks the entry of the current screen.
func TestMenuIsTheLeadingColumn(t *testing.T) {
	h := newMulti(t, menuServer(), nil)
	h.until("Alpha")
	s := plain(h.until("Elsewhere"))
	if !strings.Contains(s, "Home") {
		t.Fatalf("menu not drawn:\n%s", s)
	}
	if lead := h.m.shownRegions(Leading); len(lead) != 1 || lead[0].entry.ID != menuID {
		t.Fatalf("leading regions: %v", lead)
	}
	if !strings.Contains(s, "•Home") {
		t.Fatalf("current entry not marked:\n%s", s)
	}
	h.key("g")
	h.key("x")
	s = plain(h.until("Xray"))
	if !strings.Contains(s, "•Elsewhere") || strings.Contains(s, "•Home") {
		t.Fatalf("current entry after g x:\n%s", s)
	}
	if len(h.m.stack) != 1 {
		t.Fatalf("a menu entry resets the stack: %d screens", len(h.m.stack))
	}
}

// Enter on an entry in the menu pane opens it as a new stack.
func TestMenuEntryResetsTheStack(t *testing.T) {
	s := menuServer()
	s.pages["/p"].Actions = []halyard.Action{nav("go", "/x")}
	h := newMulti(t, s, nil)
	h.until("Alpha")
	h.until("Elsewhere")
	before := h.m.menuRegion().pv
	h.key("enter")
	h.until("Xray")
	if len(h.m.stack) != 2 {
		t.Fatalf("drill: %d screens", len(h.m.stack))
	}
	if h.m.menuRegion().pv != before {
		t.Fatal("the same menu path did not keep the menu page")
	}
	h.m.focus = menuID
	h.key("enter") // Home, the first entry
	h.until("Alpha")
	h.wait(func() bool { return len(h.m.stack) == 1 && h.m.top().sess.Path() == "/p" })
}

// A menu entry with intent task opens over the current screen.
func TestMenuTaskEntry(t *testing.T) {
	s := menuServer()
	withMenu(s, testEntry{label: "New", path: "/x", key: "n", intent: halyard.IntentTask})
	h := newMulti(t, s, nil)
	h.until("Alpha")
	h.until("New")
	h.key("g")
	h.key("n")
	h.until("Xray")
	if len(h.m.stack) != 2 || h.m.top().intent != halyard.IntentTask {
		t.Fatalf("stack %v", h.m.screens())
	}
}

// The main entries with a key are in the key bar; g lists every key.
func TestMenuMainEntriesInTheBar(t *testing.T) {
	h := newMulti(t, menuServer(), nil)
	h.until("Alpha")
	h.until("Elsewhere")
	if f := h.footer(); !strings.Contains(f, "g h Home") || strings.Contains(f, "Elsewhere") {
		t.Fatalf("footer %q", f)
	}
	h.key("g")
	if f := h.footer(); !strings.Contains(f, "h Home") || !strings.Contains(f, "x Elsewhere") {
		t.Fatalf("g footer %q", f)
	}
}

// A menu page that fails shows its problem in its place with a retry; the
// screen stays.
func TestMenuFailureShowsRetry(t *testing.T) {
	s := menuServer()
	s.shell.Menu = "/_gone"
	h := newMulti(t, s, nil)
	h.until("Alpha")
	out := plain(h.until("try again"))
	if !strings.Contains(out, "Alpha") || !h.m.hasMenu() {
		t.Fatalf("screen:\n%s", out)
	}
	s.mu.Lock()
	s.pages["/_gone"] = testMenuPage("/_gone", testEntry{label: "Back again", path: "/p"})
	s.mu.Unlock()
	h.m.focus = menuID
	h.key("r")
	h.until("Back again")
}

// A page's own menu replaces the shell's; the same menu path keeps the
// menu page view.
func TestPageMenu(t *testing.T) {
	s := menuServer()
	s.pages["/p"].Actions = []halyard.Action{nav("go", "/x")}
	s.pages["/x"].Menu = "/s/_menu"
	s.pages["/s/_menu"] = testMenuPage("/s/_menu", testEntry{label: "Space entry", path: "/p", key: "s"})
	h := newMulti(t, s, nil)
	h.until("Alpha")
	h.until("Elsewhere")
	before := h.m.menuRegion().pv
	h.key("enter")
	h.until("Xray")
	h.until("Space entry")
	if h.m.menuRegion().pv == before {
		t.Fatal("another menu path kept the old menu")
	}
	if _, ok := h.m.shownMenu().keys["h"]; ok {
		t.Fatal("the shell's keys still apply under a page menu")
	}
	h.key("g")
	h.key("s")
	h.until("Alpha")
	h.until("Elsewhere")
}
