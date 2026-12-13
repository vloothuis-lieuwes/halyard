package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
)

// Tests for the fixes from the TUI design review
// (spec/design/tui-design-review.md, local).

func peekServer() *server {
	p := testPage("/p", "P", entry("a", "Alpha"), entry("b", "Beta"))
	show := nav("show", "/e/{id}")
	show.Region = "peek"
	p.Actions = []halyard.Action{show}
	p.Regions = []halyard.Region{{ID: "peek", Type: "t.peek@1"}}
	ea := testPage("/e/a", "Detail A", entry("a1", "More of A"))
	ea.Actions = []halyard.Action{nav("go", "/f/{id}")}
	s := &server{pages: map[string]*halyard.Page{"/p": p, "/e/a": ea}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	withMenu(s, testEntry{label: "Home", path: "/p"}, testEntry{label: "Elsewhere", path: "/x"})
	return s
}

func resize(h *harness, w, ht int) {
	_, cmd := h.m.Update(tea.WindowSizeMsg{Width: w, Height: ht})
	h.run(cmd)
}

func TestBelowMinimumSizeAsksForMore(t *testing.T) {
	h := newMulti(t, peekServer(), regionRenderers())
	h.until("Beta")
	resize(h, 30, 8)
	if s := plain(h.m.render()); !strings.Contains(s, "Make the window") || strings.Contains(s, "Beta") {
		t.Fatalf("screen:\n%s", s)
	}
}

func TestColumnsNeverExceedTheWidth(t *testing.T) {
	h := newMulti(t, peekServer(), regionRenderers())
	h.until("Beta")
	h.key("enter")
	h.until("More of A")
	for _, w := range []int{40, 60, 79, 80, 99, 100, 160} {
		resize(h, w, 24)
		for i, l := range strings.Split(h.m.render(), "\n") {
			if got := len([]rune(plain(l))); got > w {
				t.Fatalf("width %d: line %d is %d wide: %q", w, i, got, plain(l))
			}
		}
	}
}

func TestNarrowRegionTakesTheMainColumn(t *testing.T) {
	h := newMulti(t, peekServer(), regionRenderers())
	resize(h, 90, 24)
	h.until("Beta")
	h.key("enter")
	s := plain(h.until("More of A"))
	if h.m.focus != "peek" {
		t.Fatalf("focus %q: a region opened on a narrow screen must take the keyboard", h.m.focus)
	}
	if strings.Contains(s, "Beta") {
		t.Fatalf("main column still drawn beside the region:\n%s", s)
	}
	h.key("esc")
	h.until("Beta")
}

func TestTinyScreenFoldsTheMenu(t *testing.T) {
	h := newMulti(t, peekServer(), regionRenderers())
	resize(h, 70, 24)
	h.until("Beta")
	h.wait(func() bool { return h.m.hasMenu() && h.m.menuRegion().pv.page != nil })
	if s := plain(h.m.render()); strings.Contains(s, "Elsewhere") {
		t.Fatalf("menu drawn on a tiny screen:\n%s", s)
	}
	h.key("tab")
	if s := plain(h.m.render()); !strings.Contains(s, "Elsewhere") || strings.Contains(s, "Beta") {
		t.Fatalf("focused menu does not take the main column:\n%s", s)
	}
}

func TestOnlyTheFocusedPaneShowsTheBrightMarker(t *testing.T) {
	h := newMulti(t, peekServer(), regionRenderers())
	h.until("Beta")
	h.key("enter")
	h.until("More of A")
	bright := Styles.Marker.Render("▌ ")
	if n := strings.Count(h.m.render(), bright); n != 1 {
		t.Fatalf("%d bright markers, want 1", n)
	}
	h.key("tab")
	if n := strings.Count(h.m.render(), bright); n != 1 {
		t.Fatalf("after tab: %d bright markers, want 1", n)
	}
}

func TestMenuIsDrawnOverThePage(t *testing.T) {
	h := newMulti(t, peekServer(), regionRenderers())
	h.until("Beta")
	h.key("a")
	s := plain(h.until("Open"))
	if !strings.Contains(s, "▌ Alpha") {
		t.Fatalf("the page behind the menu is gone:\n%s", s)
	}
	if f := h.footer(); !strings.Contains(f, "esc cancel") {
		t.Fatalf("menu keys not in the key bar: %q", f)
	}
}

func TestMenuItemsTakeOneLine(t *testing.T) {
	long := strings.Repeat("word ", 40)
	mn := &menu{title: "T", items: []menuItem{{label: long, detail: "Kind"}, {label: "Short", detail: "Kind"}}}
	lines := strings.Split(plain(mn.view(50)), "\n")
	// Border, title, two items, border.
	if len(lines) != 5 {
		t.Fatalf("%d lines:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	if !strings.Contains(lines[2], "…") || !strings.Contains(lines[3], "Kind") {
		t.Fatalf("lines:\n%s", strings.Join(lines, "\n"))
	}
}

func TestStreamStateSaysNothingWhenLive(t *testing.T) {
	m := &model{}
	pv := &pageView{snap: session.Snapshot{Stream: session.Live}, page: &halyard.Page{}}
	m.stack = []*pageView{pv}
	if s := m.streamState(); s != "" {
		t.Fatalf("live page: %q", s)
	}
	pv.snap = session.Snapshot{Stream: session.Static}
	if s := m.streamState(); s != "" {
		t.Fatalf("static page: %q", s)
	}
	pv.snap = session.Snapshot{Stream: session.Reconnecting, Err: errors.New("down")}
	pv.failing = time.Now()
	if s := m.streamState(); s != "" {
		t.Fatalf("fresh failure: %q", s)
	}
	pv.failing = time.Now().Add(-staleDelay)
	if s := plain(m.streamState()); !strings.Contains(s, "not up to date") || !strings.Contains(s, "r try again") {
		t.Fatalf("lasting failure: %q", s)
	}
}

func TestTitledOnlyForTheSoleChildWithTheSameName(t *testing.T) {
	sec := &halyard.Markup{ID: "s", Kind: "halyard.section@1", Label: "Sales"}
	same := &halyard.Block{ID: "b", Label: "Sales"}
	other := &halyard.Block{ID: "c", Label: "Other"}
	pv := &pageView{rows: []row{{markup: sec}, {block: same, depth: 1}}}
	if !pv.titled(1) {
		t.Fatal("sole child with the section's name is not titled")
	}
	pv.rows = append(pv.rows, row{block: other, depth: 1})
	if pv.titled(1) {
		t.Fatal("a child with a sibling is titled")
	}
	pv.rs = &Renderers{headings: map[string]bool{"t@1": true}}
	same.Type = "t@1"
	if !pv.titled(1) {
		t.Fatal("a heading block right under a header with its name is not titled")
	}
	pv.rows = []row{{markup: sec}, {block: other, depth: 1}}
	if pv.titled(1) {
		t.Fatal("a child with another name is titled")
	}
}

func TestQuitAsksAboutUnsavedEdits(t *testing.T) {
	m := &model{}
	if msg := m.quit()(); msg != (tea.QuitMsg{}) {
		t.Fatalf("no edits: %T, want quit", msg)
	}
	p := testPage("/p", "P", entry("a", "Alpha"), inputBlock("t", "Text", halyard.Props{"name": "t"}))
	p.Markup = []halyard.Markup{{ID: "f", Kind: "halyard.form@1", Label: "Note", Start: "t", End: "t"}}
	p.Actions = []halyard.Action{{ID: "note", Label: "Note", Kind: halyard.KindSubmit, Form: "f", Scope: formScope("f")}}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, nil)
	h.until("Text")
	h.key("enter") // the input
	h.until("ctrl+s")
	h.key("x")
	msg, ok := h.m.quit()().(openMenuMsg)
	if !ok || !strings.Contains(msg.menu.title, "Discard") {
		t.Fatalf("quit with an edit: %#v", msg)
	}
}

func TestListPageStartsAfterItsFilter(t *testing.T) {
	p := testPage("/p", "P", inputBlock("q", "Search", halyard.Props{"name": "q"}), entry("a", "Alpha"))
	p.Markup = []halyard.Markup{{ID: "f", Kind: "halyard.form@1", Label: "Filter", Start: "q", End: "q"}}
	p.Actions = []halyard.Action{{ID: "find", Label: "Filter", Kind: halyard.KindOpen, To: "/p", Form: "f", Scope: formScope("f")}, nav("open", "/e/{id}")}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, nil)
	h.until("Alpha")
	pv := h.m.top()
	if pv.sel < 0 || pv.rows[pv.sel].id() != "a" {
		t.Fatalf("selection %d, want the first item", pv.sel)
	}
}

