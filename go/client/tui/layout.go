package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

// The layout follows the web shell: the menu and the leading regions on
// the left; in the middle the page title with the toolbar's key hints,
// the filter line, then the page; the trailing regions on the right; a
// status line at the bottom.
//
// Below menuColumnWidth a left column that holds only the menu is not
// drawn: m opens the menu as a box over the page, at most menuBoxMax cells
// wide, so the page keeps the whole width.
//
// The columns never take more than the terminal's width. Below
// narrowWidth a trailing or overlay region is drawn only while it has the
// keyboard, in the main column's place; below tinyWidth the left column
// is drawn the same way. Below the minimum size the app asks for a bigger
// window. A list page is at most readWidth cells wide, so text stays
// readable on a wide terminal. When side columns would leave the main
// column fewer than mainMin cells, a left column that holds only the menu
// steps aside until it has the keyboard, and the trailing and overlay
// columns narrow to sideMin. A trailing column that shows a page the user
// opened, such as a detail panel, is wider than one that shows only its
// region's path: up to detailShare percent of the width and detailMax
// cells, while the left column and mainMin cells of the main column fit.
const (
	minWidth, minHeight = 40, 10
	narrowWidth         = 100
	tinyWidth           = 80
	readWidth           = 100
	menuColumnWidth     = 140
	menuWithDetailWidth = 180
	menuBoxMax          = 60
	mainMin             = 70
	sideMin             = 24
	detailShare         = 40
	detailMax           = 80
)

