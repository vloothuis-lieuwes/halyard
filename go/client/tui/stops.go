package tui

import (
	"slices"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

// The cursor of a list stops only on rows the user can act on: form
// buttons, editable inputs, block controls ([BlockControl]), blocks with
// an action, a field action, a mark with actions, a link control or a bulk
// action that selects them, link rows that are controls ([LinkEnter]), and
// headers with actions of their own. Other rows are read by scrolling.

// isStop reports whether row r is a cursor stop.
func (pv *pageView) isStop(r row) bool {
	switch {
	case r.action != nil:
		return !pv.actionHidden(r.action)
	case r.link != nil:
		return r.ctl != nil
	case r.block != nil:
		b := r.block
		if fd := pv.fields[b.ID]; fd != nil {
			return !fd.in.Readonly && !fd.hidden
		}
		if b.Type == baseline.TypeInputV1 {
			return false
		}
		if pv.onBlock[b.ID] != nil {
			return true
		}
		if len(pv.controlOf(b).hints) > 0 || len(pv.actionsOf(r)) > 0 || pv.hasFieldActions(b) {
			return true
		}
		for _, mk := range halyard.Marks(b) {
			if len(pv.res.MarkActions(mk.ID)) > 0 {
				return true
			}
		}
		if pv.bulk {
			if _, ok := pv.res.SelectKey(b.ID); ok {
				return true
			}
		}
	case r.markup != nil:
		return len(pv.headerActions(r.markup)) > 0
	}
	return false
}

// stop reports whether row i is a cursor stop.
func (pv *pageView) stop(i int) bool { return i >= 0 && i < len(pv.stops) && pv.stops[i] }

func (pv *pageView) hasFieldActions(b *halyard.Block) bool {
	for _, f := range pv.page.Classes[b.Class].Edit {
		if len(pv.res.FieldActions(b.ID, f)) > 0 {
			return true
		}
	}
	return false
}

// headerActions returns the actions a header row offers: the markup's own
// actions, without form actions and without those its only child block
// already offers (the same action, or an open of the same page). A form
// whose only action is its single input's is no stop.
func (pv *pageView) headerActions(mk *halyard.Markup) []*halyard.Action {
	acts := pv.actionsOf(row{markup: mk})
	kids := pv.childBlocks[mk.ID]
	if len(kids) != 1 || len(acts) == 0 {
		return acts
	}
	var kidActs []*halyard.Action
	if fd := pv.fields[kids[0]]; fd != nil {
		kidActs = pv.formActions(pv.inputForm[kids[0]])
	} else if b := pv.blockByID[kids[0]]; b != nil {
		// Also those its control holds back now: the header must not show
		// them instead.
		kidActs = pv.blockActions(b.ID)
	}
	return slices.DeleteFunc(slices.Clone(acts), func(a *halyard.Action) bool {
		return slices.ContainsFunc(kidActs, func(k *halyard.Action) bool {
			return k.ID == a.ID || k.Kind == halyard.KindOpen && a.Kind == halyard.KindOpen && k.To != "" && k.To == a.To
		})
	})
}

// openAction is the first navigation action of row r, which enter runs.
func (pv *pageView) openAction(r row) *halyard.Action {
	if r.block != nil && pv.fields[r.block.ID] != nil {
		return nil
	}
	for _, a := range pv.rowActions(r) {
		if a.Kind == halyard.KindOpen && a.Scope.Level != halyard.LevelGesture {
			return a
		}
	}
	return nil
}

// rowActions returns the actions of r; a header's without duplicates.
func (pv *pageView) rowActions(r row) []*halyard.Action {
	if r.markup != nil {
		return pv.headerActions(r.markup)
	}
	return pv.actionsOf(r)
}

// soleAction is the action enter runs on r when r has no navigation
// action: its only action that is not a gesture, when that is a core open
// or submit and not of weight danger. A gesture is reached through its own
// key or the menu.
func (pv *pageView) soleAction(r row) *halyard.Action {
	var only *halyard.Action
	for _, a := range pv.rowActions(r) {
		if a.Scope.Level == halyard.LevelGesture {
			continue
		}
		if only != nil {
			return nil
		}
		only = a
	}
	if only == nil || isDanger(only) || only.Kind != halyard.KindSubmit && only.Kind != halyard.KindOpen {
		return nil
	}
	return only
}

// enterLabel says what enter does on the selection, for the footer, or ""
// when it does nothing.
func (pv *pageView) enterLabel() string {
	if pv.lens != nil || pv.res == nil {
		return T("open")
	}
	r, ok := pv.selected()
	switch {
	case ok && r.action != nil:
		return Line(clip(r.action.Label, 40))
	case ok && pv.selectedList() != nil:
		return pv.selectedList().takeLabel()
	case ok && r.block != nil && pv.fields[r.block.ID] != nil:
		return T("edit")
	case ok && r.ctl != nil:
		return r.ctl.label
	case ok && pv.openAction(r) != nil:
		return T("open")
	case ok && r.block != nil && pv.onBlock[r.block.ID] != nil:
		return pv.onBlock[r.block.ID].label
	case ok && pv.soleAction(r) != nil:
		return Line(clip(pv.soleAction(r).Label, 40))
	}
	for _, a := range pv.res.PageActions() {
		if a.Key == "enter" {
			return Line(clip(a.Label, 40))
		}
	}
	if ok {
		return T("actions")
	}
	return ""
}

// visible returns the first and last row fully on screen, as last drawn.
// Before the first draw every row counts as visible.
func (m *model) visible(pv *pageView) (first, last int) {
	if pv.viewH <= 0 {
		return 0, len(pv.rows) - 1
	}
	first = min(max(pv.top, 0), len(pv.rows)-1)
	h := 0
	last = first - 1
	for i := first; i < len(pv.rows); i++ {
		h += len(m.rowLines(pv, i, pv.viewW, pv.viewH))
		if h > pv.viewH {
			break
		}
		last = i
	}
	return first, last
}

// nextStop returns the next stop after row i in direction d, or -1.
func (pv *pageView) nextStop(i, d int) int {
	for j := i + d; j >= 0 && j < len(pv.rows); j += d {
		if pv.stop(j) {
			return j
		}
	}
	return -1
}

// move moves the selection to the next stop in direction d (1 or -1).
// When the rows before that stop fill more than a screen, or there is no
// stop, it scrolls half a screen instead, so text between stops stays
// readable; a selection that leaves the screen clears. With no selection
// on screen it takes the first stop on screen going down, the last going
// up.
func (m *model) move(pv *pageView, d int) {
	if len(pv.rows) == 0 {
		return
	}
	first, last := m.visible(pv)
	if pv.sel < first || pv.sel > last {
		from, to := first, last+1
		if d < 0 {
			from, to = last, first-1
		}
		for j := from; j != to; j += d {
			if pv.stop(j) {
				pv.sel = j
				return
			}
		}
		m.scroll(pv, d*max(1, pv.viewH/2))
		return
	}
	j := pv.nextStop(pv.sel, d)
	// The rows up to the next stop, not the stop itself, must fit: a stop
	// taller than the screen, such as a long description, is still
	// reached.
	if j >= first && j <= last || j >= 0 && m.linesBetween(pv, pv.sel, j-d) <= pv.viewH {
		pv.sel = j
		return
	}
	m.scroll(pv, d*max(1, pv.viewH/2))
}

// linesBetween counts the lines of the rows after a up to and including b,
// in either order.
func (m *model) linesBetween(pv *pageView, a, b int) int {
	if pv.viewH <= 0 {
		return 0
	}
	if a > b {
		a, b = b, a-1
	} else {
		a++
	}
	n := 0
	for i := a; i <= b; i++ {
		n += len(m.rowLines(pv, i, pv.viewW, pv.viewH))
	}
	return n
}

// scroll moves the top of the list by at most n lines (down when n > 0),
// but at least one row, and never past the point where the last row is at
// the bottom. So a high row that is cut at the bottom, such as a text with
// an image, is not skipped. A selection that leaves the screen clears.
func (m *model) scroll(pv *pageView, n int) {
	if len(pv.rows) == 0 || pv.viewH <= 0 {
		return
	}
	maxTop := m.maxTop(pv)
	top := min(max(pv.top, 0), len(pv.rows)-1)
	for moved := 0; moved < abs(n); {
		next := top + 1
		if n < 0 {
			next = top - 1
		}
		if next < 0 || next > maxTop {
			break
		}
		row := next
		if n > 0 {
			row = top
		}
		h := len(m.rowLines(pv, row, pv.viewW, pv.viewH))
		if moved > 0 && moved+h > abs(n) {
			break
		}
		moved += h
		top = next
	}
	pv.top = top
	if first, last := m.visible(pv); pv.sel < first || pv.sel > last {
		pv.sel = -1
	}
}

// edge selects the first stop (d < 0) or the last (d > 0), or scrolls to
// that end when there is none.
func (m *model) edge(pv *pageView, d int) {
	start := -1
	if d > 0 {
		start = len(pv.rows)
	}
	if j := pv.nextStop(start, -d); j >= 0 {
		pv.sel = j
		return
	}
	pv.sel = -1
	pv.top = 0
	if d > 0 {
		pv.top = m.maxTop(pv)
	}
}

// maxTop is the first row from which the rest of the list fits on screen.
func (m *model) maxTop(pv *pageView) int {
	top, h := len(pv.rows)-1, 0
	for i := len(pv.rows) - 1; i >= 0; i-- {
		h += len(m.rowLines(pv, i, pv.viewW, pv.viewH))
		if h > pv.viewH {
			break
		}
		top = i
	}
	return max(top, 0)
}
