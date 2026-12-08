package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/baseline"
)

// focusNav is the focus value of the shell nav. It is not a region id.
const focusNav = "_nav"

// maxRegionStack is the most pages a region stack keeps (spec 10.2.3).
const maxRegionStack = 16

// region is one region of the current screen (spec 10.2). Only the page it
// shows has a page view and a stream.
type region struct {
	entry halyard.Region
	place Placement
	rule  string
	// transient regions close when the screen changes (spec 10.2.4).
	transient bool
	// paths is the region stack, oldest first, without entry.Path.
	paths []string
	// pv shows the top of paths, or entry.Path when paths is empty.
	pv *pageView
	// baseFailed is set when entry.Path answered gone: the region stays
	// empty until the regions of the screen change (spec 10.2.6).
	baseFailed bool
}

// show closes the page view of rg and starts one for the page it shows now.
func (m *model) show(rg *region) {
	if rg.pv != nil {
		// A new page of the same region keeps the selected id when it has
		// it.
		var next string
		m.guard(rg.pv, func() { next = rg.pv.selectedID() })
		defer func() {
			if rg.pv != nil && next != "" {
				rg.pv.pendingSel = next
			}
		}()
	}
	prev := rg.pv
	if rg.pv != nil {
		rg.pv.close()
		rg.pv = nil
	}
	path := rg.entry.Path
	if n := len(rg.paths); n > 0 {
		path = rg.paths[n-1]
	} else if rg.baseFailed {
		path = ""
	}
	if path != "" {
		rg.pv = m.newPageView(path, rg.entry.ID)
		// The region keeps its last page on view until the new one
		// answers (spec 10.2.4).
		hold(rg.pv, prev)
	}
	m.fixFocus()
}

// closeTop closes the top page of the region stack of rg.
func (m *model) closeTop(rg *region) {
	if len(rg.paths) == 0 {
		return
	}
	rg.paths = rg.paths[:len(rg.paths)-1]
	m.show(rg)
}

// failed removes the page rg shows after it answered gone (spec 10.2.6).
func (m *model) failed(rg *region) {
	if len(rg.paths) == 0 {
		rg.baseFailed = true
	} else {
		rg.paths = rg.paths[:len(rg.paths)-1]
	}
	m.show(rg)
}

// regionOf returns the region that shows pv, or nil.
func (m *model) regionOf(pv *pageView) *region {
	for _, rg := range m.regions {
		if rg.pv == pv {
			return rg
		}
	}
	return nil
}

func (m *model) regionByID(id string) *region {
	for _, rg := range m.regions {
		if rg.entry.ID == id {
			return rg
		}
	}
	return nil
}

// entries returns the region entries of the current regions.
func (m *model) entries() []halyard.Region {
	out := make([]halyard.Region, len(m.regions))
	for i, rg := range m.regions {
		out[i] = rg.entry
	}
	return out
}

// stacks returns the region stacks of the current regions.
func (m *model) stacks() halyard.RegionStacks {
	out := halyard.RegionStacks{}
	for _, rg := range m.regions {
		out[rg.entry.ID] = rg.paths
	}
	return out
}

// syncRegions follows the regions of the top screen (spec 10.2.4): the
// page's, else the shell's, of registered types only. A region with the
// same id, type and path keeps its stack and stream. While the top page
// loads, the regions stay.
func (m *model) syncRegions() {
	top := m.top()
	if top == nil {
		return
	}
	if top.snap.Page == nil && top.snap.Gone == nil && top.snap.Err == nil {
		return
	}
	var after []halyard.Region
	for _, e := range halyard.RegionsOf(top.snap.Page, m.shell) {
		reg, ok := m.r.regions[e.Type]
		if !ok {
			m.r.log.Warn("unsupported region", "type", Line(e.Type))
			continue
		}
		// An overlay shows only what the user opened (spec 10.2.1).
		if reg.place == Overlay && e.Path != "" {
			m.r.log.Warn("overlay region with a path", "type", Line(e.Type))
			continue
		}
		after = append(after, e)
	}
	kept := halyard.RegionKeep(m.entries(), after, m.stacks())
	old := map[string]*region{}
	for _, rg := range m.regions {
		old[rg.entry.ID] = rg
	}
	var next []*region
	for _, e := range after {
		if rg := old[e.ID]; rg != nil && rg.entry.Type == e.Type && rg.entry.Path == e.Path {
			delete(old, e.ID)
			rg.entry = e
			next = append(next, rg)
			continue
		}
		reg := m.r.regions[e.Type]
		rg := &region{entry: e, place: reg.place, rule: reg.rule, transient: reg.transient, paths: kept[e.ID]}
		next = append(next, rg)
		m.regions = append(m.regions, rg) // so show sees it while focus is fixed
		m.show(rg)
	}
	for _, rg := range old {
		if rg.pv != nil {
			rg.pv.close()
			rg.pv = nil
		}
	}
	m.regions = next
	m.fixFocus()
}

