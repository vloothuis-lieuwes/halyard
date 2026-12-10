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
	// m, so the column takes what mainMin leaves; at 160 it gives way to
	// the menu and the main column; at 220 it reaches detailMax.
	for w, want := range map[int]int{120: 49, 160: 53, 220: detailMax + 2} {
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
