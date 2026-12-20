package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// detailServer has a list whose rows open their detail in the trailing
// region "detail", and a menu.
func detailServer() *server {
	p := testPage("/p", "P", entry("a", "Alpha"), entry("b", "Beta"), entry("c", "Gamma"))
	show := nav("show", "/e/{id}")
	show.Region = "detail"
	p.Actions = []halyard.Action{show}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	for _, id := range []string{"a", "b", "c"} {
		s.pages["/e/"+id] = testPage("/e/"+id, "Detail "+id, entry(id+"1", "Row "+id+"1"))
	}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p",
		Regions: []halyard.Region{{ID: "detail", Type: "t.peek@1"}}}
	withMenu(s, testEntry{label: "Home", path: "/p"})
	return s
}

// Esc on the main screen closes an open detail page first, with the cursor
// back on the row that opened it; only then does it give the menu the
// keyboard.
func TestEscClosesDetailBeforeMenu(t *testing.T) {
	h := newMulti(t, detailServer(), regionRenderers())
	h.m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	h.until("Gamma")
	rg := h.m.regionByID("detail")
	main := h.m.top()
	h.key("j")
	h.key("enter")
	h.until("Row b1")
	if strings.Join(rg.paths, ",") != "/e/b" || h.m.focus != "" {
		t.Fatalf("region %v, focus %q", rg.paths, h.m.focus)
	}
	if !strings.Contains(plain(h.m.render()), "esc close") {
		t.Fatalf("key bar does not offer esc close:\n%s", plain(h.m.render()))
	}
	main.sel = 0
	h.key("esc")
	if len(rg.paths) != 0 || rg.pv != nil || h.m.focus != "" {
		t.Fatalf("esc left region %v, focus %q", rg.paths, h.m.focus)
	}
	if got := main.selectedID(); got != "b" {
		t.Fatalf("cursor on %q, want the opener's row", got)
	}
	h.key("esc")
	if h.m.focus != menuID {
		t.Fatalf("second esc: focus %q, want the menu", h.m.focus)
	}
}

// A detail page takes a larger share of a wide terminal than a side
// column that shows only its region's path, and leaves the menu and
// mainMin cells of the main column.
func TestDetailColumnWidth(t *testing.T) {
	// The box is the column and its separator. At 120 the menu is behind
	// m, so the column takes what mainMin leaves; at 160 it gets 40 percent; at 220 it reaches detailMax.
	for w, want := range map[int]int{120: 49, 160: 66, 220: detailMax + 2} {
		h := newMulti(t, detailServer(), regionRenderers())
		h.m.Update(tea.WindowSizeMsg{Width: w, Height: 40})
		h.until("Gamma")
		h.key("enter")
		screen := plain(h.until("Row a1"))
		top := strings.Split(screen, "\n")[0]
		i := strings.LastIndex(top, "╭")
		got := ansi.StringWidth(top[i:])
		if got != want {
			t.Errorf("width %d: detail box %d cells, want %d\n%s", w, got, want, top)
		}
		if ansi.StringWidth(top) != w {
			t.Errorf("width %d: top line %q", w, top)
		}
	}
}

func TestQUnwindsBeforeQuit(t *testing.T) {
	s := detailServer()
	s.pages["/list"] = testPage("/list", "Second", entry("a", "Nested"))
	s.pages["/list"].Actions = s.pages["/p"].Actions
	h := newMulti(t, s, regionRenderers())
	h.m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	h.until("Gamma")
	h.m.open("/list", false)
	h.until("Nested")
	for _, focus := range []string{"", "detail"} {
		h.key("enter")
		h.until("Row a1")
		h.m.focus = focus
		h.key("q")
		if len(h.m.regionByID("detail").paths) != 0 || len(h.m.stack) != 2 {
			t.Fatalf("q from %q should only close the detail", focus)
		}
	}
	h.key("q")
	if len(h.m.stack) != 1 || h.m.top().sess.Path() != "/p" {
		t.Fatal("q should return to the first screen")
	}
	_, cmd := h.m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if cmd == nil || cmd() != (tea.QuitMsg{}) {
		t.Fatal("q at the root should quit")
	}
}

