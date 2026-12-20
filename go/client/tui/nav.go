package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// follow applies navigation n to the screen stack (spec 10.1). Screens are
// page views, so two screens with the same path stay two screens. A
// terminal shows every intent alike; the intent is kept to send with
// submits. A path that is not valid leaves the stack as it is.
func (m *model) follow(n halyard.Nav) {
	if n.To != "" && !halyard.ValidPath(n.To) || n.Dismiss && n.Until != "" && !halyard.ValidPath(n.Until) {
		m.setError(T("The server sent a path the app cannot open."))
		return
	}
	revealed := false
	ret := ""
	if n.Dismiss {
		m.forward = nil
	}
	if n.Dismiss && len(m.stack) > 0 {
		ret = m.top().returnFocus
		revealed = m.dismiss(n.Until)
		if len(m.stack) == 0 {
			if home := m.home(); home != "" {
				m.push(home, "")
				revealed = false
			}
		}
	}
	if n.To != "" {
		top := m.top()
		switch n.Intent {
		case halyard.IntentTask:
			m.push(n.To, halyard.IntentTask)
		case halyard.IntentReplace:
			intent := ""
			if top != nil {
				intent = top.intent
			}
			m.open(n.To, top != nil)
			m.top().intent = intent
		default:
			if top != nil && top.sess.Path() == n.To {
				// The same page again: fetch it, push nothing.
				m.reload(top)
				break
			}
			m.push(n.To, "")
		}
		revealed = false
	}
	m.focus = ""
	if len(m.stack) == 0 && m.hasMenu() {
		m.focus = menuID
	}
	if n.To == "" {
		m.focusRegion(ret)
	}
	if revealed {
		m.reveal(m.top())
	}
}

// dismiss removes the top screen, or the screens above until, or replaces
// the top screen with until when no screen below has it (spec 10.1). It
// reports whether a screen that was there before is now on top.
func (m *model) dismiss(until string) bool {
	n := len(m.stack)
	if until == "" {
		m.top().close()
		m.stack = m.stack[:n-1]
		return len(m.stack) > 0
	}
	for i := n - 2; i >= 0; i-- {
		if m.stack[i].sess.Path() == until {
			for _, p := range m.stack[i+1:] {
				p.close()
			}
			m.stack = m.stack[:i+1]
			return true
		}
	}
	m.open(until, true)
	m.top().intent = ""
	return false
}

// reveal handles a screen that becomes current again (spec 10.1): a page
// whose stream answered 204 is fetched again; the others kept their
// stream open.
func (m *model) reveal(pv *pageView) {
	if pv == nil {
		return
	}
	pv.revealed = true
	m.reloadStatic(pv)
	m.dismissGone(pv)
}

// dismissGone dismisses a revealed screen whose page is not found (spec
// 10.1), unless it is the only screen.
func (m *model) dismissGone(pv *pageView) {
	if !pv.revealed || pv != m.top() || len(m.stack) < 2 || pv.snap.Gone == nil {
		return
	}
	if c := pv.snap.Gone.Code; c != halyard.CodeNotFound && c != "gone" {
		return
	}
	m.top().close()
	m.stack = m.stack[:len(m.stack)-1]
	m.reveal(m.top())
}

// focusRegion moves the focus to region id when it still shows a page,
// such as the region a closed task was opened from.
func (m *model) focusRegion(id string) {
	if id == "" {
		return
	}
	if rg := m.regionByID(id); rg != nil && rg.pv != nil {
		m.focus = id
	}
}

// push opens path as a new screen with intent.
func (m *model) push(path, intent string) {
	m.open(path, false)
	if top := m.top(); top != nil && top.sess.Path() == path {
		top.intent = intent
	}
}

// reload fetches pv's page again in the background.
func (m *model) reload(pv *pageView) {
	go func() { _ = pv.sess.Load(m.ctx) }()
}

// home is the shell's home path, else the first entry of the menu.
func (m *model) home() string {
	if m.shell == nil {
		return ""
	}
	if m.shell.Home != "" {
		return m.shell.Home
	}
	if es := m.menuEntries(); len(es) > 0 {
		return es[0].Path
	}
	return ""
}

// stackOf is the screen stack to send with a submit from pv: the screens up
// to pv, or none for a region page or a screen no longer on the stack.
func (m *model) stackOf(pv *pageView) []halyard.Screen {
	for i, p := range m.stack {
		if p == pv {
			return m.screens()[:i+1]
		}
	}
	return nil
}

// maxForward is the number of screens forward remembers.
const maxForward = 20

// userBack goes back because the user asked to, with esc, backspace or
// [. The screen it closes can be opened again with forward, unless it
// was a task: a task belongs to its anchor (spec 10.2.4) and is not
// replayed out of order.
func (m *model) userBack() {
	if len(m.stack) > 1 {
		if top := m.top(); top.intent != halyard.IntentTask {
			m.forward = append(m.forward, top.sess.Path())
			if n := len(m.forward); n > maxForward {
				m.forward = slices.Clone(m.forward[n-maxForward:])
			}
		}
	}
	m.back()
}

// goForward opens the screen the user last left with back, as a new
// screen: the page is fetched again, so it shows current data and the
// server checks access anew.
func (m *model) goForward() tea.Cmd {
	n := len(m.forward)
	if n == 0 {
		return nil
	}
	path, rest := m.forward[n-1], slices.Clone(m.forward[:n-1])
	return m.askDirty(func(m *model) {
		m.open(path, false)
		m.forward = rest
	})
}

// A menu-only sidebar yields its space while a detail pane is open.
// Keep the user's session preference separate from this temporary change.
func (m *model) boxMenu() bool {
	return m.hideSidebar || m.width < menuColumnWidth ||
		m.width < menuWithDetailWidth && len(m.shownRegions(Trailing)) > 0
}

func (m *model) menuBoxed() bool {
	if !m.boxMenu() || !m.hasMenu() {
		return false
	}
	lead := m.shownRegions(Leading)
	return len(lead) == 1 && lead[0].entry.ID == menuID
}

// toggleMenu gives the menu the keyboard, or gives it back to the pane
// that had it.
func (m *model) toggleMenu() {
	if !m.hasMenu() {
		return
	}
	if m.focus == menuID {
		m.leaveMenu()
		return
	}
	m.menuFrom, m.focus = m.focus, menuID
}

// leaveMenu gives the keyboard back to the pane that had it before the
// menu, or to the main screen.
func (m *model) leaveMenu() {
	m.focus = m.menuFrom
	if m.focus == menuID {
		m.focus = ""
	}
	m.fixFocus()
}
