package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/session"
)

// findBulk reports whether the page has a bulk action (spec 6.8).
func findBulk(pv *pageView) bool {
	for i := range pv.page.Actions {
		if halyard.IsBulk(&pv.page.Actions[i]) {
			return true
		}
	}
	return false
}

// hasBulk reports whether the page has a bulk action.
func (pv *pageView) hasBulk() bool { return pv.page != nil && pv.bulk }

// toggleMark adds the selected block to the bulk selection, or removes
// it. Only a selectable block of the selection's group key is added (spec
// 6.8).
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
	key, selectable := pv.res.SelectKey(r.block.ID)
	switch {
	case pv.marked[r.block.ID]:
		delete(pv.marked, r.block.ID)
	case !selectable:
		m.setError("No bulk action applies to this item.")
		return
	case len(pv.marked) > 0 && key != pv.markKey:
		m.setError("This item cannot be selected with the others.")
		return
	case len(pv.marked) >= halyard.MaxSubjects:
		m.setError(fmt.Sprintf("At most %d can be selected.", halyard.MaxSubjects))
		return
	default:
		if len(pv.marked) == 0 {
			pv.markKey = key
		}
		pv.marked[r.block.ID] = true
	}
	pv.drawn = map[drawKey][]string{}
	if pv.lens == nil {
		m.move(pv, 1)
	}
}

// pruneMarks removes from the selection the blocks that left the page,
// are no longer selectable, or have another group key (spec 6.8).
func (pv *pageView) pruneMarks(res *halyard.Resolver) {
	for id := range pv.marked {
		if key, ok := res.SelectKey(id); !ok || key != pv.markKey {
			delete(pv.marked, id)
		}
	}
}

// unmarkDone removes from the selection the sent subjects that have no
// warning after a stored bulk submit (spec 6.8).
func (pv *pageView) unmarkDone(sent []string, warnings []halyard.Problem) {
	warned := map[string]bool{}
	for _, w := range warnings {
		warned[w.Subject] = true
	}
	for _, id := range sent {
		if !warned[id] {
			delete(pv.marked, id)
		}
	}
	pv.drawn = map[drawKey][]string{}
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

// bulkMenu offers the bulk actions that apply to at least one marked
// block, each with its count when not all apply (spec 6.8). A bulk drop
// asks for a drop zone next.
func (m *model) bulkMenu(pv *pageView) {
	ids := pv.markedIDs()
	if len(ids) == 0 {
		return
	}
	var items []menuItem
	for _, ap := range pv.res.BulkActions(ids) {
		a, subs := ap.Action, ap.Subjects
		it := m.itemFor(pv, a, "")
		it.label = bulkLabel(a.Label, len(subs), len(ids))
		if halyard.IsDrop(a) {
			it.run = func(m *model) tea.Cmd { return m.zoneMenu(pv, a, ids) }
		} else {
			it.run = func(m *model) tea.Cmd { return m.askBulk(pv, a, subs, "") }
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		m.setInfo("No action applies to the selection.")
		return
	}
	m.menu = &menu{title: fmt.Sprintf("%d selected", len(ids)), items: items}
}

// zoneMenu asks for the drop zone of bulk drop a, among the zones at least
// one marked block may drop on (spec 6.8).
func (m *model) zoneMenu(pv *pageView, a *halyard.Action, ids []string) tea.Cmd {
	var items []menuItem
	for _, z := range pv.res.DropZones(a.ID, ids) {
		label := z.Target
		if mk := pv.markupByID[z.Target]; mk != nil && mk.Label != "" {
			label = mk.Label
		}
		subs, target := z.Subjects, z.Target
		items = append(items, menuItem{label: bulkLabel(Line(label), len(subs), len(ids)),
			run: func(m *model) tea.Cmd { return m.askBulk(pv, a, subs, target) }})
	}
	mn := &menu{title: a.Label, items: items}
	return func() tea.Msg { return openMenuMsg{mn} }
}

// bulkLabel is label with the count of subjects, and the size of the
// selection when not all apply.
func bulkLabel(label string, n, of int) string {
	if n == of {
		return fmt.Sprintf("%s (%d)", label, n)
	}
	return fmt.Sprintf("%s (%d of %d)", label, n, of)
}

// askBulk shows the action's form, or a confirmation for a decline
// action, then submits it for ids.
func (m *model) askBulk(pv *pageView, a *halyard.Action, ids []string, target string) tea.Cmd {
	raw := rawAction(pv, a)
	if len(raw.Form) > 0 {
		f := newForm(a.Label, raw.Form, m.width, func(m *model, values map[string]any) tea.Cmd {
			return m.bulkSubmit(pv, a, ids, target, values)
		})
		return func() tea.Msg { return openFormMsg{f} }
	}
	if a.Weight == "decline" {
		mn := &menu{title: fmt.Sprintf("%s %d?", a.Label, len(ids)), items: []menuItem{
			{label: "Cancel", run: func(*model) tea.Cmd { return nil }},
			{label: a.Label, decline: true, run: func(m *model) tea.Cmd { return m.bulkSubmit(pv, a, ids, target, nil) }},
		}}
		return func() tea.Msg { return openMenuMsg{mn} }
	}
	return m.bulkSubmit(pv, a, ids, target, nil)
}

// bulkSubmit sends a with subjects, and target for a bulk drop (spec 6.8).
func (m *model) bulkSubmit(pv *pageView, a *halyard.Action, ids []string, target string, values map[string]any) tea.Cmd {
	raw := rawAction(pv, a)
	from := pv.snap.Confirmed
	if from == nil {
		return nil
	}
	m.setInfo(fmt.Sprintf("%s (%d)…", a.Label, len(ids)))
	return func() tea.Msg {
		// Through the page's session, so the bulk submit takes its turn in
		// the client's queue (spec 7.3).
		out, err := pv.sess.Submit(m.ctx, raw, session.Performance{Subjects: ids, Target: target, Values: values})
		return submittedMsg{pv: pv, action: raw, out: out, err: err, bulk: true, subjects: ids}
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
