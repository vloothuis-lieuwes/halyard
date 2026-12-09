package tui

import (
	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// menuOf is the menu an action belongs to (vocabulary: action
// props.menu), cleaned, or "".
func menuOf(a *halyard.Action) string {
	s, _ := a.Props["menu"].(string)
	return Line(clip(s, 128))
}

// grouped makes menu items of actions on subject. Actions that share a
// menu become one item, at the place of the first, that opens a menu of
// them in page order. Their keys still run them directly. The group's
// actions follow it as nested items, "Name › Label", which a menu shows
// only while it filters.
func (m *model) grouped(pv *pageView, actions []*halyard.Action, subject string) []menuItem {
	return groupItems(pv, actions, subject)
}

// groupItems is grouped without a model, so the toolbar can repeat it.
func groupItems(pv *pageView, actions []*halyard.Action, subject string) []menuItem {
	var items []menuItem
	done := map[string]bool{}
	for _, a := range actions {
		name := menuOf(a)
		if name == "" {
			items = append(items, itemFor(pv, a, subject))
			continue
		}
		if done[name] {
			continue
		}
		done[name] = true
		var sub []menuItem
		for _, b := range actions {
			if menuOf(b) == name {
				sub = append(sub, itemFor(pv, b, subject))
			}
		}
		mn := actionsMenu(name, sub)
		items = append(items, menuItem{label: name + " ▸", run: func(*model) tea.Cmd {
			return func() tea.Msg { return openMenuMsg{mn} }
		}})
		for _, it := range sub {
			it.label, it.nested = name+" › "+it.label, true
			items = append(items, it)
		}
	}
	return items
}
