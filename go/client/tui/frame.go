package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// frame draws body in a rounded box of width by height cells, with title
// set into the top edge and one blank cell either side of the body, so
// the body has width-4 cells. The border of the box that has the keyboard is
// in the accent colour; the others are dim. The body is cut to fit.
func frame(body, title string, width, height int, focused bool) string {
	if width < 6 || height < 2 {
		return body
	}
	st := Styles.Dim
	if focused {
		st = Styles.Marker
	}
	inW, inH := width-2, height-2
	label := ""
	if title != "" && inW > 4 {
		ts := Styles.Label
		if !focused {
			ts = Styles.Nav
		}
		label = " " + ts.Render(ansi.Truncate(Line(title), inW-3, "…")) + " "
	}
	top := st.Render("─") + label + st.Render(strings.Repeat("─", max(0, inW-1-lipgloss.Width(label))))
	bodyW := inW - 2
	lines := strings.Split(lipgloss.NewStyle().Width(bodyW).MaxWidth(bodyW).Height(inH).MaxHeight(inH).Render(body), "\n")
	var b strings.Builder
	b.WriteString(st.Render("╭") + top + st.Render("╮"))
	side := st.Render("│")
	for _, l := range lines[:min(len(lines), inH)] {
		if w := lipgloss.Width(l); w < bodyW {
			l += strings.Repeat(" ", bodyW-w)
		}
		b.WriteString("\n" + side + " " + l + " " + side)
	}
	b.WriteString("\n" + st.Render("╰"+strings.Repeat("─", inW)+"╯"))
	return b.String()
}

// framedRegions draws regions rs one above the other, each in its own
// frame, in width by height cells.
func (m *model) framedRegions(rs []*region, width, height int) string {
	n := len(rs)
	each := max(3, height/n)
	focused := m.focusedRegion()
	var parts []string
	for i, rg := range rs {
		h := each
		if i == n-1 {
			h = max(3, height-each*(n-1))
		}
		pv := drawn(rg.pv)
		title := ""
		if pv != nil && pv.page != nil {
			title = pv.page.Title
		}
		body := m.renderPage(pv, width-4, h-2)
		parts = append(parts, frame(body, title, width, h, rg == focused))
	}
	return strings.Join(parts, "\n")
}
