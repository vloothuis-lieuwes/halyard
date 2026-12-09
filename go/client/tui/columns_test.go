package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// columnsServer has a main page /p whose row action show opens /e/{id}
// in the trailing region peek, a menu, and an overlay region fly.
func columnsServer() *server {
	s := overlayServer()
	p := s.pages["/p"]
	peek := nav("peek", "/e/{id}")
	peek.Region, peek.Key = "peek", "o"
	p.Actions = append(p.Actions, peek)
	s.shell.Regions = append(s.shell.Regions, halyard.Region{ID: "peek", Type: "t.peek@1"})
	withMenu(s, testEntry{label: "Navigation entry", path: "/p"})
	return s
}

func TestColumnsFitTheTerminal(t *testing.T) {
	h := newMulti(t, columnsServer(), overlayRenderers())
	h.until("Gamma")
	h.key("o")
	h.until("Row a1")
	h.key("s")
	h.wait(func() bool { return h.m.regionByID("fly").pv != nil && h.m.regionByID("fly").pv.page != nil })
	for _, w := range []int{100, 120, 160, 200} {
		h.m.Update(tea.WindowSizeMsg{Width: w, Height: 30})
		out := h.m.render()
		for i, line := range strings.Split(out, "\n") {
			if lw := lipgloss.Width(line); lw > w {
				t.Fatalf("width %d: line %d is %d cells:\n%s", w, i, lw, out)
			}
		}
	}
}

func TestMenuStepsAsideForSideColumns(t *testing.T) {
	h := newMulti(t, columnsServer(), overlayRenderers())
	h.until("Gamma")
	h.until("Navigation entry")
	h.m.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	if !strings.Contains(h.m.render(), "Navigation entry") {
		t.Fatalf("menu hidden without side columns:\n%s", h.m.render())
	}
	h.key("o")
	h.until("Row a1")
	h.key("s")
	h.wait(func() bool { return h.m.regionByID("fly").pv != nil && h.m.regionByID("fly").pv.page != nil })
	out := h.m.render()
	if strings.Contains(out, "Navigation entry") {
		t.Fatalf("menu still drawn beside two side columns:\n%s", out)
	}
	if !strings.Contains(out, "Gamma") {
		t.Fatalf("main column lost:\n%s", out)
	}
	// With the keyboard, the menu comes back.
	h.m.focus = menuID
	if !strings.Contains(h.m.render(), "Navigation entry") {
		t.Fatalf("focused menu hidden:\n%s", h.m.render())
	}
}

// A box opened from a region, such as the download box, takes the keys
// there: esc closes the box, not the region's page.
func TestRegionFormTakesKeys(t *testing.T) {
	h := newMulti(t, columnsServer(), overlayRenderers())
	h.until("Gamma")
	h.key("o")
	h.until("Row a1")
	h.key("tab")
	rg := h.m.regionByID("peek")
	for h.m.focusedRegion() != rg {
		h.key("tab")
	}
	h.run(h.m.save("/files/a.txt", "a.txt"))
	h.wait(func() bool { return h.m.form != nil })
	if h.m.form == nil || !h.m.formFocused() {
		t.Fatalf("download box not open with the keys: form %v", h.m.form)
	}
	h.key("esc")
	if h.m.form != nil {
		t.Fatal("esc left the download box open")
	}
	if len(rg.paths) != 1 || h.m.focusedRegion() != rg {
		t.Fatalf("esc closed the region page: paths %v, focus %q", rg.paths, h.m.focus)
	}
	// A box of the main column waits while the region has the focus.
	h.m.focus = ""
	h.run(h.m.save("/files/a.txt", "a.txt"))
	h.wait(func() bool { return h.m.form != nil })
	h.m.focus = rg.entry.ID
	if h.m.formFocused() {
		t.Fatal("a main column box takes keys in a region")
	}
}

// In the flat layout, every line of a separator has its rule in the same
// cell.
func TestSeparatorsLineUp(t *testing.T) {
	h := newMulti(t, columnsServer(), overlayRenderers())
	h.m.flat = true
	h.until("Gamma")
	h.key("o")
	h.until("Row a1")
	h.key("s")
	h.wait(func() bool { return h.m.regionByID("fly").pv != nil && h.m.regionByID("fly").pv.page != nil })
	for _, w := range []int{120, 200} {
		h.m.Update(tea.WindowSizeMsg{Width: w, Height: 20})
		lines := strings.Split(h.m.render(), "\n")
		lines = lines[:len(lines)-1] // the key bar
		rules := func(l string) []int {
			var at []int
			for i, r := range []rune(plain(l)) {
				if r == '│' {
					at = append(at, i)
				}
			}
			return at
		}
		want := rules(lines[0])
		if len(want) < 2 {
			t.Fatalf("width %d: separators %v in %q", w, want, plain(lines[0]))
		}
		for i, l := range lines {
			if got := rules(l); !slices.Equal(got, want) {
				t.Fatalf("width %d: line %d has rules at %v, line 0 at %v:\n%s", w, i, got, want, plain(strings.Join(lines, "\n")))
			}
		}
	}
}
