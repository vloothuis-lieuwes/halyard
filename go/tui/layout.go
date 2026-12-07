package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/session"
)

// The layout follows the web shell: the leading regions (or the shell nav)
// on the left; in the middle the page title with the toolbar's key hints,
// the filter line, then the page; the trailing regions on the right; a
// status line at the bottom.

func (m *model) render() string {
	if m.width == 0 {
		return ""
	}
	bodyH := max(4, m.height-1)
	var left string
	leftW := 0
	lead, trail := m.shownRegions(Leading), m.shownRegions(Trailing)
	switch {
	case len(lead) > 0:
		leftW = min(34, max(22, m.width/4))
		title := "Halyard"
		if m.shell != nil && m.shell.Title != "" {
			title = m.shell.Title
		}
		head := lipgloss.NewStyle().MaxWidth(leftW).Render(Styles.Title.Render(title))
		left = head + "\n" + m.renderRegions(lead, leftW, bodyH-1)
	case m.hasNav():
		left = m.renderNav()
		leftW = lipgloss.Width(left)
	}
	rightW := 0
	if len(trail) > 0 {
		rightW = min(40, max(22, m.width/4))
	}
	over := m.shownRegions(Overlay)
	overW := 0
	if len(over) > 0 {
		overW = min(40, max(22, m.width/4))
	}
	mainW := m.width
	if leftW > 0 {
		mainW -= leftW + 2
	}
	if overW > 0 {
		mainW -= overW + 2
	}
	if rightW > 0 {
		mainW -= rightW + 2
	}
	mainW = max(20, mainW)

	head := m.header(mainW)
	if f := m.filterLine(mainW); f != "" {
		head += "\n" + f
	}
	pageH := max(1, bodyH-lipgloss.Height(head)-1)
	var body string
	pv := m.top()
	switch {
	case m.help:
		body = T(helpText) + m.navKeysHelp() + "\n\n" + T("Any key closes this help.")
	case pv == nil:
		body = Styles.Dim.Render(T("Loading…"))
	default:
		body = m.renderPage(pv, mainW, pageH)
	}
	if m.menu != nil {
		body = m.menu.view(mainW)
	} else if m.form != nil {
		body = m.form.view(mainW, pageH)
	}
	rule := Styles.Dim.Render(strings.Repeat("─", mainW))
	main := head + "\n" + rule + "\n" + lipgloss.NewStyle().MaxWidth(mainW).Height(pageH).MaxHeight(pageH).Render(body)
	main = lipgloss.NewStyle().Width(mainW).Height(bodyH).MaxHeight(bodyH).Render(main)
	sep := func(focused bool) string {
		if focused {
			return Styles.Marker.Render(strings.Repeat("│\n", bodyH-1) + "│")
		}
		return Styles.Dim.Render(strings.Repeat("│\n", bodyH-1) + "│")
	}
	if rightW > 0 {
		right := lipgloss.NewStyle().Width(rightW).MaxWidth(rightW).Height(bodyH).MaxHeight(bodyH).Render(m.renderRegions(trail, rightW, bodyH))
		rg := m.focusedRegion()
		main = lipgloss.JoinHorizontal(lipgloss.Top, main, " "+sep(rg != nil && rg.place == Trailing)+" ", right)
	}
	if overW > 0 {
		o := lipgloss.NewStyle().Width(overW).MaxWidth(overW).Height(bodyH).MaxHeight(bodyH).Render(m.renderRegions(over, overW, bodyH))
		rg := m.focusedRegion()
		main = lipgloss.JoinHorizontal(lipgloss.Top, o, sep(rg != nil && rg.place == Overlay)+" ", main)
	}
	if left != "" {
		left = lipgloss.NewStyle().Width(leftW).MaxWidth(leftW).Height(bodyH).MaxHeight(bodyH).Render(left)
		rg := m.focusedRegion()
		main = lipgloss.JoinHorizontal(lipgloss.Top, left, sep(m.focus == focusNav || rg != nil && rg.place == Leading)+" ", main)
	}
	return main + "\n" + m.footer()
}

