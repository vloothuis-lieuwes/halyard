package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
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
	// back, if set, runs on backspace instead of cancel, such as going
	// to the parent folder in the file browser.
	back func(m *model) tea.Cmd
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
	case "backspace":
		if mn.back != nil {
			return true, mn.back(m)
		}
		if mn.cancel != nil {
			return true, mn.cancel(m)
		}
		return true, nil
	case "esc", "q":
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

// view draws the menu as a box for a pane width cells wide. Each item
// takes one line: its label, cut with "…" when long, and its detail dim
// at the right when there is room. The keys are in the key bar (hints).
func (mn *menu) view(width int) string {
	shown := mn.shown()
	want := lipgloss.Width(Line(clip(mn.title, 256)))
	for _, i := range shown {
		it := mn.items[i]
		w := 2 + lipgloss.Width(clip(it.label, 72))
		if it.detail != "" {
			w += 2 + lipgloss.Width(clip(it.detail, 72))
		}
		if it.key != "" {
			w += 3 + lipgloss.Width(clip(it.key, 16))
		}
		want = max(want, w)
	}
	boxW := min(width, max(40, min(72, want+4)))
	inner := max(10, boxW-4)
	var sb strings.Builder
	sb.WriteString(Styles.Title.Render(ansi.Truncate(Line(clip(mn.title, 256)), inner, "…")) + "\n")
	if mn.body != "" {
		sb.WriteString(lipgloss.Wrap(mn.body, inner, " ") + "\n\n")
	}
	if mn.typeahead {
		prompt := "/ "
		if mn.remote {
			prompt = ": "
		}
		q := ansi.TruncateLeft(Line(mn.query), max(0, lipgloss.Width(Line(mn.query))-(inner-3)), "…")
		sb.WriteString(Styles.Key.Render(prompt) + q + Styles.Dim.Render("▏") + "\n")
	}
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
		sb.WriteString(mn.itemLine(it, j == mn.cur, inner) + "\n")
		if j == mn.cur && it.help != "" {
			sb.WriteString("    " + Styles.Dim.Render(ansi.Truncate(it.help, inner-4, "…")) + "\n")
		}
	}
	if first+window < len(shown) {
		sb.WriteString(Styles.Dim.Render(T("  ↓ more")) + "\n")
	}
	if mn.status != "" {
		sb.WriteString(Styles.Dim.Render(ansi.Truncate("  "+mn.status, inner, "…")) + "\n")
	}
	return Styles.Box.Width(boxW).Render(strings.TrimSuffix(sb.String(), "\n"))
}

// itemLine draws item it on one line of inner cells.
func (mn *menu) itemLine(it menuItem, cur bool, inner int) string {
	avail := inner - 2
	key := ""
	if it.key != "" {
		key = " " + Styles.Key.Render("["+clip(it.key, 16)+"]")
	}
	avail -= lipgloss.Width(key)
	label := clip(it.label, 256)
	detail := clip(it.detail, 128)
	lw := lipgloss.Width(label)
	dw := 0
	if detail != "" {
		dw = lipgloss.Width(detail)
		// The detail gives way to the label, down to a short form.
		if lw+2+dw > avail {
			dw = max(0, min(dw, avail-lw-2))
			if dw < 6 {
				dw = 0
			}
		}
	}
	lw = min(lw, avail-dw-btoi(dw > 0)*2)
	line := ansi.Truncate(label, max(1, lw), "…")
	if it.decline {
		line = Styles.Problem.Render(line)
	}
	if dw > 0 {
		gap := max(2, avail-lipgloss.Width(ansi.Strip(line))-dw)
		line += strings.Repeat(" ", gap) + Styles.Dim.Render(ansi.Truncate(detail, dw, "…"))
	}
	line += key
	if cur {
		return Styles.Marker.Render("› ") + line
	}
	return "  " + line
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// hints are the keys of the menu, for the key bar.
func (mn *menu) hints() []hint {
	if mn.back != nil && !mn.typeahead {
		return []hint{{key: "enter", label: T("choose")}, {key: "/", label: T("filter")}, {key: "backspace", label: T("up")}, {key: "esc", label: T("cancel")}}
	}
	switch {
	case mn.typeahead:
		return []hint{{label: T("type to filter")}, {key: "↑/↓", label: T("move")}, {key: "enter", label: T("choose")}, {key: "esc", label: T("cancel")}}
	case mn.slash:
		return []hint{{key: "enter", label: T("choose")}, {key: "/", label: T("filter")}, {key: "esc", label: T("cancel")}}
	}
	return []hint{{key: "enter", label: T("choose")}, {key: "esc", label: T("cancel")}}
}
