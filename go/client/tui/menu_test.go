package tui

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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
	s := menuServer()
	// The first page answers only once the menu was asked for, so the
	// two requests run at once (spec 10.6, Startup).
	asked := make(chan struct{})
	var once sync.Once
	var early atomic.Bool
	s.before = func(path string) {
		switch path {
		case "/_menu":
			once.Do(func() { close(asked) })
		case "/p":
			select {
			case <-asked:
			case <-time.After(5 * time.Second):
				early.Store(true)
			}
		}
	}
	h := newMulti(t, s, nil)
	h.until("Alpha")
	if early.Load() {
		t.Fatal("the first page was answered before the menu was asked for")
	}
	out := plain(h.until("Elsewhere"))
	if !strings.Contains(out, "Home") {
		t.Fatalf("menu not drawn:\n%s", out)
	}
	if lead := h.m.shownRegions(Leading); len(lead) != 1 || lead[0].entry.ID != menuID {
		t.Fatalf("leading regions: %v", lead)
	}
	if !strings.Contains(out, "•Home") {
		t.Fatalf("current entry not marked:\n%s", out)
	}
	h.key("g")
	h.key("x")
	out = plain(h.until("Xray"))
	if !strings.Contains(out, "•Elsewhere") || strings.Contains(out, "•Home") {
		t.Fatalf("current entry after g x:\n%s", out)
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

// A task opened over the screen keeps the menu and the current entry of
// the anchor (spec 10.6), even when the task page names another menu.
func TestTaskKeepsTheAnchorMenu(t *testing.T) {
	s := menuServer()
	s.pages["/x"].Menu = "/s/_menu"
	s.pages["/s/_menu"] = testMenuPage("/s/_menu", testEntry{label: "Space entry", path: "/p"})
	h := newMulti(t, s, nil)
	h.until("Alpha")
	h.until("Elsewhere")
	before := h.m.menuRegion().pv
	h.m.follow(halyard.Nav{To: "/x", Intent: halyard.IntentTask})
	h.until("Xray")
	if h.m.menuRegion().pv != before {
		t.Fatal("a task changed the menu")
	}
	if got := plain(h.m.render()); !strings.Contains(got, "•Home") {
		t.Fatalf("current entry is not the anchor's:\n%s", got)
	}
}

// An entry to the menu page's own path with another query updates the
// menu in place; the screen stays.
func TestMenuEntryUpdatesTheMenuInPlace(t *testing.T) {
	s := menuServer()
	withMenu(s, testEntry{label: "Home", path: "/p"}, testEntry{label: "More", path: "/_menu?all=1", key: "m"})
	h := newMulti(t, s, nil)
	h.until("Alpha")
	h.until("More")
	h.key("g")
	h.key("m")
	h.wait(func() bool {
		rg := h.m.menuRegion()
		return rg != nil && len(rg.paths) == 1 && rg.paths[0] == "/_menu?all=1"
	})
	if len(h.m.stack) != 1 || h.m.top().sess.Path() != "/p" {
		t.Fatalf("stack %v", h.m.screens())
	}
}

// A screen whose page is gone keeps the menu it shows.
func TestGonePageKeepsTheMenu(t *testing.T) {
	s := menuServer()
	s.pages["/p"].Menu = "/s/_menu"
	s.pages["/s/_menu"] = testMenuPage("/s/_menu", testEntry{label: "Space entry", path: "/p"})
	h := newMulti(t, s, nil)
	h.until("Alpha")
	h.until("Space entry")
	h.m.open("/missing", false)
	h.wait(func() bool { return h.m.top().snap.Gone != nil })
	if p := h.m.menuRegion().entry.Path; p != "/s/_menu" {
		t.Fatalf("menu %q after a gone page", p)
	}
}

func TestMenuScreenLeavesDetailAvailable(t *testing.T) {
	s := detailServer()
	s.pages["/inbox"] = testPage("/inbox", "Inbox", entry("n", "All caught up"))
	withMenu(s, testEntry{label: "Inbox", path: "/inbox"}, testEntry{label: "Tasks", path: "/p?peek", region: "peek", key: "1"})
	r := regionRenderers()
	r.MenuScreen = func(region, path string) string {
		if region == "peek" && path == "/p?peek" {
			return "/p"
		}
		return ""
	}
	h := newMulti(t, s, r)
	h.until("Gamma")
	h.until("Inbox")
	h.key("m")
	h.key("enter")
	h.until("All caught up")
	h.key("g")
	h.key("1")
	h.until("Gamma")
	if h.m.currentEntry(h.m.menuRegion().pv) != "m1" || h.m.top().sess.Path() != "/p" {
		t.Fatal("wrong active screen")
	}
	if got := strings.Join(h.m.crumbs(), "/"); got != "P" {
		t.Fatalf("breadcrumbs %q", got)
	}
	h.key("enter")
	h.until("Row a1")
	h.key("q")
	if h.m.top().sess.Path() != "/p" {
		t.Fatal("detail displaced list")
	}
	h.key("q")
	h.until("All caught up")
}