func (m *model) render() string {
	if m.width == 0 {
		return ""
	}
	if m.width < minWidth || m.height < minHeight {
		msg := fmt.Sprintf(T("Make the window larger (at least %dx%d)."), minWidth, minHeight)
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, lipgloss.Wrap(msg, m.width, " "))
	}
	bodyH := max(4, m.height-1)
	lead, trail := m.shownRegions(Leading), m.shownRegions(Trailing)
	over := m.shownRegions(Overlay)
	rg := m.focusedRegion()
	leftFocused := rg != nil && rg.place == Leading
	sideFocused := rg != nil && rg.place != Leading
	hasLeft := len(lead) > 0
	onlyMenu := len(lead) == 1 && lead[0].entry.ID == menuID
	boxed := onlyMenu && m.boxMenu()
	showLeft := hasLeft && !boxed && (m.width >= tinyWidth || leftFocused)
	showTrail := len(trail) > 0 && (m.width >= narrowWidth || sideFocused && rg.place == Trailing)
	showOver := len(over) > 0 && (m.width >= narrowWidth || sideFocused && rg.place == Overlay)
	showMain := !(m.width < tinyWidth && leftFocused && !boxed) && !(m.width < narrowWidth && sideFocused)

	// Widths: each shown column and its separator, the main column takes
	// the rest; a column drawn in main's place takes main's room.
	sideW := min(40, max(sideMin, m.width/4))
	leftW := 0
	if showLeft {
		leftW = min(34, max(22, m.width/4))
	}
	rightW, overW := 0, 0
	if showTrail {
		rightW = sideW
		// A trailing column that shows a page the user opened, such as a
		// detail panel, takes up to detailShare of the width, as long as
		// the left and main columns keep their room.
		if slices.ContainsFunc(trail, func(rg *region) bool { return len(rg.paths) > 0 }) {
			room := m.width - mainMin - 3
			if leftW > 0 {
				room -= leftW + 2
			}
			rightW = max(sideW, min(detailMax, m.width*detailShare/100, room))
		}
	}
	if showOver {
		overW = sideW
	}
	// The separators: "│ " after the left and overlay columns, " │ "
	// between the main and trailing columns.
	usedBy := func() int {
		used := 0
		for _, w := range []int{leftW, overW, rightW} {
			if w > 0 {
				used += w + 2
			}
		}
		if rightW > 0 && showMain {
			used++
		}
		return used
	}
	used := usedBy()
	if showMain && m.width-used < mainMin {
		if showLeft && onlyMenu && !leftFocused && (showTrail || showOver) {
			showLeft, leftW = false, 0
		}
		for _, w := range []*int{&overW, &rightW} {
			if short := mainMin - (m.width - usedBy()); short > 0 && *w > sideMin {
				*w = max(sideMin, *w-short)
			}
		}
		used = usedBy()
	}
	mainW := 0
	switch {
	case showMain:
		mainW = max(20, m.width-used)
	case leftFocused:
		// The left column takes the main column's place.
		leftW, rightW, overW = m.width, 0, 0
	case rg.place == Trailing:
		rightW += m.width - used
	default:
		overW += m.width - used
	}

	// In frames each column is a box. A side column's box takes the
	// cells of its separator, so the widths above still hold; the main
	// column gives four cells to its border and padding and takes back the gap
	// before the trailing column.
	colH, in, inX := bodyH, 0, 0
	mainIn := mainW
	if !m.flat {
		colH, in, inX = bodyH-2, 1, 2
		if leftW == m.width {
			leftW -= 2
		}
		if mainW > 0 {
			mainIn = mainW - 4
			if rightW > 0 {
				mainIn++
			}
		}
	}

	var left string
	if leftW > 0 {
		switch {
		case !m.flat:
			left = m.framedRegions(lead, leftW+2, bodyH)
		default:
			title := "Halyard"
			if m.shell != nil && m.shell.Title != "" {
				title = m.shell.Title
			}
			head := lipgloss.NewStyle().MaxWidth(leftW).Render(Styles.Title.Render(title))
			// One blank cell before the separator, so a badge never
			// touches it.
			left = head + "\n" + m.renderRegions(lead, max(1, leftW-1), bodyH-1)
		}
	}

	m.leftShown = leftW > 0
	m.cursor = nil
	selRow, selCol := -1, 0
	var main string
	pageH := bodyH
	// titleH is the height of the title and its facts.
	titleH := 1
	if mainW > 0 {
		head := m.header(mainIn)
		titleH = lipgloss.Height(head)
		if f := m.filterLine(mainIn); f != "" {
			head += "\n" + f
		}
		pageH = max(1, colH-lipgloss.Height(head)-1)
		var body string
		pv := drawn(m.top())
		switch {
		case m.help:
			body = m.helpView(mainIn, pageH)
		case pv == nil:
			// Before the shell: a placeholder, only once it is slow.
			if time.Since(m.started) >= loadDelay {
				body = Styles.Dim.Render(T("Loading…"))
			}
		default:
			w := mainIn
			if pv.lens == nil {
				w = min(mainIn, readWidth)
			}
			body = m.renderPage(pv, w, pageH)
		}
		switch {
		case m.form != nil && m.form.fullScreen():
			body = m.form.view(mainIn, pageH)
		case m.textSel != nil && !m.help && m.menu == nil && m.form == nil:
			body, selRow, selCol = m.selectView(mainIn, pageH)
		}
		rule := Styles.Dim.Render(strings.Repeat("─", mainIn))
		main = head + "\n" + rule + "\n" + lipgloss.NewStyle().MaxWidth(mainIn).Height(pageH).MaxHeight(pageH).Render(body)
		main = lipgloss.NewStyle().Width(mainIn).Height(colH).MaxHeight(colH).Render(main)
		if !m.flat {
			main = frame(main, "", mainIn+4, bodyH, m.focus == "")
		}
	}
	// sep is a separator column: pre, the rule and post on every line.
	sep := func(focused bool, pre, post string) string {
		st := Styles.Dim
		if focused {
			st = Styles.Marker
		}
		line := pre + st.Render("│") + post
		return strings.Repeat(line+"\n", bodyH-1) + line
	}
	// x is where the column that holds the keyboard starts, for boxes.
	x, boxW := 0, mainW
	row := main
	if rightW > 0 {
		right := lipgloss.NewStyle().Width(rightW).MaxWidth(rightW).Height(bodyH).MaxHeight(bodyH).Render(m.renderRegions(trail, rightW, bodyH))
		if !m.flat {
			right = m.framedRegions(trail, rightW+2, bodyH)
		}
		switch {
		case row == "":
			row = right
			boxW = rightW
		case !m.flat:
			row = lipgloss.JoinHorizontal(lipgloss.Top, row, right)
		default:
			row = lipgloss.JoinHorizontal(lipgloss.Top, row, sep(rg != nil && rg.place == Trailing, " ", " "), right)
		}
	}
	if overW > 0 {
		o := lipgloss.NewStyle().Width(overW).MaxWidth(overW).Height(bodyH).MaxHeight(bodyH).Render(m.renderRegions(over, max(1, overW-1), bodyH))
		if !m.flat {
			o = m.framedRegions(over, overW+2, bodyH)
		}
		if row == "" {
			row = o
			boxW = overW
		} else {
			if !m.flat {
				row = lipgloss.JoinHorizontal(lipgloss.Top, o, row)
			} else {
				row = lipgloss.JoinHorizontal(lipgloss.Top, o, sep(rg != nil && rg.place == Overlay, "", " "), row)
			}
			if mainW > 0 {
				x += overW + 2
			}
		}
	}
	if left != "" {
		if m.flat {
			left = lipgloss.NewStyle().Width(leftW).MaxWidth(leftW).Height(bodyH).MaxHeight(bodyH).Render(left)
		}
		if row == "" {
			row = left
			boxW = leftW
		} else {
			if !m.flat {
				row = lipgloss.JoinHorizontal(lipgloss.Top, left, row)
			} else {
				row = lipgloss.JoinHorizontal(lipgloss.Top, left, sep(leftFocused, "", " "), row)
			}
			if mainW > 0 {
				x += leftW + 2
			}
		}
	}
	if boxed && leftFocused {
		// The menu behind m: a box over the left of the page.
		row = overlay(row, m.framedRegions(lead, min(menuBoxMax, m.width), bodyH), m.width, bodyH, 0, 0)
		selRow = -1
	}
	if selRow >= 0 {
		m.cursor = tea.NewCursor(x+inX+selCol, in+colH-pageH+selRow)
	}
	// A menu or a form box is drawn over the screen, which shows dim
	// behind it.
	var box string
	switch {
	case m.menu != nil:
		box = m.menu.view(boxW)
	case m.form != nil && !m.form.fullScreen():
		box = m.form.view(boxW, bodyH-2)
	}
	if box != "" {
		// Under the selected row when it fits, so the row it acts on
		// stays in view; else under the title and its facts.
		top := titleH + 1 + in
		if pv := drawn(m.top()); mainW > 0 && m.focusedPV() == m.top() && pv != nil && pv.selEnd >= 0 {
			if y := in + colH - pageH + pv.selEnd; y+lipgloss.Height(box) <= bodyH {
				top = y
			}
		}
		row = overlay(row, box, m.width, bodyH, top, x+1+inX)
	}
	return row + "\n" + m.footer()
}