// shownRegions returns the regions with a page to show at place, in order.
func (m *model) shownRegions(place Placement) []*region {
	var out []*region
	for _, rg := range m.regions {
		if rg.place == place && rg.pv != nil {
			out = append(out, rg)
		}
	}
	return out
}

// hasNav reports whether the shell nav shows: when no leading region does.
func (m *model) hasNav() bool {
	return len(m.shownRegions(Leading)) == 0 && m.shell != nil && len(m.shell.Nav) > 0
}

// focusTargets lists what tab cycles through: the left pane, the overlay
// regions, the main screen, then the trailing regions.
func (m *model) focusTargets() []string {
	var out []string
	for _, rg := range m.shownRegions(Leading) {
		out = append(out, rg.entry.ID)
	}
	if m.hasNav() {
		out = append(out, focusNav)
	}
	for _, rg := range m.shownRegions(Overlay) {
		out = append(out, rg.entry.ID)
	}
	if len(m.stack) > 0 {
		out = append(out, "")
	}
	for _, rg := range m.shownRegions(Trailing) {
		out = append(out, rg.entry.ID)
	}
	return out
}

// cycleFocus moves the focus d steps through the focus targets.
func (m *model) cycleFocus(d int) {
	t := m.focusTargets()
	if len(t) == 0 {
		return
	}
	i := slices.Index(t, m.focus)
	if i < 0 {
		i = max(0, slices.Index(t, ""))
	}
	m.focus = t[(i+d+len(t))%len(t)]
}

// fixFocus moves the focus to the main screen when its target is gone.
func (m *model) fixFocus() {
	if m.focus == "" {
		return
	}
	if !slices.Contains(m.focusTargets(), m.focus) {
		m.focus = ""
		if len(m.stack) == 0 && m.hasNav() {
			m.focus = focusNav
		}
	}
}

// focusedRegion returns the region that has the focus, or nil.
func (m *model) focusedRegion() *region {
	if m.focus == "" || m.focus == focusNav {
		return nil
	}
	return m.regionByID(m.focus)
}

// focusedPV returns the page view that has the focus, or nil for the nav.
func (m *model) focusedPV() *pageView {
	if m.focus == focusNav {
		return nil
	}
	if rg := m.focusedRegion(); rg != nil {
		return rg.pv
	}
	return m.top()
}

// currentPath is the path of the top screen without its query.
func (m *model) currentPath() string {
	top := m.top()
	if top == nil {
		return ""
	}
	p, _, _ := strings.Cut(top.sess.Path(), "?")
	return p
}

// screens returns the screen stack.
func (m *model) screens() []halyard.Screen {
	out := make([]halyard.Screen, len(m.stack))
	for i, pv := range m.stack {
		out[i] = halyard.Screen{Path: pv.sess.Path(), Intent: pv.intent}
	}
	return out
}

// setScreens makes the screen stack sc. Screens that stay keep their
// page views.
func (m *model) setScreens(sc []halyard.Screen) {
	i := 0
	for i < len(m.stack) && i < len(sc) && m.stack[i].sess.Path() == sc[i].Path && m.stack[i].intent == sc[i].Intent {
		i++
	}
	revealed := i == len(sc) && i < len(m.stack)
	prev, crumbs := m.top(), m.crumbs()
	for _, p := range m.stack[i:] {
		p.close()
	}
	m.stack = m.stack[:i]
	for _, s := range sc[i:] {
		if halyard.ValidPath(s.Path) {
			pv := m.newPageView(s.Path, "")
			pv.intent = s.Intent
			m.stack = append(m.stack, pv)
		}
	}
	if top := m.top(); top != nil && top != prev {
		m.hold(top, prev, crumbs)
	}
	m.focus = ""
	m.status = ""
	if revealed {
		m.reveal(m.top())
	}
}

// setStacks shows the region stacks st. A region whose stack changed, or
// region again, shows its page anew.
func (m *model) setStacks(st halyard.RegionStacks, again string) {
	for _, rg := range m.regions {
		if !slices.Equal(rg.paths, st[rg.entry.ID]) || rg.entry.ID == again {
			rg.paths = st[rg.entry.ID]
			if len(rg.paths) > maxRegionStack {
				rg.paths = rg.paths[len(rg.paths)-maxRegionStack:]
			}
			m.show(rg)
		}
	}
}