// header is the title line: the screens of the stack, then the key hints
// of the page actions that have a key (the toolbar).
func (m *model) header(width int) string {
	title := "Halyard"
	leading := len(m.shownRegions(Leading)) > 0
	if m.shell != nil && m.shell.Title != "" && !leading {
		title = m.shell.Title
	}
	h := Styles.Title.Render(title)
	if leading {
		h = ""
	}
	if pv := m.top(); pv != nil {
		var crumbs []string
		for _, p := range m.stack {
			if p.page != nil {
				crumbs = append(crumbs, p.page.Title)
			} else {
				crumbs = append(crumbs, Line(p.sess.Path()))
			}
		}
		if len(crumbs) > 3 {
			crumbs = append([]string{"…"}, crumbs[len(crumbs)-3:]...)
		}
		last := len(crumbs) - 1
		parts := Styles.Dim.Render(strings.Join(crumbs[:last], " › "))
		if last > 0 {
			parts += Styles.Dim.Render(" › ")
		}
		parts += Styles.Label.Render(crumbs[last])
		if h != "" {
			h += Styles.Dim.Render(" › ")
		}
		h += parts
		if tb := pv.tools; pv.page != nil && tb != "" && lipgloss.Width(h)+lipgloss.Width(tb)+2 <= width {
			h += strings.Repeat(" ", width-lipgloss.Width(h)-lipgloss.Width(tb)) + tb
		} else if tb != "" {
			h += "  " + tb
		}
	}
	return lipgloss.NewStyle().MaxWidth(width).Render(h)
}

// toolbar lists the page actions that have a key, as key hints.
func toolbar(pv *pageView) string {
	var parts []string
	menus := map[string]int{} // menu name → index in parts
	for _, a := range pv.res.PageActions() {
		if a.Key == "" || (a.Key != "enter" && slices.Contains(reserved, a.Key)) {
			continue
		}
		if name := menuOf(a); name != "" {
			// One hint per menu: its name and its members' keys.
			if i, ok := menus[name]; ok {
				parts[i] += Styles.Dim.Render("/") + Styles.Key.Render(a.Key)
				continue
			}
			menus[name] = len(parts)
			parts = append(parts, name+" ▸ "+Styles.Key.Render(a.Key))
			continue
		}
		label := Line(clip(a.Label, 40))
		if isDanger(a) {
			label = Styles.Problem.Render(label)
		}
		parts = append(parts, Styles.Key.Render(a.Key)+" "+label)
		if len(parts) == 6 {
			break
		}
	}
	return strings.Join(parts, Styles.Dim.Render(" · "))
}

// findQuery returns the first offered query form of the page and its
// form: the filter. Cleaning text does not change whether an action is
// one.
func findQuery(pv *pageView) (*halyard.Action, string) {
	for i := range pv.page.Markup {
		id := pv.page.Markup[i].ID
		for _, a := range pv.formActions(id) {
			if pv.res.IsQueryForm(a, id) {
				return a, id
			}
		}
	}
	return nil, ""
}

// queryAction is the page's filter action, or nil.
func (pv *pageView) queryAction() *halyard.Action {
	if pv.page == nil {
		return nil
	}
	return pv.query
}

// filterLine shows the filter and the current query of the page.
func (m *model) filterLine(width int) string {
	pv := m.top()
	if pv == nil {
		return ""
	}
	a := pv.queryAction()
	if a == nil {
		return ""
	}
	var pairs []string
	for _, kv := range halyard.ParseQuery(pv.sess.Path()) {
		if kv[1] == "" {
			continue
		}
		pairs = append(pairs, Styles.Dim.Render(Line(clip(kv[0], 64))+":")+Line(clip(kv[1], 128)))
		if len(pairs) == 12 {
			break
		}
	}
	line := Styles.Key.Render("/") + " " + a.Label
	if len(pairs) > 0 {
		line += Styles.Dim.Render("  ") + strings.Join(pairs, "  ")
	} else {
		line += Styles.Dim.Render(T("  (none)"))
	}
	return lipgloss.NewStyle().MaxWidth(width).Render(line)
}

