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
	// typeahead menus filter their items by what the user types; query
	// is the text typed so far.
	typeahead bool
	query     string
}

// shown returns the indexes of the items the menu shows: all of them, or
// in a type-ahead menu those whose label holds the query.
func (mn *menu) shown() []int {
	var out []int
	q := strings.ToLower(mn.query)
	for i, it := range mn.items {
		if q == "" || strings.Contains(strings.ToLower(it.label), q) {
			out = append(out, i)
		}
	}
	return out
}

// update handles a key. done is true when the menu closes; cmd is the
// chosen item's result.
func (mn *menu) update(m *model, k tea.KeyPressMsg) (done bool, cmd tea.Cmd) {
	key := k.String()
	if mn.typeahead {
		switch {
		case key == "backspace" && mn.query != "":
			r := []rune(mn.query)
			mn.query, mn.cur = string(r[:len(r)-1]), 0
			return false, nil
		case k.Text != "" && key != "enter" && key != "tab" && (key != "space" || mn.query != ""):
			if len([]rune(mn.query)) < 64 {
				mn.query += k.Text
			}
			mn.cur = 0
			return false, nil
		case key == "j" || key == "k" || key == "q":
			return false, nil
		}
	}
	shown := mn.shown()
	switch key {
	case "esc", "q", "backspace":
		if mn.cancel != nil {
			return true, mn.cancel(m)
		}
		return true, nil
	case "up", "k", "shift+tab":
		if len(shown) > 0 {
			mn.cur = (mn.cur - 1 + len(shown)) % len(shown)
		}
	case "down", "j", "tab":
		if len(shown) > 0 {
			mn.cur = (mn.cur + 1) % len(shown)
		}
	case "enter", "space":
		if mn.cur >= len(shown) {
			return false, nil
		}
		return true, mn.items[shown[mn.cur]].run(m)
	default:
		for _, it := range mn.items {
			if it.key != "" && it.key == key {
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
	if mn.typeahead {
		sb.WriteString(Styles.Key.Render("/ ") + Line(mn.query) + Styles.Dim.Render("▏") + "\n")
	}
	shown := mn.shown()
	if len(shown) == 0 {
		sb.WriteString(Styles.Dim.Render(T("  No matches.")) + "\n")
	}
	// Draw a window of items around the cursor.
	const window = 15
	first := max(0, min(mn.cur-window/2, len(shown)-window))
	if first > 0 {
		sb.WriteString(Styles.Dim.Render(T("  ↑ more")) + "\n")
	}
	for j := first; j < min(len(shown), first+window); j++ {
		it := mn.items[shown[j]]
		line := clip(it.label, 256)
		if it.decline {
			line = Styles.Problem.Render(line)
		}
		if it.key != "" {
			line += " " + Styles.Key.Render("["+it.key+"]")
		}
		if j == mn.cur {
			line = Styles.Marker.Render("› ") + line
			if it.help != "" {
				line += "\n    " + Styles.Dim.Render(it.help)
			}
		} else {
			line = "  " + line
		}
		sb.WriteString(line + "\n")
	}
	if first+window < len(shown) {
		sb.WriteString(Styles.Dim.Render(T("  ↓ more")) + "\n")
	}
	if mn.typeahead {
		sb.WriteString(Styles.Dim.Render(T("type to filter · ↑/↓ move · enter choose · esc cancel")))
	} else {
		sb.WriteString(Styles.Dim.Render(T("enter choose · esc cancel")))
	}
	return Styles.Box.Width(min(width, max(40, width/2))).Render(sb.String())
}