func TestGonePageHasAPlainTitle(t *testing.T) {
	s := peekServer()
	s.shell.Home = "/missing"
	h := newMulti(t, s, regionRenderers())
	scr := plain(h.until("Page not found"))
	if strings.Contains(scr, "not_found") || strings.Contains(scr, "/missing") {
		t.Fatalf("screen shows the code or path:\n%s", scr)
	}
}

// TestOverlayAndHelpBoundHostileText draws the largest menu and help with
// hostile server text: long labels with control and line separator
// characters. The output keeps to its size, holds no control characters
// once styling is stripped, and is drawn in bounded time.
func TestOverlayAndHelpBoundHostileText(t *testing.T) {
	bad := strings.Repeat("x\x1b[31m\a\u0085 \t", 2000)
	var items []menuItem
	for range 500 {
		items = append(items, menuItem{label: Line(bad), detail: Line(bad), key: Line(bad)})
	}
	mn := &menu{title: Line(bad), items: items}
	m := &model{}
	for range 100 {
		m.paneHints = append(m.paneHints, hint{key: Line(bad), label: Line(bad)})
	}
	bg := strings.Repeat(bad+"\n", 30)
	const w, hgt = 80, 24
	start := time.Now()
	out := overlay(bg, mn.view(w), w, hgt, 2, 0)
	help := m.helpView(w, hgt)
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("drawn in %v", d)
	}
	for name, s := range map[string]string{"overlay": out, "help": help} {
		lines := strings.Split(s, "\n")
		if len(lines) > hgt {
			t.Fatalf("%s: %d lines", name, len(lines))
		}
		for _, l := range lines {
			if lw := ansi.StringWidth(l); lw > w {
				t.Fatalf("%s: line of %d cells", name, lw)
			}
			if p := ansi.Strip(l); strings.ContainsAny(p, "\x1b\a\t\u0085 ") {
				t.Fatalf("%s: control character in %q", name, p)
			}
		}
	}
}
