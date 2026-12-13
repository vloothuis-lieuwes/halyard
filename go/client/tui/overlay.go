package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// overlay draws box over bg, a block of width by height cells, with the
// box's top left corner at row top and column left. The page behind is
// drawn dim and without its styles, so the box stands out and the user
// still sees what it acts on. bg is text the app drew from cleaned page
// text; each line is still stripped, cleaned and cut to width, so
// nothing else is printed.
func overlay(bg, box string, width, height, top, left int) string {
	lines := strings.Split(bg, "\n")
	for len(lines) < height {
		lines = append(lines, "")
	}
	lines = lines[:height]
	for i, l := range lines {
		// Without its colour a placeholder would name another image.
		plain := ansi.Truncate(Line(hidePlaceholders(ansi.Strip(l))), width, "")
		if w := lipgloss.Width(plain); w < width {
			plain += strings.Repeat(" ", width-w)
		}
		lines[i] = plain
	}
	boxLines := strings.Split(box, "\n")
	boxW := lipgloss.Width(box)
	left = max(0, min(left, width-boxW))
	top = max(0, min(top, height-len(boxLines)))
	dim := func(s string) string {
		if s == "" {
			return ""
		}
		return Styles.Dim.Render(s)
	}
	for i, l := range lines {
		j := i - top
		if j < 0 || j >= len(boxLines) {
			lines[i] = dim(l)
			continue
		}
		b := boxLines[j]
		if w := lipgloss.Width(b); w < boxW {
			b += strings.Repeat(" ", boxW-w)
		}
		lines[i] = dim(ansi.Truncate(l, left, "")) + b + dim(ansi.TruncateLeft(l, left+boxW, ""))
	}
	return strings.Join(lines, "\n")
}
