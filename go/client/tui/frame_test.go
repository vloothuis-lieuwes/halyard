package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// In frames, every column is a box and the boxes fit the terminal.
func TestFramesFitTheTerminal(t *testing.T) {
	h := newMulti(t, columnsServer(), overlayRenderers())
	h.until("Gamma")
	h.key("o")
	h.until("Row a1")
	h.key("s")
	h.wait(func() bool { return h.m.regionByID("fly").pv != nil && h.m.regionByID("fly").pv.page != nil })
	for _, w := range []int{60, 90, 100, 120, 160, 200} {
		h.m.Update(tea.WindowSizeMsg{Width: w, Height: 30})
		out := h.m.render()
		lines := strings.Split(out, "\n")
		if len(lines) != 30 {
			t.Fatalf("width %d: %d lines:\n%s", w, len(lines), out)
		}
		for i, line := range lines {
			if lw := lipgloss.Width(line); lw > w {
				t.Fatalf("width %d: line %d is %d cells:\n%s", w, i, lw, out)
			}
		}
		if !strings.Contains(lines[0], "╭") {
			t.Fatalf("width %d: no frame:\n%s", w, out)
		}
	}
}
