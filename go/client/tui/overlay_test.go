package tui

import (
	"strings"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/shell"
)

// overlayServer has a main page /p with rows a, b and c. Its action show
// (key s, enter) opens /e/{id} in the overlay region fly. The page /e/c
// has a row c1 whose action more opens /f/{id} in fly too.
func overlayServer() *server {
	p := testPage("/p", "P", entry("a", "Alpha"), entry("b", "Beta"), entry("c", "Gamma"))
	show := nav("show", "/e/{id}")
	show.Region, show.Key = "fly", "s"
	p.Actions = []halyard.Action{show}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	for _, id := range []string{"a", "b", "c"} {
		s.pages["/e/"+id] = testPage("/e/"+id, "Detail "+id, entry(id+"1", "Row "+id+"1"))
	}
	more := nav("more", "/f/{id}")
	more.Region = "fly"
	s.pages["/e/c"].Actions = []halyard.Action{more}
	s.pages["/f/c1"] = testPage("/f/c1", "Further", entry("f", "Further row"))
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p",
		Regions: []halyard.Region{{ID: "fly", Type: "t.fly@1"}}}
	return s
}

func overlayRenderers() *Renderers {
	r := regionRenderers()
	Region(r, "t.fly@1", Overlay, shell.RegionPush, Transient())
	return r
}

func TestOverlayToggleByActionKeyAndEnter(t *testing.T) {
	h := newMulti(t, overlayServer(), overlayRenderers())
	h.until("Gamma")
	rg := h.m.regions[0]
	stack := func() string { return strings.Join(rg.paths, ",") }
	// enter on a row opens its page; enter on the same row closes it.
	h.key("enter")
	h.until("Row a1")
	if stack() != "/e/a" {
		t.Fatalf("region %v", rg.paths)
	}
	h.key("enter")
	if stack() != "" || rg.pv != nil {
		t.Fatalf("enter again left %v", rg.paths)
	}
	// The action's key toggles too, and so does enter after the key.
	h.key("s")
	h.until("Row a1")
	h.key("s")
	if stack() != "" {
		t.Fatalf("key again left %v", rg.paths)
	}
	h.key("s")
	h.until("Row a1")
	h.key("enter")
	if stack() != "" {
		t.Fatalf("enter after the key left %v", rg.paths)
	}
	// The same action on another row opens that row's page.
	h.key("enter")
	h.until("Row a1")
	h.key("j")
	h.key("enter")
	h.until("Row b1")
	if stack() != "/e/b" {
		t.Fatalf("region %v", rg.paths)
	}
	h.key("k")
	h.key("enter")
	h.until("Row a1")
	if stack() != "/e/a" {
		t.Fatalf("region %v", rg.paths)
	}
}

func TestOverlayToggleClosesPagesAbove(t *testing.T) {
	h := newMulti(t, overlayServer(), overlayRenderers())
	h.until("Gamma")
	rg := h.m.regions[0]
	h.key("G")
	h.key("enter")
	h.until("Row c1")
	h.key("tab")
	if h.m.focus != "fly" {
		t.Fatalf("focus %q", h.m.focus)
	}
	h.key("enter")
	h.until("Further row")
	if strings.Join(rg.paths, ",") != "/e/c,/f/c1" {
		t.Fatalf("region %v", rg.paths)
	}
	// The main page's opener closes its page and the page above it.
	h.key("tab")
	if h.m.focus != "" {
		t.Fatalf("focus %q", h.m.focus)
	}
	h.key("enter")
	if len(rg.paths) != 0 || rg.pv != nil {
		t.Fatalf("region %v", rg.paths)
	}
}

func TestOverlayToggleByMenuKey(t *testing.T) {
	r := regionRenderers()
	Region(r, "t.fly@1", Overlay, shell.RegionReset, Transient())
	tasks := testPage("/tasks", "Tasks", entry("t1", "Task one"))
	next := halyard.Action{ID: "next", Kind: halyard.KindOpen, Label: "Next", To: "/tasks?page=2", Key: "N", Scope: halyard.Scope{Level: halyard.LevelPage}}
	tasks.Actions = []halyard.Action{next}
	s := &server{pages: map[string]*halyard.Page{"/p": testPage("/p", "P", entry("a", "Alpha")), "/tasks": tasks}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p",
		Regions: []halyard.Region{{ID: "peek", Type: "t.fly@1"}}}
	withMenu(s, testEntry{label: "Home", path: "/p"}, testEntry{label: "Tasks", path: "/tasks", region: "peek", key: "t"})
	h := newMulti(t, s, r)
	h.until("Alpha")
	h.until("Tasks")
	rg := h.m.regionByID("peek")
	h.key("g")
	h.key("t")
	h.until("Task one")
	// The entry's key again closes the page; it does not fetch it anew.
	h.key("g")
	h.key("t")
	if len(rg.paths) != 0 || rg.pv != nil {
		t.Fatalf("region %v", rg.paths)
	}
	// An update in place keeps the opener: the key still closes the page.
	h.key("g")
	h.key("t")
	h.until("Task one")
	h.key("tab")
	h.key("tab")
	if h.m.focus != "peek" {
		t.Fatalf("focus %q", h.m.focus)
	}
	h.key("N")
	h.wait(func() bool { return strings.Join(rg.paths, ",") == "/tasks?page=2" })
	if op := rg.openers[0]; op == nil || op.entry != "/tasks" {
		t.Fatalf("opener %+v after an update in place", op)
	}
	h.key("g")
	h.key("t")
	if len(rg.paths) != 0 || rg.pv != nil {
		t.Fatalf("region %v", rg.paths)
	}
	// The focus was on the overlay, which is gone: it moves to the main
	// screen.
	if h.m.focus != "" {
		t.Fatalf("focus %q", h.m.focus)
	}
}

func TestOverlayEscReturnsFocusToOpener(t *testing.T) {
	h := newMulti(t, overlayServer(), overlayRenderers())
	h.until("Gamma")
	rg := h.m.regions[0]
	main := h.m.top()
	h.key("G")
	h.key("enter")
	h.until("Row c1")
	h.key("tab")
	h.key("enter")
	h.until("Further row")
	// The cursor of the main page moved away meanwhile.
	main.sel = 0
	// esc closes the top page; the cursor returns to the row of the
	// overlay page that opened it.
	h.key("esc")
	h.wait(func() bool { return rg.pv != nil && rg.pv.page != nil && rg.pv.selectedID() == "c1" })
	if h.m.focus != "fly" || strings.Join(rg.paths, ",") != "/e/c" {
		t.Fatalf("focus %q, region %v", h.m.focus, rg.paths)
	}
	// esc again closes the last page; focus and cursor return to the main
	// page's row.
	h.key("esc")
	if h.m.focus != "" || rg.pv != nil {
		t.Fatalf("focus %q, region %v", h.m.focus, rg.paths)
	}
	if got := main.selectedID(); got != "c" {
		t.Fatalf("main cursor on %q", got)
	}
}
