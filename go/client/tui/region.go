package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/shell"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

// menuID is the id of the region that shows the menu page (spec 10.6),
// and the focus value of its pane. It breaks the region id grammar, so no
// region entry and no action can name it.
const menuID = "_menu"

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
	// openers holds what opened each page of paths, or nil (spec 10.2.3,
	// Toggle). It has the length of paths.
	openers []*opener
	// pv shows the top of paths, or entry.Path when paths is empty.
	pv *pageView
	// baseFailed is set when entry.Path answered gone: the region stays
	// empty until the regions of the screen change (spec 10.2.6).
	baseFailed bool
}

// opener is what the user activated to open a page in a region: an open
// action on a page, or a menu entry (spec 10.2.3, Toggle).
type opener struct {
	// action and subject are the open action's id and the block or form it
	// acts on. entry is the path of a menu entry. One of action and entry
	// is set.
	action, subject, entry string
	// pane had the focus: "" for the main screen or a region id. page is
	// the path of the page in pane, and row the id of its selected row.
	pane, page, row string
}

// same reports whether o and p are the same opener. An action is the same
// on the same page with another query.
func (o *opener) same(p *opener) bool {
	if o.entry != "" || p.entry != "" {
		return o.entry == p.entry
	}
	return o.action == p.action && o.subject == p.subject && o.pane == p.pane && shell.SamePage(o.page, p.page)
}

// actionOpener is the opener of action id on subject, run from page view
// pv.
func actionOpener(pv *pageView, id, subject string) *opener {
	row := pv.selectedID()
	if row == "" {
		row = subject
	}
	return &opener{action: id, subject: subject, pane: pv.region, page: pv.sess.Path(), row: row}
}

// entryOpener is the opener of the menu entry with path, activated with
// the focus where it is now.
func (m *model) entryOpener(path string) *opener {
	op := &opener{entry: path, pane: m.focus}
	if pv := m.focusedPV(); pv != nil {
		op.page, op.row = pv.sess.Path(), pv.selectedID()
	}
	return op
}

// alignOpeners returns the openers for region stack next, which was old
// with openers ops. A page at the same place that is the same page keeps
// its opener, also after an update in place (spec 10.2.3).
func alignOpeners(old []string, ops []*opener, next []string) []*opener {
	out := make([]*opener, len(next))
	for i := range next {
		if i < len(old) && i < len(ops) && shell.SamePage(old[i], next[i]) {
			out[i] = ops[i]
		}
	}
	return out
}

// setOpener records op as the opener of the top page of region id.
func (m *model) setOpener(id string, op *opener) {
	if rg := m.regionByID(id); rg != nil && op != nil && len(rg.openers) > 0 {
		rg.openers[len(rg.openers)-1] = op
	}
}

// toggle closes the page of overlay region id that op opened, and the
// pages above it, when that page is still in the region stack (spec
// 10.2.3, Toggle). It reports whether it did.
func (m *model) toggle(id string, op *opener) (tea.Cmd, bool) {
	rg := m.regionByID(id)
	if rg == nil || rg.place != Overlay || op == nil {
		return nil, false
	}
	i := slices.IndexFunc(rg.openers, func(o *opener) bool { return o != nil && o.same(op) })
	if i < 0 {
		return nil, false
	}
	return m.closeFrom(rg, i), true
}

// closeFrom closes page i of the region stack of rg and the pages above
// it, after asking about unsaved edits.
func (m *model) closeFrom(rg *region, i int) tea.Cmd {
	return m.askLeave([]*pageView{rg.pv}, T("Discard and close"), func(m *model) {
		if i >= len(rg.paths) || m.regionByID(rg.entry.ID) != rg {
			return
		}
		op := rg.openers[i]
		rg.paths, rg.openers = rg.paths[:i], rg.openers[:i]
		m.show(rg)
		if rg.place != Leading {
			m.returnFocus(rg, op)
		}
	})
}

// escRegion is the side region whose top page esc on the main screen
// closes, or nil: the last overlay region that holds a page of its stack
// (spec 10.2.3), else the last trailing region that does and is drawn,
// such as a detail panel. The menu and the leading regions do not count.
func (m *model) escRegion() *region {
	for _, place := range []Placement{Overlay, Trailing} {
		rs := m.shownRegions(place)
		for i := len(rs) - 1; i >= 0; i-- {
			if len(rs[i].paths) > 0 && (place == Overlay || m.width >= narrowWidth) {
				return rs[i]
			}
		}
	}
	return nil
}