func TestSidebarYieldsToDetail(t *testing.T) {
	h := newMulti(t, detailServer(), regionRenderers())
	resize := func(w int) { h.m.Update(tea.WindowSizeMsg{Width: w, Height: 40}) }
	resize(158)
	h.until("Gamma")
	h.until("Home")
	h.key("enter")
	h.until("Row a1")
	if !h.m.menuBoxed() || strings.Contains(plain(h.m.render()), "Home") {
		t.Fatal("sidebar should yield to detail")
	}
	resize(180)
	if h.m.menuBoxed() {
		t.Fatal("wide layout should keep sidebar")
	}
	resize(158)
	h.key("m")
	h.until("Home")
	h.key("m")
	h.key("q")
	if h.m.menuBoxed() {
		t.Fatal("closing detail should restore sidebar")
	}
	h.ctrl('n')
	resize(200)
	if !h.m.menuBoxed() {
		t.Fatal("hidden preference lost on resize")
	}
	h.ctrl('n')
	if h.m.menuBoxed() {
		t.Fatal("toggle should restore automatic layout")
	}
}

func TestStepDetail(t *testing.T) {
	h := newMulti(t, detailServer(), regionRenderers())
	h.m.Update(tea.WindowSizeMsg{Width: 158, Height: 30})
	h.until("Gamma")
	h.key("enter")
	h.until("Row a1")
	rg := h.m.regionByID("detail")
	check := func(id, focus string) {
		t.Helper()
		if got := h.m.top().selectedID(); got != id || h.m.focus != focus || strings.Join(rg.paths, ",") != "/e/"+id {
			t.Fatalf("cursor=%s focus=%s paths=%v want %s focus %s", got, h.m.focus, rg.paths, id, focus)
		}
	}
	h.key("K")
	check("a", "")
	h.key("j")
	h.key("J") // step from the open panel, not the new cursor
	h.until("Row b1")
	check("b", "")
	h.m.focus = "detail"
	h.key("J")
	h.until("Row c1")
	check("c", "detail")
	h.key("J")
	check("c", "detail")
	h.key("K")
	h.until("Row b1")
	check("b", "detail")
	h.key("q")
	if h.m.focus != "" || len(rg.paths) != 0 || h.m.top().selectedID() != "b" {
		t.Fatal("q failed to restore stepped row")
	}
}

func TestStepDetailKeepsDraftOnCancel(t *testing.T) {
	h := newMulti(t, detailServer(), regionRenderers())
	h.m.Update(tea.WindowSizeMsg{Width: 158, Height: 30})
	h.until("Gamma")
	h.key("enter")
	h.until("Row a1")
	f := &form{region: "detail", fields: []*field{{shown: "original"}}}
	h.m.form = f
	h.key("J")
	h.wait(func() bool { return h.m.menu != nil })
	h.key("enter")
	if h.m.form != f || h.m.top().selectedID() != "a" || h.m.regionByID("detail").paths[0] != "/e/a" {
		t.Fatal("cancel lost draft or changed row")
	}
	h.m.form = nil
}

func TestStepDetailSkipsDuplicateAndTaskOpens(t *testing.T) {
	s := detailServer()
	p := s.pages["/p"]
	p.Actions = nil
	for _, id := range []string{"a", "b", "c"} {
		a := nav("show-"+id, "/e/"+id)
		a.Scope.Target = &halyard.Target{ID: id}
		a.Region = "detail"
		if id == "b" {
			a.To = "/e/a"
		}
		p.Actions = append(p.Actions, a)
	}
	task := nav("task", "/edit/{id}")
	task.Region = "detail"
	task.Intent = halyard.IntentTask
	p.Actions = append(p.Actions, task)
	h := newMulti(t, s, regionRenderers())
	h.m.Update(tea.WindowSizeMsg{Width: 85, Height: 20})
	h.until("Gamma")
	h.key("enter")
	h.until("Row a1")
	h.key("J")
	h.until("Row c1")
	h.key("q")
	if h.m.top().selectedID() != "c" {
		t.Fatal("wrong selection on return")
	}
}
