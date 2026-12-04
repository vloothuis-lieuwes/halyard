package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// syncSide follows the side path of the top screen (spec 10.2): the page's
// side, or else the shell's. The side page and its stream are kept while
// the path stays the same, and kept while the top page loads.
func (m *model) syncSide() {
	top := m.top()
	if top == nil {
		return
	}
	// While the top page loads, keep the side page. A page that failed
	// to load has none of its own: use the shell's.
	if top.snap.Page == nil && top.snap.Gone == nil && top.snap.Err == nil {
		return
	}
	path := halyard.SidePath(top.snap.Page, m.shell)
	if strings.Contains(path, "#") {
		path = ""
	}
	if path == m.sidePath {
		return
	}
	if m.side != nil {
		m.side.cancel()
		m.side = nil
	}
	m.sidePath = path
	if path == "" {
		if m.navFocus && (m.shell == nil || len(m.shell.Nav) == 0) {
			m.navFocus = false
		}
		return
	}
	m.side = m.newPageView(path, true)
}

// sideShown reports whether the side pane shows. A side page that is gone,
// or that could not load, is not shown until the side path changes.
func (m *model) sideShown() bool {
	if m.side == nil {
		return false
	}
	s := m.side.snap
	return s.Gone == nil && !(s.Page == nil && s.Err != nil)
}

// hasLeft reports whether there is a left pane: the side page, or the
// shell nav.
func (m *model) hasLeft() bool {
	return m.sideShown() || m.shell != nil && len(m.shell.Nav) > 0
}

func (m *model) toggleFocus() {
	if m.hasLeft() {
		m.navFocus = !m.navFocus
	}
	if m.navFocus || len(m.stack) > 0 {
		return
	}
	m.navFocus = true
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

// goTo opens path from page view pv: on the main page it pushes a screen,
// on the side page it replaces the stack.
func (m *model) goTo(pv *pageView, path string) tea.Cmd {
	if pv.side {
		return m.reset(path)
	}
	m.open(path, false)
	return nil
}

// reset replaces the whole stack with path, as a shell nav entry does. When
// an open form has unsaved edits it asks first.
func (m *model) reset(path string) tea.Cmd {
	if !halyard.ValidPath(path) {
		m.setError("The server sent a path the app cannot open.")
		return nil
	}
	if m.form != nil && m.form.dirty() {
		mn := &menu{title: "Discard unsaved edits?", items: []menuItem{
			{label: "Keep editing", run: func(m *model) tea.Cmd {
				m.navFocus = false
				return nil
			}},
			{label: "Discard and open", decline: true, run: func(m *model) tea.Cmd {
				m.form = nil
				m.openNav(path)
				return nil
			}},
		}}
		return func() tea.Msg { return openMenuMsg{mn} }
	}
	m.form = nil
	m.openNav(path)
	return nil
}

// setLens picks the lens of page view pv after a change: the registered
// lens of its page when the page fits it, else none, and the list draws.
func (m *model) setLens(pv *pageView) {
	name, l, ok := m.r.lensFor(pv.snap.Page)
	if !ok {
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

func (m *model) lensEnv(pv *pageView) LensEnv {
	return LensEnv{
		Renderers: m.r,
		Perform:   func(a *halyard.Action, subject string) tea.Cmd { return m.perform(pv, a, subject) },
		Open:      func(path string) tea.Cmd { return m.goTo(pv, path) },
		Reset:     m.reset,
		Save:      m.save,
		OpenURL:   m.openURL,
		Choose:    m.choose,
	}
}

// lensView draws pv with its lens.
func (m *model) lensView(pv *pageView, width, height int) string {
	focused := m.navFocus == pv.side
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
	return strings.Join(lines, "\n")
}
