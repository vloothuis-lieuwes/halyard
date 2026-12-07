package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// wrapRow wraps each line of s to width cells and returns at most max
// lines. The rest of a wrapped line starts two cells further in than the
// line, so a long field value stays under its own label instead of
// falling back to the row's left edge.
func wrapRow(s string, width, max int) []string {
	var out []string
	for l := range strings.SplitSeq(s, "\n") {
		if len(out) >= max {
			break
		}
		if lipgloss.Width(l) <= width {
			out = append(out, l)
			continue
		}
		out = append(out, hang(l, width)...)
	}
	if len(out) > max {
		out = out[:max]
	}
	return out
}

// hang wraps line l, wider than width, with the rest of its lines two
// cells further in than its leading spaces.
func hang(l string, width int) []string {
	body := strings.TrimLeft(l, " ")
	lead := len(l) - len(body)
	ind := lead + 2
	if ind > width/2 {
		lead, ind, body = 0, 0, l
	}
	lines := strings.Split(lipgloss.Wrap(body, width-ind, " "), "\n")
	pre := strings.Repeat(" ", ind)
	for i, x := range lines {
		if i == 0 {
			lines[i] = l[:lead] + x
		} else {
			lines[i] = pre + strings.TrimLeft(x, " ")
		}
	}
	return lines
}