// header is the title line: the screens of the stack, then the key hints
// of the page actions that have a key (the toolbar).
func (m *model) header(width int) string {
	title := "Halyard"
	leading := m.leftShown
	if m.shell != nil && m.shell.Title != "" && !leading {
		title = m.shell.Title
	}
	h := Styles.Title.Render(title)
	if leading {
		h = ""
	}
	if pv := drawn(m.top()); pv != nil {
		crumbs := m.crumbs()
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
	h = lipgloss.NewStyle().MaxWidth(width).Render(h)
	if pv := drawn(m.top()); pv != nil && len(pv.facts) > 0 {
		lines := factLines(pv.facts, width)
		if pv.factsOver {
			var clipped bool
			if lines, clipped = clipFactLines(lines, width, max(2, m.height/3)); clipped && pv.factsClipped != pv.page.Position {
				pv.factsClipped = pv.page.Position
				m.r.log.Warn("page facts clipped", "path", Line(clip(pv.sess.Path(), 512)), "lines", len(lines))
			}
		}
		h += "\n" + strings.Join(lines, "\n")
	}
	return h
}

// clipFactLines keeps at most n fact lines and ends the last kept line
// with "…" when it drops any. A client clips only the facts of a page over
// the server budget (spec 2.2): within it, every fact shows.
func clipFactLines(lines []string, width, n int) ([]string, bool) {
	if len(lines) <= n {
		return lines, false
	}
	lines = lines[:n:n]
	last := ansi.Truncate(lines[n-1], max(0, width-1), "")
	lines[n-1] = strings.TrimRight(last, " ") + "…"
	return lines, true
}

// factLines draws page facts (spec 2.2) in order, as many to a line as
// fit in width, wrapped to more lines when needed. Only the header of a
// page over the server budget clips them (clipFactLines). A toned
// fact shows its value in brackets in the tone's colour; a neutral one
// its dim label and its value. The header takes no focus, so a fact's
// action is reached through the page action menu.
func factLines(facts []halyard.Fact, width int) []string {
	const gap = "  "
	var lines []string
	line := ""
	for _, f := range facts {
		s := drawFact(f)
		switch {
		case line == "":
			line = s
		case lipgloss.Width(line)+len(gap)+lipgloss.Width(s) <= width:
			line += gap + s
		default:
			lines = append(lines, line)
			line = s
		}
		if lipgloss.Width(line) > width {
			// A fact wider than the screen wraps on its own lines.
			parts := strings.Split(lipgloss.Wrap(line, width, " "), "\n")
			lines = append(lines, parts[:len(parts)-1]...)
			line = parts[len(parts)-1]
		}
	}
	lines = append(lines, line)
	for i, l := range lines {
		lines[i] = lipgloss.NewStyle().MaxWidth(width).Render(l)
	}
	return lines
}

// drawFact draws one fact. Its label and value are clean (page.Facts).
func drawFact(f halyard.Fact) string {
	v := f.Value
	if f.Kind == baseline.FieldKindInstant {
		if s, ok := formatInstant(f.Raw); ok {
			v = s
		}
	}
	if st, ok := toneStyle(f.Tone); ok {
		return st.Render("[" + v + "]")
	}
	if f.Label == "" {
		return v
	}
	return Styles.Dim.Render(f.Label) + " " + v
}

// toneStyle is the colour of a tone other than neutral (spec 17). An
// unknown tone reads as neutral.
func toneStyle(t halyard.Tone) (lipgloss.Style, bool) {
	var from lipgloss.Style
	switch t {
	case halyard.ToneInfo:
		from = Styles.Title
	case halyard.ToneActive:
		from = Styles.Selected
	case halyard.ToneWaiting:
		from = Styles.Section
	case halyard.ToneSuccess:
		from = Styles.Success
	case halyard.ToneWarning:
		from = Styles.Warning
	case halyard.ToneDanger:
		from = Styles.Problem
	default:
		return lipgloss.Style{}, false
	}
	return lipgloss.NewStyle().Foreground(from.GetForeground()), true
}

// crumbs are the titles of the screens drawn, the top one last.
func (m *model) crumbs() []string {
	if top := m.top(); top != nil && drawn(top) != top {
		return top.crumbs
	}
	var crumbs []string
	for _, p := range m.stack {
		if p.menuRoot {
			crumbs = nil
		}
		switch {
		case p.page != nil:
			crumbs = append(crumbs, p.page.Title)
		case p.snap.Gone != nil:
			crumbs = append(crumbs, goneTitle(p.snap.Gone.Code))
		case p.snap.Err != nil:
			crumbs = append(crumbs, T("Page not loaded"))
		default:
			crumbs = append(crumbs, Line(p.sess.Path()))
		}
	}
	return crumbs
}

// goneTitle is the screen title of a page that is gone, by problem code.
// The code itself goes to the log, not on screen.
func goneTitle(code string) string {
	switch code {
	case halyard.CodeNotFound:
		return T("Page not found")
	case halyard.CodeForbidden:
		return T("No access")
	default:
		return T("Page not available")
	}
}

// toolbar lists the page actions of weight main, with their keys (spec
// 6.1.5). Other keyed page actions are in the key bar. An action without
// a key shows the chord that runs it: p, then its accelerator in the
// page menu.
func toolbar(pv *pageView) string {
	var parts []string
	menus := map[string]int{} // menu name → index in parts
	items := groupItems(pv, pv.res.PageActions(), pv.page.Subject)
	pickAccels(items)
	chord := func(accel string) string {
		if accel == "" {
			return ""
		}
		return Styles.Key.Render("p·"+accel) + " "
	}
	accelOf := func(a *halyard.Action, label string) string {
		for _, it := range items {
			if !it.nested && (a != nil && it.action == a || a == nil && it.label == label) {
				return it.accel
			}
		}
		return ""
	}
	for _, a := range pv.res.PageActions() {
		if a.Weight != "main" {
			continue
		}
		key := a.Key
		if key != "enter" && slices.Contains(reserved, key) || halyard.IsVocabularyKind(a.Kind) {
			key = ""
		}
		if name := menuOf(a); name != "" {
			// One entry per menu: its name and its members' keys.
			if i, ok := menus[name]; ok {
				if key != "" {
					parts[i] += Styles.Dim.Render("/") + Styles.Key.Render(key)
				}
				continue
			}
			menus[name] = len(parts)
			if key == "" {
				parts = append(parts, chord(accelOf(nil, name+" ▸"))+barLabel(name)+" ▸")
				continue
			}
			parts = append(parts, barLabel(name)+" ▸ "+Styles.Key.Render(key))
			continue
		}
		label := barLabel(a.Label)
		if isDanger(a) {
			label = Styles.Problem.Render(label)
		}
		if key != "" {
			label = Styles.Key.Render(keyGlyph(key)) + " " + label
		} else {
			label = chord(accelOf(a, "")) + label
		}
		parts = append(parts, label)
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
		for _, a := range pv.res.FormActions(id) {
			if action.IsQueryForm(a) {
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
	pv := drawn(m.top())
	if pv == nil {
		return ""
	}
	a := pv.queryAction()
	if a == nil {
		return ""
	}
	var pairs []string
	for _, kv := range action.ParseQuery(pv.sess.Path()) {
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
		body := m.renderPage(drawn(rg.pv), width, h)
		parts = append(parts, lipgloss.NewStyle().MaxWidth(width).Height(h).MaxHeight(h).Render(body))
	}
	return strings.Join(parts, "\n"+Styles.Dim.Render(strings.Repeat("─", width))+"\n")
}

// menuKeysHelp lists the keys of the menu with their entry labels (spec
// 10.4).
func (m *model) menuKeysHelp() string {
	var b strings.Builder
	for _, h := range m.menuKeyHints() {
		fmt.Fprintf(&b, "\n  g %s          %s", h.key, h.label)
	}
	if b.Len() == 0 {
		return ""
	}
	return T("\n\nGo to") + b.String()
}