// openEntry opens shell entry n: in its region when the current screen has
// it and no task is on top, else as a new stack, after asking about unsaved
// edits (spec 10.2.3, nav entries). Choosing it again fetches the region
// page anew.
func (m *model) openEntry(n halyard.NavItem) tea.Cmd {
	task := m.top() != nil && m.top().intent == halyard.IntentTask
	if st, ok := halyard.NavOpen(m.entries(), m.stacks(), n, task); ok {
		return m.askDirty(func(m *model) {
			m.setStacks(st, n.Region)
			m.focus = ""
		})
	}
	return m.askLeave(m.stack, T("Discard and open"), func(m *model) {
		m.openNav(n.Path)
		m.focus = ""
	})
}

// goTo opens path from page view pv. in is the region the action names,
// or "". On the main page it pushes a screen; on a region page it follows
// the region's rule (spec 10.2.5).
func (m *model) goTo(pv *pageView, path, in string) tea.Cmd {
	if in != "" {
		if st, ok := halyard.RegionOpen(m.entries(), m.stacks(), pv.region, &halyard.Action{Kind: halyard.KindOpen, To: path, Region: in}); ok {
			// An update in place drops nothing (spec 10.2.3).
			if in == pv.region && halyard.SamePage(pv.sess.Path(), path) {
				m.setStacks(st, "")
				return nil
			}
			return m.askDirty(func(m *model) { m.setStacks(st, "") })
		}
	}
	if rg := m.regionOf(pv); rg != nil {
		// The same page with another query updates the region page in place (spec 10.2.3).
		if in == "" {
			if st, ok := halyard.RegionInPlace(m.entries(), m.stacks(), rg.entry.ID, len(rg.paths)-1, path); ok {
				m.setStacks(st, "")
				return nil
			}
		}
		return m.regionNav(rg, halyard.Nav{To: path})
	}
	m.open(path, false)
	return nil
}

// regionNav applies navigation n from the page region rg shows.
func (m *model) regionNav(rg *region, n halyard.Nav) tea.Cmd {
	if n.To != "" && !halyard.ValidPath(n.To) {
		m.setError(T("The server sent a path the app cannot open."))
		return nil
	}
	sc, closeTop := halyard.RegionNavigate(rg.rule, m.screens(), n)
	if closeTop {
		m.closeTop(rg)
	}
	if slices.Equal(sc, m.screens()) && n.To == "" {
		return nil
	}
	return m.askDirty(func(m *model) { m.setScreens(sc) })
}

// askDirty runs do, asking first when an open form has unsaved edits. The
// form closes.
func (m *model) askDirty(do func(*model)) tea.Cmd {
	return m.askLeave(nil, T("Discard and open"), do)
}

// askLeave runs do, which closes the pages pvs, asking first when an open
// form has unsaved edits or an autosave input of pvs has a draft that was
// not kept or not sent (spec 6.5.4). yes labels the answer that runs do.
// The form closes.
func (m *model) askLeave(pvs []*pageView, yes string, do func(*model)) tea.Cmd {
	if m.form != nil && m.form.dirty() || slices.ContainsFunc(pvs, (*pageView).hasUnsaved) {
		mn := &menu{title: T("Discard unsaved edits?"), items: []menuItem{
			{label: T("Keep editing"), run: func(m *model) tea.Cmd {
				m.focus = ""
				return nil
			}},
			{label: yes, decline: true, run: func(m *model) tea.Cmd {
				m.form = nil
				do(m)
				return nil
			}},
		}}
		return func() tea.Msg { return openMenuMsg{mn} }
	}
	m.form = nil
	do(m)
	return nil
}

// resetFrom replaces the whole stack with path, as a shell nav entry does,
// for page view pv. When an open form has unsaved edits it asks first. A
// region page keeps the focus.
func (m *model) resetFrom(pv *pageView, path string) tea.Cmd {
	if !halyard.ValidPath(path) {
		m.setError(T("The server sent a path the app cannot open."))
		return nil
	}
	return m.askLeave(m.stack, T("Discard and open"), func(m *model) {
		m.openNav(path)
		if pv.region != "" && m.regionByID(pv.region) != nil {
			m.focus = pv.region
		}
	})
}

// setLens picks the lens of page view pv after a change: the registered
// lens of its page when the page fits it, else none, and the list draws.
func (m *model) setLens(pv *pageView) {
	name, l, ok := m.r.lensFor(pv.snap.Page)
	pv.claimed = nil
	// A lens could hide an input whose value is sent (spec 6.5), unless
	// it draws every form with an input.
	if !ok || pv.hasInputs && !m.claimsInputs(pv, name, l) {
		pv.lens, pv.lensName = nil, ""
		return
	}
	if pv.lens == nil || pv.lensName != name {
		pv.lens, pv.lensName = l.open(m.lensEnv(pv)), name
	}
	lp := &LensPage{Page: pv.page, Res: pv.res, Raw: pv.snap.Page, Problems: pv.problemIDs}
	if !m.guard(pv, func() { pv.lens.SetPage(lp) }) {
		return
	}
	if pv.pendingSel != "" {
		m.guard(pv, func() {
			if pv.lens.Select(pv.pendingSel) {
				pv.pendingSel = ""
			}
		})
	}
}

