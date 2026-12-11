package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// menuKeyServer has a list whose rows open their own screen, and a menu.
func menuKeyServer() *server {
	p := testPage("/p", "P", entry("a", "Alpha"), entry("b", "Beta"))
	p.Actions = []halyard.Action{nav("show", "/e/{id}")}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	for _, id := range []string{"a", "b"} {
		s.pages["/e/"+id] = testPage("/e/"+id, "Detail "+id, entry(id+"1", "Row "+id+"1"))
	}
	s.pages["/q"] = testPage("/q", "Q", entry("q1", "Queue row"))
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	withMenu(s, testEntry{label: "Home", path: "/p"}, testEntry{label: "Queue", path: "/q"})
	return s
}

// Below menuColumnWidth the menu is not a column: m opens it as a box over
// the page, esc closes it, and choosing an entry closes it too. From
// menuColumnWidth up it is a column.
func TestMenuBehindKey(t *testing.T) {
	h := newMulti(t, menuKeyServer(), nil)
	h.m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	h.until("Beta")
	screen := plain(h.m.render())
	if strings.Contains(screen, "Queue") || !strings.Contains(screen, "S › P") {
		t.Fatalf("menu column at 100 cells, or no app title:\n%s", screen)
	}
	if !strings.Contains(screen, "m menu") {
		t.Fatalf("key bar does not offer m:\n%s", screen)
	}
	h.key("m")
	// The menu page loads apart from the screen; wait until it shows.
	screen = plain(h.until("Queue"))
	if h.m.focus != menuID || !strings.Contains(screen, "Queue") || !strings.Contains(screen, "esc close") {
		t.Fatalf("m: focus %q\n%s", h.m.focus, screen)
	}
	h.key("esc")
	if h.m.focus != "" || strings.Contains(plain(h.m.render()), "Queue") {
		t.Fatalf("esc left focus %q", h.m.focus)
	}
	// m, then an entry: the screen changes and the box closes.
	h.key("m")
	h.key("j")
	h.key("enter")
	h.until("Queue row")
	if h.m.focus != "" || h.m.top().sess.Path() != "/q" {
		t.Fatalf("entry: focus %q, top %q", h.m.focus, h.m.top().sess.Path())
	}
	// esc on the first screen opens the menu box; m closes it.
	h.key("esc")
	if h.m.focus != menuID {
		t.Fatalf("esc on the first screen: focus %q", h.m.focus)
	}
	h.key("m")
	if h.m.focus != "" {
		t.Fatalf("m again: focus %q", h.m.focus)
	}

	h.m.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	if screen := plain(h.m.render()); !strings.Contains(screen, "Queue") || strings.Contains(screen, "m menu") {
		t.Fatalf("no menu column at 160 cells:\n%s", screen)
	}
}

// ] opens again the screen the user left with back. Other navigation
// clears what forward remembers, and a task is never replayed.
func TestBackAndForward(t *testing.T) {
	h := newMulti(t, menuKeyServer(), nil)
	h.until("Beta")
	top := func() string { return h.m.top().sess.Path() }
	h.key("enter")
	h.until("Row a1")
	h.key("esc")
	if top() != "/p" || strings.Join(h.m.forward, ",") != "/e/a" {
		t.Fatalf("back: top %q, forward %v", top(), h.m.forward)
	}
	if !strings.Contains(plain(h.m.render()), "] forward") {
		t.Fatalf("key bar does not offer forward:\n%s", plain(h.m.render()))
	}
	h.key("]")
	h.until("Row a1")
	if top() != "/e/a" || len(h.m.stack) != 2 || len(h.m.forward) != 0 {
		t.Fatalf("forward: top %q, stack %d, forward %v", top(), len(h.m.stack), h.m.forward)
	}
	// [ is back too.
	h.key("[")
	if top() != "/p" || len(h.m.forward) != 1 {
		t.Fatalf("[: top %q, forward %v", top(), h.m.forward)
	}
	// Opening another screen clears forward.
	h.key("j")
	h.key("enter")
	h.until("Row b1")
	if len(h.m.forward) != 0 {
		t.Fatalf("new navigation kept forward %v", h.m.forward)
	}
	// A task closed with back is not offered forward.
	h.m.top().intent = halyard.IntentTask
	h.key("esc")
	if len(h.m.forward) != 0 {
		t.Fatalf("a task went to forward: %v", h.m.forward)
	}
	// Forward remembers at most maxForward screens.
	for range maxForward + 5 {
		h.m.push("/e/a", "")
	}
	for range maxForward + 5 {
		h.m.userBack()
	}
	if len(h.m.forward) != maxForward {
		t.Fatalf("forward holds %d", len(h.m.forward))
	}
}