// filter opens the page's filter.
func (m *model) filter(pv *pageView) tea.Cmd {
	if pv.queryAction() == nil {
		return nil
	}
	return m.editForm(pv, pv.queryForm, 0)
}

func (m *model) footer() string {
	var state string
	pv := m.top()
	if pv != nil {
		switch {
		case pv.snap.Gone != nil:
			state = Styles.Problem.Render(T("● gone"))
		case pv.snap.Stream == session.Live:
			state = lipgloss.NewStyle().Foreground(lipgloss.Color("10")).Render(T("● live"))
		case pv.snap.Stream == session.Static:
			state = Styles.Dim.Render(T("● static"))
		case pv.snap.Stream == session.Reconnecting:
			state = Styles.Warning.Render(T("● reconnecting"))
		default:
			state = Styles.Dim.Render(T("● connecting"))
		}
		if pv.snap.Pending > 0 {
			state += Styles.Dim.Render(fmt.Sprintf(T(" · %d pending"), pv.snap.Pending))
		}
	}
	status := m.status
	if status != "" {
		if m.isError {
			status = Styles.Problem.Render(status)
		}
		status = " · " + status
	}
	focused := m.focusedPV()
	var hints string
	switch {
	case m.textSel != nil:
		hints = m.selectHint()
	case focused != nil && len(focused.marked) > 0:
		hints = fmt.Sprintf(T("%d selected · space mark · a bulk actions · esc clear"), len(focused.marked))
	case m.focus == focusNav:
		hints = T("enter open · tab page · ? help · q quit")
	default:
		// Enter says what it does on the selection (stops.go).
		if focused != nil {
			if l := focused.enterLabel(); l != "" {
				hints = "enter " + l + " · "
			}
		}
		hints += T("a actions")
		if focused != nil && focused.canEdit() {
			hints += T(" · e edit")
		}
		hints += T(" · p page")
		if focused != nil && focused.hasBulk() {
			hints += T(" · space select")
		}
		if focused != nil && focused.queryAction() != nil {
			hints += T(" · / filter")
		}
		switch rg := m.focusedRegion(); {
		case rg != nil && len(rg.paths) > 0:
			hints += T(" · esc close")
		case rg != nil:
			hints += T(" · esc main")
		default:
			hints += T(" · esc back")
		}
		hints += T(" · tab pane · ? help · q quit")
	}
	if m.note != nil {
		return lipgloss.NewStyle().MaxWidth(m.width).Render(m.note.in.View() + Styles.Dim.Render("  "+T("enter save · esc cancel")))
	}
	return lipgloss.NewStyle().MaxWidth(m.width).Render(state + status + Styles.Dim.Render("  "+hints))
}

// renderRegions draws regions rs one above the other in width by height
// cells, with a rule between them.
func (m *model) renderRegions(rs []*region, width, height int) string {
	n := len(rs)
	gaps := n - 1
	each := max(1, (height-gaps)/n)
	var parts []string
	for i, rg := range rs {
		h := each
		if i == n-1 {
			h = max(1, height-gaps-each*(n-1))
		}
		body := m.renderPage(rg.pv, width, h)
		parts = append(parts, lipgloss.NewStyle().MaxWidth(width).Height(h).MaxHeight(h).Render(body))
	}
	return strings.Join(parts, "\n"+Styles.Dim.Render(strings.Repeat("─", width))+"\n")
}

// navKeysHelp lists the shell's navigation keys (spec 10.4).
func (m *model) navKeysHelp() string {
	if m.shell == nil {
		return ""
	}
	keys := halyard.NavKeys(m.shell)
	var b strings.Builder
	for _, n := range m.shell.Nav {
		if keys[n.Key] == n.Path && n.Key != "" {
			fmt.Fprintf(&b, "\n  g %s          %s", n.Key, Line(n.Label))
			delete(keys, n.Key)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return T("\n\nGo to") + b.String()
}
