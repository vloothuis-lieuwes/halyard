package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

type menuItem struct {
	label, key, help string
	// detail is shown dim after the label. It must be clean already.
	detail  string
	decline bool
	// nested items belong to a group item before them; a menu shows
	// them, with the group's name, only while it filters.
	nested bool
	run    func(m *model) tea.Cmd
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
	// slash menus become type-ahead when the user presses "/"; until
	// then j/k move and item keys run items.
	slash bool
	// remote menus show their items as given: the server matched them.
	remote bool
	// onQuery, if set, runs when the query of a type-ahead menu changes.
	onQuery func(m *model, q string) tea.Cmd
	// status is a dim line under the items, such as "Searching…".
	status string
	// moved is when a change of the query last moved the cursor, so
	// enter on a danger item that just landed under it waits (spec
	// 6.1.4).
	moved time.Time
}

// picker returns a menu of items that "/" filters, with the cursor on the
// first item that is not a danger.
func picker(title string, items []menuItem) *menu {
	mn := &menu{title: title, items: items, slash: true}
	mn.settle()
	return mn
}

// settle puts the cursor on the first shown item that is not a danger,
// else the first.
func (mn *menu) settle() {
	mn.cur = 0
	for j, i := range mn.shown() {
		if !mn.items[i].decline {
			mn.cur = j
			return
		}
	}
}

// shown returns the indexes of the items the menu shows: all of them, or
// in a type-ahead menu those whose label holds the query.
func (mn *menu) shown() []int {
	var out []int
	q := strings.ToLower(mn.query)
	for i, it := range mn.items {
		if it.nested && q == "" {
			continue
		}
		if q == "" || mn.remote || strings.Contains(strings.ToLower(it.label), q) {
			out = append(out, i)
		}
	}
	return out
}

// update handles a key. done is true when the menu closes; cmd is the
// chosen item's result.
func (mn *menu) update(m *model, k tea.KeyPressMsg) (done bool, cmd tea.Cmd) {
	key := k.String()
	if mn.slash && !mn.typeahead && key == "/" {
		mn.typeahead = true
		return false, nil
	}
	if mn.typeahead {
		switch {
		case key == "backspace" && mn.query != "":
			r := []rune(mn.query)
			return false, mn.typed(m, string(r[:len(r)-1]))
		case k.Text != "" && key != "enter" && key != "tab" && (key != "space" || mn.query != ""):
			q := mn.query
			if len([]rune(q)) < 64 {
				q += k.Text
			}
			return false, mn.typed(m, q)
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
		it := mn.items[shown[mn.cur]]
		if mn.typeahead && it.decline && time.Since(mn.moved) < dangerDelay {
			mn.moved = time.Time{}
			m.setInfo(fmt.Sprintf(T("%s just came under the cursor; press enter again to run it."), it.label))
			return false, nil
		}
		return true, it.run(m)
	default:
		for _, it := range mn.items {
			if it.key != "" && it.key == key {
				return true, it.run(m)
			}
		}
	}
	return false, nil
}

// typed sets the query of a type-ahead menu to q.
func (mn *menu) typed(m *model, q string) tea.Cmd {
	mn.query = q
	mn.settle()
	mn.moved = time.Now()
	if mn.onQuery != nil {
		return mn.onQuery(m, q)
	}
	return nil
}

func (mn *menu) view(width int) string {
	var sb strings.Builder
	sb.WriteString(Styles.Title.Render(Line(clip(mn.title, 256))) + "\n")
	if mn.body != "" {
		sb.WriteString(mn.body + "\n\n")
	}
	if mn.typeahead {
		prompt := "/ "
		if mn.remote {
			prompt = ": "
		}
		sb.WriteString(Styles.Key.Render(prompt) + Line(mn.query) + Styles.Dim.Render("▏") + "\n")
	}
	shown := mn.shown()
	if len(shown) == 0 && mn.status == "" {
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
		if it.detail != "" {
			line += "  " + Styles.Dim.Render(clip(it.detail, 128))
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
	if mn.status != "" {
		sb.WriteString(Styles.Dim.Render("  "+mn.status) + "\n")
	}
	if mn.typeahead {
		sb.WriteString(Styles.Dim.Render(T("type to filter · ↑/↓ move · enter choose · esc cancel")))
	} else if mn.slash {
		sb.WriteString(Styles.Dim.Render(T("enter choose · / filter · esc cancel")))
	} else {
		sb.WriteString(Styles.Dim.Render(T("enter choose · esc cancel")))
	}
	return Styles.Box.Width(min(width, max(40, width/2))).Render(sb.String())
}