// returnFocus moves the focus after the user closed a page of overlay or
// trailing region rg that op opened (spec 10.2.3, Focus after a close): to the row
// that had it when op was activated, else to the block op acts on, else to
// the page left in rg, else to the main screen.
func (m *model) returnFocus(rg *region, op *opener) {
	if op != nil && m.focusOpener(op) {
		return
	}
	if rg.pv != nil {
		m.focus = rg.entry.ID
		return
	}
	m.focus = ""
	m.fixFocus()
}

// focusOpener moves the focus and the cursor to where op was activated,
// when that page is still shown. It reports whether it did.
func (m *model) focusOpener(op *opener) bool {
	var pv *pageView
	if op.pane == "" {
		pv = m.top()
	} else if rg := m.regionByID(op.pane); rg != nil {
		pv = rg.pv
	}
	if pv == nil || !shell.SamePage(pv.sess.Path(), op.page) {
		return false
	}
	if pv.page == nil {
		// The page loads: select the row once it is there.
		pv.pendingSel = op.row
		m.focus = op.pane
		return true
	}
	for _, id := range []string{op.row, op.subject} {
		if id != "" && m.selectID(pv, id) {
			m.focus = op.pane
			return true
		}
	}
	return false
}

// selectID moves the cursor of pv to the row of block or markup id. It
// reports whether the row is there.
func (m *model) selectID(pv *pageView, id string) bool {
	if pv.lens != nil {
		var ok bool
		m.guard(pv, func() { ok = pv.lens.Select(id) })
		return ok
	}
	for i, r := range pv.rows {
		if pv.stop(i) && r.id() == id {
			pv.sel = i
			return true
		}
	}
	return false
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

// closeTop closes the top page of the region stack of rg. On an overlay
// the focus then returns to the page's opener.
func (m *model) closeTop(rg *region) {
	n := len(rg.paths)
	if n == 0 {
		return
	}
	op := rg.openers[n-1]
	rg.paths, rg.openers = rg.paths[:n-1], rg.openers[:n-1]
	m.show(rg)
	if rg.place == Overlay {
		m.returnFocus(rg, op)
	}
}

// failed removes the page rg shows after it answered gone (spec 10.2.6).
func (m *model) failed(rg *region) {
	if n := len(rg.paths); n == 0 {
		rg.baseFailed = true
	} else {
		rg.paths, rg.openers = rg.paths[:n-1], rg.openers[:n-1]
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

// entries returns the region entries of the current regions, without the
// menu, which no action opens a page in.
func (m *model) entries() []halyard.Region {
	var out []halyard.Region
	for _, rg := range m.regions {
		if rg.entry.ID != menuID {
			out = append(out, rg.entry)
		}
	}
	return out
}

// stacks returns the region stacks of the current regions, without the
// menu.
func (m *model) stacks() shell.RegionStacks {
	out := shell.RegionStacks{}
	for _, rg := range m.regions {
		if rg.entry.ID != menuID {
			out[rg.entry.ID] = rg.paths
		}
	}
	return out
}

// menuRegion returns the region that shows the menu, or nil.
func (m *model) menuRegion() *region {
	return m.regionByID(menuID)
}

// hasMenu reports whether the menu shows.
func (m *model) hasMenu() bool {
	rg := m.menuRegion()
	return rg != nil && rg.pv != nil
}

// anchorPV returns the page view of the anchor: the last screen that is
// not a task (spec 10.2.4), or nil.
func (m *model) anchorPV() *pageView {
	for i := len(m.stack) - 1; i >= 0; i-- {
		if m.stack[i].intent != halyard.IntentTask {
			return m.stack[i]
		}
	}
	return nil
}

// followMenu shows the menu of the anchor's page (spec 10.6), so a task
// does not change it. While that page loads, or when it fails or is gone,
// the menu stays as it is.
func (m *model) followMenu() {
	a := m.anchorPV()
	if a == nil || a.snap.Page == nil {
		return
	}
	p := a.snap.Page
	if p.Menu != "" && !halyard.ValidPath(p.Menu) && a.menuLogged != p.Position {
		a.menuLogged = p.Position
		m.r.log.Warn("page menu breaks the path rules", "path", Line(clip(a.sess.Path(), 512)))
	}
	m.syncMenu(shell.MenuOf(m.shell, p))
}

// syncMenu makes path the menu of the screen (spec 10.6). The menu is
// drawn as the first leading region, with rule reset, showing 1 page. With
// the same path it keeps its page, its stream and an update in place;
// another path shows the new menu; "" closes it.
func (m *model) syncMenu(path string) {
	rg := m.menuRegion()
	if rg != nil && rg.entry.Path == path {
		return
	}
	if rg != nil {
		if rg.pv != nil {
			rg.pv.close()
			rg.pv = nil
		}
		m.regions = slices.DeleteFunc(m.regions, func(r *region) bool { return r == rg })
	}
	if path == "" {
		m.fixFocus()
		return
	}
	rg = &region{entry: halyard.Region{ID: menuID, Path: path}, place: Leading, rule: shell.RegionReset}
	m.regions = append([]*region{rg}, m.regions...)
	m.show(rg)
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
	m.followMenu()
	var after []halyard.Region
	for _, e := range shell.RegionsOf(top.snap.Page, m.shell) {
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
	kept := shell.RegionKeep(m.entries(), after, m.stacks())
	old := map[string]*region{}
	var next []*region
	for _, rg := range m.regions {
		if rg.entry.ID == menuID {
			next = append(next, rg)
			continue
		}
		old[rg.entry.ID] = rg
	}
	for _, e := range after {
		if rg := old[e.ID]; rg != nil && rg.entry.Type == e.Type && rg.entry.Path == e.Path {
			delete(old, e.ID)
			rg.entry = e
			next = append(next, rg)
			continue
		}
		reg := m.r.regions[e.Type]
		rg := &region{entry: e, place: reg.place, rule: reg.rule, transient: reg.transient, paths: kept[e.ID]}
		rg.openers = make([]*opener, len(rg.paths))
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

// focusTargets lists what tab cycles through: the left pane, the overlay
// regions, the main screen, then the trailing regions.
func (m *model) focusTargets() []string {
	var out []string
	for _, rg := range m.shownRegions(Leading) {
		out = append(out, rg.entry.ID)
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
		if len(m.stack) == 0 && m.hasMenu() {
			m.focus = menuID
		}
	}
}

// focusedRegion returns the region that has the focus, or nil.
func (m *model) focusedRegion() *region {
	if m.focus == "" {
		return nil
	}
	return m.regionByID(m.focus)
}

// formFocused reports whether an open form takes keys: the pane it
// belongs to has the focus.
func (m *model) formFocused() bool {
	if m.form == nil {
		return false
	}
	if rg := m.focusedRegion(); rg != nil {
		return m.form.owner() == rg.entry.ID
	}
	return m.form.owner() == ""
}

// focusedPV returns the page view that has the focus, or nil.
func (m *model) focusedPV() *pageView {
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
	m.forward = nil
	if revealed {
		m.reveal(m.top())
	}
}

// setStacks shows the region stacks st. A region whose stack changed, or
// region again, shows its page anew.
func (m *model) setStacks(st shell.RegionStacks, again string) {
	for _, rg := range m.regions {
		if rg.entry.ID == menuID {
			continue
		}
		if !slices.Equal(rg.paths, st[rg.entry.ID]) || rg.entry.ID == again {
			next := st[rg.entry.ID]
			rg.openers = alignOpeners(rg.paths, rg.openers, next)
			rg.paths = next
			if n := len(rg.paths); n > maxRegionStack {
				rg.paths, rg.openers = rg.paths[n-maxRegionStack:], rg.openers[n-maxRegionStack:]
			}
			m.show(rg)
		}
	}
}

// menuScreen maps only ordinary region opens, preserving task navigation.
func (m *model) menuScreen(e action.MenuEntry) string {
	if m.r != nil && m.r.MenuScreen != nil && e.Action != nil && e.Action.Region != "" && e.Action.Intent == "" {
		if path := m.r.MenuScreen(e.Action.Region, e.Path); halyard.ValidPath(path) {
			return path
		}
	}
	return ""
}

// openMenuScreen keeps the previous screen for Back, but drops details
// belonging to it. Ask before discarding drafts in those panels.
func (m *model) openMenuScreen(path string) tea.Cmd {
	var leaving []*pageView
	for _, rg := range m.regions {
		if rg.place != Leading && len(rg.paths) > 0 && rg.pv != nil {
			leaving = append(leaving, rg.pv)
		}
	}
	return m.askLeave(leaving, T("Discard and open"), func(m *model) {
		for _, rg := range m.regions {
			if rg.place != Leading && len(rg.paths) > 0 {
				rg.paths, rg.openers = nil, nil
				m.show(rg)
			}
		}
		m.follow(halyard.Nav{To: path})
		m.top().menuRoot = true
	})
}

// openEntry opens menu entry e as 10.6 says under "Choosing an entry":
// in its region when the current screen has it and no task is on top,
// else as a task with intent task, else as a new stack, after asking
// about unsaved edits. Choosing it again fetches the region page or the
// screen anew, except in an overlay, where it closes the page it opened.
func (m *model) openEntry(e action.MenuEntry) tea.Cmd {
	// An entry to the menu page's own path with another query updates the
	// menu in place, before the rules for choosing an entry (spec 10.6).
	if rg := m.menuRegion(); rg != nil && rg.pv != nil && shell.SamePage(rg.pv.sess.Path(), e.Path) {
		m.menuInPlace(rg, e.Path)
		return nil
	}
	if path := m.menuScreen(e); path != "" {
		return m.openMenuScreen(path)
	}
	task := m.top() != nil && m.top().intent == halyard.IntentTask
	if st, ok := shell.MenuOpen(m.entries(), m.stacks(), e.Path, e.Action, task); ok {
		op := m.entryOpener(e.Path)
		if cmd, ok := m.toggle(e.Action.Region, op); ok {
			return cmd
		}
		return m.askDirty(func(m *model) {
			m.setStacks(st, e.Action.Region)
			m.setOpener(e.Action.Region, op)
			m.focus = ""
		})
	}
	if e.Action.Intent == halyard.IntentTask {
		// A task opens over the screen and drops nothing.
		m.follow(halyard.Nav{To: e.Path, Intent: halyard.IntentTask})
		return nil
	}
	return m.askLeave(m.stack, T("Discard and open"), func(m *model) {
		m.openNav(e.Path)
		m.focus = ""
	})
}

// menuPage holds what a client reads from the menu page (spec 10.4,
// 10.6): its entries in block order, its main entries and its keys.
type menuPage struct {
	entries, main []action.MenuEntry
	keys          map[string]string
}

// shownMenu returns what the menu page shows, or nothing while it has no
// page.
func (m *model) shownMenu() menuPage {
	if rg := m.menuRegion(); rg != nil && rg.pv != nil {
		return rg.pv.menu
	}
	return menuPage{}
}

// menuEntries returns the entries of the menu page, or nil while it has
// none.
func (m *model) menuEntries() []action.MenuEntry {
	return m.shownMenu().entries
}

// currentEntry returns the block id of the entry of menu page pv to mark
// as current for the anchor (spec 10.6), or "".
func (m *model) currentEntry(pv *pageView) string {
	a := m.anchorPV()
	if a == nil {
		return ""
	}
	entries := pv.menu.entries
	if m.r != nil && m.r.MenuScreen != nil {
		entries = slices.Clone(entries)
		for i, e := range entries {
			if path := m.menuScreen(e); path != "" {
				entries[i].Path, entries[i].Action = path, nil
			}
		}
	}
	if i := shell.CurrentEntry(entries, a.sess.Path()); i >= 0 {
		return pv.menu.entries[i].ID
	}
	return ""
}

// entryOf returns the menu entry whose block is subject when a, an action
// of the menu page pv, is its entry action.
func (m *model) entryOf(pv *pageView, a *halyard.Action, subject string) (action.MenuEntry, bool) {
	if pv.region != menuID {
		return action.MenuEntry{}, false
	}
	for _, e := range pv.menu.entries {
		if e.ID == subject && e.Action.ID == a.ID {
			return e, true
		}
	}
	return action.MenuEntry{}, false
}

// menuInPlace replaces the menu page of rg with path, an update in place
// that lasts until the menu of the screen changes (spec 10.6).
func (m *model) menuInPlace(rg *region, path string) {
	rg.paths, rg.openers = []string{path}, []*opener{nil}
	m.show(rg)
}

// goTo opens path from page view pv. in is the region the action names,
// or "", intent the action's intent, and op what the user activated, or
// nil. On the main page it
// pushes a screen; on a region page it follows the region's rule (spec
// 10.2.5). Activating the opener of a page of an overlay again closes that
// page (spec 10.2.3).
func (m *model) goTo(pv *pageView, path, in, intent string, op *opener) tea.Cmd {
	if in == menuID {
		in = ""
	}
	if in != "" {
		if cmd, ok := m.toggle(in, op); ok {
			return cmd
		}
		if st, ok := shell.RegionOpen(m.entries(), m.stacks(), pv.region, &halyard.Action{Kind: halyard.KindOpen, To: path, Region: in}); ok {
			// An update in place drops nothing (spec 10.2.3).
			if in == pv.region && shell.SamePage(pv.sess.Path(), path) {
				m.setStacks(st, "")
				return nil
			}
			return m.askDirty(func(m *model) {
				m.setStacks(st, "")
				m.setOpener(in, op)
				m.narrowFocus(in)
			})
		}
	}
	if rg := m.regionOf(pv); rg != nil {
		// A task opens over the screen (spec 10.1), never in place.
		if intent == halyard.IntentTask {
			return m.regionNav(rg, halyard.Nav{To: path, Intent: intent})
		}
		// The same page with another query updates the menu page in place
		// until the menu of the screen changes (spec 10.6).
		if rg.entry.ID == menuID && in == "" && shell.SamePage(pv.sess.Path(), path) {
			m.menuInPlace(rg, path)
			return nil
		}
		// The same page with another query updates the region page in place (spec 10.2.3).
		if in == "" {
			if st, ok := shell.RegionInPlace(m.entries(), m.stacks(), rg.entry.ID, len(rg.paths)-1, path); ok {
				m.setStacks(st, "")
				return nil
			}
		}
		return m.regionNav(rg, halyard.Nav{To: path, Intent: intent})
	}
	if intent != "" {
		m.follow(halyard.Nav{To: path, Intent: intent})
		return nil
	}
	m.open(path, false)
	return nil
}

// narrowFocus gives the keyboard to region id when it is a side region
// and the screen is too narrow to draw it beside the main column
// (layout.go): there it is drawn only while it has the keyboard, so a
// page the user opened in it would not show otherwise.
func (m *model) narrowFocus(id string) {
	if m.width >= narrowWidth {
		return
	}
	if rg := m.regionByID(id); rg != nil && rg.place != Leading {
		m.focus = id
	}
}

// regionNav applies navigation n from the page region rg shows.
func (m *model) regionNav(rg *region, n halyard.Nav) tea.Cmd {
	if n.To != "" && !halyard.ValidPath(n.To) {
		m.setError(T("The server sent a path the app cannot open."))
		return nil
	}
	sc, closeTop := shell.RegionNavigate(rg.rule, m.screens(), n)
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

// quit ends the app, asking first when a form or any open page, on the
// stack or in a region, has unsaved edits. ctrl+c never asks.
func (m *model) quit() tea.Cmd {
	pvs := slices.Clone(m.stack)
	for _, rg := range m.regions {
		if rg.pv != nil {
			pvs = append(pvs, rg.pv)
		}
	}
	if !(m.form != nil && m.form.dirty() || slices.ContainsFunc(pvs, (*pageView).hasUnsaved)) {
		return tea.Quit
	}
	mn := &menu{title: T("Discard unsaved edits?"), items: []menuItem{
		{label: T("Keep editing"), run: func(*model) tea.Cmd { return nil }},
		{label: T("Discard and quit"), decline: true, run: func(*model) tea.Cmd { return tea.Quit }},
	}}
	return func() tea.Msg { return openMenuMsg{mn} }
}

// resetFrom replaces the whole stack with path, as a menu entry does,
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
		Renderers: pv.rs,
		Perform:   func(a *halyard.Action, subject string) tea.Cmd { return m.perform(pv, a, subject) },
		Open:      func(path string) tea.Cmd { return m.goTo(pv, path, "", "", nil) },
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
	if pv != nil && at == i && !slices.Contains(m.stack, before) && shell.SamePage(before.sess.Path(), pv.sess.Path()) {
		return
	}
	for _, rg := range m.regions {
		if rg.transient && (len(rg.paths) > 0 || rg.baseFailed) {
			rg.paths, rg.openers = nil, nil
			rg.baseFailed = false
			m.show(rg)
		}
	}
}