// guard runs fn, a call into pv's lens. When the lens panics, the page
// falls back to the list.
func (m *model) guard(pv *pageView, fn func()) (ok bool) {
	defer func() {
		if recover() != nil {
			m.r.log.Error("lens panicked", "lens", Line(pv.lensName))
			pv.lens, pv.lensName = nil, ""
			ok = false
		}
	}()
	fn()
	return true
}

// claimsInputs reports whether lens l, named name, claims the form of
// every input block of pv (spec 6.5). An input outside a form that offers
// actions is never claimed.
func (m *model) claimsInputs(pv *pageView, name string, l lensReg) bool {
	if l.forms == nil {
		return false
	}
	var forms []string
	ok := func() (ok bool) {
		defer func() {
			if recover() != nil {
				ok = false
				m.r.log.Error("lens forms panicked", "lens", Line(name))
			}
		}()
		forms = l.forms(pv.snap.Page)
		return true
	}()
	if !ok {
		return false
	}
	claimed := map[string]bool{}
	for _, f := range forms {
		claimed[f] = true
	}
	for _, b := range pv.snap.Page.Blocks {
		if b.Type == baseline.TypeInputV1 && !claimed[pv.inputForm[b.ID]] {
			return false
		}
	}
	pv.claimed = claimed
	return true
}

func (m *model) lensEnv(pv *pageView) LensEnv {
	return LensEnv{
		Renderers: m.r,
		Perform:   func(a *halyard.Action, subject string) tea.Cmd { return m.perform(pv, a, subject) },
		Open:      func(path string) tea.Cmd { return m.goTo(pv, path, "") },
		Reset: func(path string) tea.Cmd {
			// A region page that resets the stack keeps the keyboard, so a
			// switcher can be used again at once.
			return m.resetFrom(pv, path)
		},
		Save:    m.save,
		OpenURL: m.openURL,
		Choose:  m.choose,
		Submit: func(a *halyard.Action, subject string, values map[string]any, then func(*halyard.Outcome) tea.Cmd) tea.Cmd {
			return m.lensSubmit(pv, a, subject, values, then)
		},
		Prompt: func(label, value string, then func(string) tea.Cmd) tea.Cmd {
			return m.prompt(pv, label, value, then)
		},
		EditForm: func(form string) tea.Cmd { return m.lensEditForm(pv, form) },
	}
}

// lensView draws pv with its lens.
func (m *model) lensView(pv *pageView, width, height int) string {
	focused := drawn(m.focusedPV()) == pv
	st := LensState{Focused: focused, Marked: pv.marked, Current: m.currentPath()}
	var out string
	if !m.guard(pv, func() { out = pv.lens.View(width, height, st) }) {
		return m.renderPage(pv, width, height)
	}
	// A lens should fit; cut what does not.
	lines := strings.SplitN(clip(out, maxRowBytes*4), "\n", height+1)
	if len(lines) > height {
		lines = lines[:height]
	}
	if ll, ok := pv.lens.(LensLines); ok && m.mark != nil && m.mark.pv == pv {
		var first, count int
		var has bool
		if m.guard(pv, func() { first, count, has = ll.SelectedLines() }) && has {
			m.markLine(lines, first, count, width)
		}
	}
	return strings.Join(lines, "\n")
}

// followAnchor starts transient regions again when the last screen that is
// not a task becomes another screen (spec 10.2.4). A screen replaced by
// the same page with another query is an update in place and keeps them.
func (m *model) followAnchor() {
	i := len(m.stack) - 1
	for i >= 0 && m.stack[i].intent == halyard.IntentTask {
		i--
	}
	var pv *pageView
	if i >= 0 {
		pv = m.stack[i]
	}
	before, at := m.anchor, m.anchorAt
	m.anchor, m.anchorAt = pv, i
	if before == nil || pv == before {
		return
	}
	if pv != nil && at == i && !slices.Contains(m.stack, before) && halyard.SamePage(before.sess.Path(), pv.sess.Path()) {
		return
	}
	for _, rg := range m.regions {
		if rg.transient && (len(rg.paths) > 0 || rg.baseFailed) {
			rg.paths = nil
			rg.baseFailed = false
			m.show(rg)
		}
	}
}
