package tui

import (
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
)

// The help is a view of its own: it scrolls with the movement keys and
// closes with any other key. It lists the keys of the focused pane first,
// then the app's keys, then the menu keys.

// helpKey handles key k while the help is open.
func (m *model) helpKey(k string) {
	page := max(1, m.helpH-1)
	switch k {
	case "j", "down":
		m.helpTop++
	case "k", "up":
		m.helpTop--
	case "pgdown", "space", "ctrl+d", "ctrl+f":
		m.helpTop += page
	case "pgup", "ctrl+u":
		m.helpTop -= page
	case "g", "home":
		m.helpTop = 0
	case "G", "end":
		m.helpTop = 1 << 20
	default:
		m.help, m.helpTop = false, 0
	}
	m.helpTop = max(0, m.helpTop)
}

// openHelp opens the help at its top, with the keys of the focused pane.
func (m *model) openHelp() {
	m.paneHints = nil
	for _, h := range m.keyHints() {
		if h.key != "" && h.key != "tab" && h.key != "q" {
			m.paneHints = append(m.paneHints, h)
		}
	}
	m.help, m.helpTop = true, 0
}

// helpView draws the help in width by height cells, from helpTop.
func (m *model) helpView(width, height int) string {
	var lines []string
	if len(m.paneHints) > 0 {
		lines = append(lines, Styles.Label.Render(T("This pane")))
		for _, h := range m.paneHints {
			lines = append(lines, helpLines(helpRow(clip(h.key, 32), clip(h.label, 256)), width)...)
		}
		lines = append(lines, "")
	}
	head := len(lines)
	for l := range strings.SplitSeq(T(helpText)+m.menuKeysHelp(), "\n") {
		lines = append(lines, helpLines(l, width)...)
	}
	// The help text's first line is its heading.
	if head < len(lines) {
		lines[head] = Styles.Label.Render(lines[head])
	}
	m.helpH = height
	top := min(m.helpTop, max(0, len(lines)-height))
	m.helpTop = top
	end := min(len(lines), top+height)
	shown := lines[top:end]
	if end < len(lines) && len(shown) > 0 {
		shown[len(shown)-1] = Styles.Dim.Render(T("↓ more"))
	}
	return strings.Join(shown, "\n")
}

// helpRow lays out one key and what it does like the help text does.
func helpRow(key, label string) string {
	pad := max(2, 13-lipgloss.Width(key))
	return "  " + key + strings.Repeat(" ", pad) + label
}

// helpKeyCol matches a help line with a key column: two spaces, the keys,
// two or more spaces, then what they do.
var helpKeyCol = regexp.MustCompile(`^(  \S.*?\s{2,})(\S.*)$`)

// helpLines wraps help line l to width; the rest of a wrapped line starts
// under the description, not under the key.
func helpLines(l string, width int) []string {
	if lipgloss.Width(l) <= width {
		return []string{l}
	}
	ind := 0
	body := l
	if g := helpKeyCol.FindStringSubmatch(l); g != nil && lipgloss.Width(g[1]) < width/2 {
		ind, body = lipgloss.Width(g[1]), g[2]
	} else if t := strings.TrimLeft(l, " "); len(l)-len(t) < width/2 {
		ind, body = len(l)-len(t), t
	}
	out := strings.Split(lipgloss.Wrap(body, width-ind, " "), "\n")
	for i, x := range out {
		if i == 0 && ind > 0 && body != l {
			out[i] = l[:len(l)-len(body)] + x
			continue
		}
		out[i] = strings.Repeat(" ", ind) + strings.TrimLeft(x, " ")
	}
	return out
}
