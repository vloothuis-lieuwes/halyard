package tui

import (
	"context"
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// maxSubjects is the most blocks a bulk submit names (spec 6.8).
const maxSubjects = 500

// findBulk reports whether the page has a bulk action (spec 6.8).
func findBulk(pv *pageView) bool {
	return slices.ContainsFunc(pv.page.Actions, func(a halyard.Action) bool {
		return a.Many && a.Submit && a.Scope.Level == halyard.LevelBlock
	})
}

// hasBulk reports whether the page has a bulk action.
func (pv *pageView) hasBulk() bool { return pv.page != nil && pv.bulk }

// toggleMark adds the selected block to the bulk selection, or removes it.
func (m *model) toggleMark(pv *pageView) {
	if !pv.hasBulk() {
		return
	}
	r, ok := pv.selected()
	if !ok || r.block == nil {
		return
	}
	if pv.marked == nil {
		pv.marked = map[string]bool{}
	}
	switch {
	case pv.marked[r.block.ID]:
		delete(pv.marked, r.block.ID)
	case len(pv.marked) >= maxSubjects:
		m.setError(fmt.Sprintf("At most %d can be selected.", maxSubjects))
		return
	default:
		pv.marked[r.block.ID] = true
	}
	pv.drawn = map[drawKey][]string{}
	if pv.lens == nil {
		m.move(pv, 1)
	}
}

// markedIDs returns the marked blocks in page order.
func (pv *pageView) markedIDs() []string {
	var ids []string
	for i := range pv.page.Blocks {
		if id := pv.page.Blocks[i].ID; pv.marked[id] {
			ids = append(ids, id)
		}
	}
	return ids
}

// bulkMenu offers the bulk actions that apply to every marked block.
func (m *model) bulkMenu(pv *pageView) {
	ids := pv.markedIDs()
	if len(ids) == 0 {
		return
	}
	var items []menuItem
	for _, a := range pv.res.BlockActions(ids[0]) {
		if !a.Many || !a.Submit {
			continue
		}
		all := true
		for _, id := range ids[1:] {
			if !slices.ContainsFunc(pv.res.BlockActions(id), func(x *halyard.Action) bool { return x.ID == a.ID }) {
				all = false
				break
			}
		}
		if !all {
			continue
		}
		it := m.itemFor(pv, a, "")
		it.label = fmt.Sprintf("%s (%d)", a.Label, len(ids))
		it.run = func(m *model) tea.Cmd { return m.askBulk(pv, a, ids) }
		items = append(items, it)
	}
	if len(items) == 0 {
		m.setInfo("No action applies to all selected.")
		return
	}
	m.menu = &menu{title: fmt.Sprintf("%d selected", len(ids)), items: items}
}

// askBulk shows the action's form, or a confirmation for a decline
// action, then submits it for ids.
func (m *model) askBulk(pv *pageView, a *halyard.Action, ids []string) tea.Cmd {
	raw := rawAction(pv, a)
	if len(raw.Form) > 0 {
		f := newForm(a.Label, raw.Form, m.width, func(m *model, values map[string]any) tea.Cmd {
			return m.bulkSubmit(pv, a, ids, values)
		})
		return func() tea.Msg { return openFormMsg{f} }
	}
	if a.Weight == "decline" {
		mn := &menu{title: fmt.Sprintf("%s %d?", a.Label, len(ids)), items: []menuItem{
			{label: "Cancel", run: func(*model) tea.Cmd { return nil }},
			{label: a.Label, decline: true, run: func(m *model) tea.Cmd { return m.bulkSubmit(pv, a, ids, nil) }},
		}}
		return func() tea.Msg { return openMenuMsg{mn} }
	}
	return m.bulkSubmit(pv, a, ids, nil)
}

// bulkSubmit sends a with subjects (spec 6.8). It shows no optimistic
// change: the page changes when the outcome's frame arrives.
func (m *model) bulkSubmit(pv *pageView, a *halyard.Action, ids []string, values map[string]any) tea.Cmd {
	raw := rawAction(pv, a)
	from := pv.snap.Confirmed
	if from == nil {
		return nil
	}
	m.setInfo(fmt.Sprintf("%s (%d)…", a.Label, len(ids)))
	return func() tea.Msg {
		sub := halyard.Submit{Path: from.Path, Position: from.Position, Action: raw.ID, Subjects: ids, Values: values}
		out, err := m.c.Submit(m.ctx, &sub)
		if err == nil && out.Outcome == halyard.Stored {
			f := out.Frame
			if f == nil {
				f = &halyard.Frame{Position: from.Position, Reload: true}
			}
			if aerr := pv.sess.Apply(context.WithoutCancel(m.ctx), f); aerr != nil {
				err = aerr
			}
		}
		return submittedMsg{pv: pv, action: raw, out: out, err: err, bulk: true}
	}
}

// bulkProblem describes the first problem of a refused bulk submit, which
// the session does not hold.
func bulkProblem(msg submittedMsg) string {
	if !msg.bulk || msg.out == nil || len(msg.out.Refused) == 0 {
		return ""
	}
	p := cleanProblems(msg.out.Refused[:1])[0]
	name := ""
	if msg.pv.names != nil {
		if n, ok := msg.pv.names[p.Subject]; ok {
			name = n + ": "
		}
	}
	return " " + name + Line(clip(problemText(p), 512))
}
