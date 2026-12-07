package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

type menuItem struct {
	label, key, help string
	decline          bool
	run              func(m *model) tea.Cmd
}

// menu is a modal list of choices.
type menu struct {
	title string
	// body is text shown in full under the title, wrapped to the box. It
	// must be clean already.
	body  string
	items []menuItem
	cur   int
	// cancel, if set, runs when the menu closes without a choice.
	cancel func(m *model) tea.Cmd
}

// update handles a key. done is true when the menu closes; cmd is the
// chosen item's result.
func (mn *menu) update(m *model, k tea.KeyPressMsg) (done bool, cmd tea.Cmd) {
	switch k.String() {
	case "esc", "q", "backspace":
		if mn.cancel != nil {
			return true, mn.cancel(m)
		}
		return true, nil
	case "up", "k", "shift+tab":
		mn.cur = (mn.cur - 1 + len(mn.items)) % len(mn.items)
	case "down", "j", "tab":
		mn.cur = (mn.cur + 1) % len(mn.items)
	case "enter", "space":
		return true, mn.items[mn.cur].run(m)
	default:
		for _, it := range mn.items {
			if it.key != "" && it.key == k.String() {
				return true, it.run(m)
			}
		}
	}
	return false, nil
}

func (mn *menu) view(width int) string {
	var sb strings.Builder
	sb.WriteString(Styles.Title.Render(Line(clip(mn.title, 256))) + "\n")
	if mn.body != "" {
		sb.WriteString(mn.body + "\n\n")
	}
	// Draw a window of items around the cursor.
	const window = 15
	first := max(0, min(mn.cur-window/2, len(mn.items)-window))
	if first > 0 {
		sb.WriteString(Styles.Dim.Render(T("  ↑ more")) + "\n")
	}
	for i := first; i < min(len(mn.items), first+window); i++ {
		it := mn.items[i]
		line := clip(it.label, 256)
		if it.decline {
			line = Styles.Problem.Render(line)
		}
		if it.key != "" {
			line += " " + Styles.Key.Render("["+it.key+"]")
		}
		if i == mn.cur {
			line = Styles.Marker.Render("› ") + line
			if it.help != "" {
				line += "\n    " + Styles.Dim.Render(it.help)
			}
		} else {
			line = "  " + line
		}
		sb.WriteString(line + "\n")
	}
	if first+window < len(mn.items) {
		sb.WriteString(Styles.Dim.Render(T("  ↓ more")) + "\n")
	}
	sb.WriteString(Styles.Dim.Render(T("enter choose · esc cancel")))
	return Styles.Box.Width(min(width, max(40, width/2))).Render(sb.String())
}
