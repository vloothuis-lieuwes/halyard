package tui

import (
	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// adjacentPanel only steps through details opened directly from the main
// page. Nested pages and overlays keep their own navigation.
func (m *model) adjacentPanel() *region {
	rg := m.focusedRegion()
	if rg == nil {
		rg = m.escRegion()
	}
	pv := m.top()
	if rg == nil || rg.place != Trailing || len(rg.paths) != 1 || len(rg.openers) != 1 || pv == nil || pv.raw == nil || pv.page == nil {
		return nil
	}
	op := rg.openers[0]
	if op == nil || op.pane != "" || op.subject == "" || op.action == "" || !halyard.ValidPath(op.page) || op.page != pv.sess.Path() {
		return nil
	}
	return rg
}

type detailRow struct {
	id, path string
	action   *halyard.Action
}

// Match the web inspector: one stop per distinct offered destination, in
// page order. Use the open panel, not the independently movable cursor,
// as the starting point.
func (m *model) stepDetail(rg *region, delta int) tea.Cmd {
	pv := m.top()
	seen := map[string]bool{}
	var rows []detailRow
	at := -1
	for i := range pv.page.Blocks {
		b := &pv.page.Blocks[i]
		for _, a := range pv.controlOffers(b, pv.raw.BlockActions(b.ID)) {
			if a.Kind != halyard.KindOpen || a.Region != rg.entry.ID || a.Form != "" || a.Confirm != "" || a.Intent == halyard.IntentTask {
				continue
			}
			path, ok := pv.raw.Fill(a, b.ID, "")
			if !ok || !halyard.ValidPath(path) || seen[path] {
				continue
			}
			seen[path] = true
			if path == rg.paths[0] {
				at = len(rows)
			}
			rows = append(rows, detailRow{b.ID, path, a})
		}
	}
	if at < 0 || at+delta < 0 || at+delta >= len(rows) {
		return nil
	}
	page, detail := pv.page, rg.pv
	return m.askLeave([]*pageView{detail}, T("Discard and open"), func(m *model) {
		// Live updates can replace the rows while the discard question is open.
		if pv != m.top() || pv.page != page || rg.pv != detail || m.adjacentPanel() != rg {
			return
		}
		for i := at + delta; i >= 0 && i < len(rows); i += delta {
			row := rows[i]
			if !m.selectID(pv, row.id) {
				continue
			}
			m.goTo(pv, row.path, rg.entry.ID, row.action.Intent, actionOpener(pv, row.action.ID, row.id))
			return
		}
	})
}
