package tui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
	"github.com/vloothuis-lieuwes/halyard/go/client/shell"
)

// KeyHint is a key a lens or a block control handles now, for the key bar. Keys are Bubble
// Tea key names, such as "h" or "left"; the bar draws them joined by "/".
// Label is the text the bar shows, in the user's language (see [Lang]);
// "" takes the keys without showing them. A label may hold server text:
// the app cleans and cuts it.
type KeyHint struct {
	Keys  []string
	Label string
}

// moveKeys reach a lens without being listed: they move its selection.
var moveKeys = []string{"up", "down", "left", "right", "j", "k", "g", "G", "home", "end", "pgup", "pgdown", "ctrl+d", "ctrl+u"}

// earlyKeys are handled before a lens sees a key.
var earlyKeys = append([]string{"q", "?", "tab", "shift+tab", "ctrl+b", "f6", "ctrl+c", ":", "ctrl+k"}, appKeys...)

// Limits on the key bar.
const (
	maxLensHints = 4
	maxHintLabel = 24
)

// dangerDelay is how long a danger action ignores its key after it
// appears under it (core 6.1.4 rule 4 does the same for vocabulary kinds).
var dangerDelay = 500 * time.Millisecond

// namedKeys are the key names Bubble Tea sends, besides one character
// and f1 to f12.
var namedKeys = []string{"enter", "tab", "backspace", "esc", "space", "up", "down", "left", "right", "home", "end", "pgup", "pgdown", "delete", "insert"}

// sendable reports whether Bubble Tea can send key k: one character, a
// named key, or f1 to f12, after ctrl+, alt+ or shift+ in that order.
func sendable(k string) bool {
	parts := strings.Split(k, "+")
	if len(parts) > 1 && parts[len(parts)-1] == "" {
		parts = append(parts[:len(parts)-2], "+")
	}
	last := parts[len(parts)-1]
	order := map[string]int{"ctrl": 1, "alt": 2, "shift": 3}
	prev := 0
	for _, m := range parts[:len(parts)-1] {
		o := order[m]
		if o <= prev {
			return false
		}
		prev = o
	}
	switch {
	case len([]rune(last)) == 1:
		r := []rune(last)[0]
		return r != ' ' && unicode.IsGraphic(r) && !unicode.In(r, unicode.Cf)
	case slices.Contains(namedKeys, last):
		return true
	case len(last) >= 2 && last[0] == 'f':
		n := 0
		for _, c := range last[1:] {
			if c < '0' || c > '9' {
				return false
			}
			n = n*10 + int(c-'0')
		}
		return n >= 1 && n <= 12 && last[1] != '0'
	}
	return false
}

// lensKeys returns the labelled keys of pv's lens, the keys it takes, and
// the label it gives enter, if any.
func (m *model) lensKeys(pv *pageView) (hints []KeyHint, taken map[string]bool, enter string) {
	if pv.lens == nil {
		return nil, nil, ""
	}
	var list []KeyHint
	if !m.guard(pv, func() { list = pv.lens.Keys() }) {
		return nil, nil, ""
	}
	taken = map[string]bool{}
	for _, k := range moveKeys {
		taken[k] = true
	}
	for _, h := range list {
		var keys []string
		for _, k := range h.Keys {
			if k == "enter" && enter == "" && h.Label != "" {
				enter = barLabel(h.Label)
				continue
			}
			if !sendable(k) || slices.Contains(earlyKeys, k) {
				continue
			}
			if !taken[k] || slices.Contains(moveKeys, k) {
				keys = append(keys, k)
			}
			taken[k] = true
		}
		if len(keys) > 0 && h.Label != "" {
			hints = append(hints, KeyHint{Keys: keys, Label: barLabel(h.Label)})
		}
	}
	return hints, taken, enter
}

// lensTakes reports whether the lens of pv gets key s.
func (m *model) lensTakes(pv *pageView, s string) bool {
	if slices.Contains(moveKeys, s) {
		return true
	}
	_, taken, _ := m.lensKeys(pv)
	return taken[s]
}

// binding is an action a key runs on the focused page.
type binding struct {
	key     string
	action  *halyard.Action
	subject string
	page    bool
}

// bindings returns the actions the keys of pv run, in the order the key
// handler tries them: the selection's, then the page's. A key the lens
// or a block control takes, a reserved key and a key of a vocabulary kind (spec 6.1.4) bind
// nothing; the first action with a key wins.
func (m *model) bindings(pv *pageView) []binding {
	if pv.res == nil || pv.page == nil {
		return nil
	}
	_, taken, _ := m.lensKeys(pv)
	control := pv.selectedControl().takes
	used := map[string]bool{}
	var out []binding
	add := func(a *halyard.Action, subject string, page bool) {
		k := a.Key
		if k == "" || used[k] || taken[k] || control[k] || slices.Contains(reserved, k) || halyard.IsVocabularyKind(a.Kind) || !sendable(k) {
			return
		}
		used[k] = true
		out = append(out, binding{key: k, action: a, subject: subject, page: page})
	}
	if r, ok := pv.selected(); ok {
		for _, a := range pv.actionsOf(r) {
			add(a, r.id(), false)
		}
	}
	for _, a := range pv.res.PageActions() {
		add(a, pv.page.Subject, true)
	}
	return out
}

// dangerKey returns the identity of a danger binding, for the delay
// after it appears.
func dangerKey(b binding) string {
	return b.subject + "\x00" + b.action.ID + "\x00" + b.key
}

// noteDanger records when each danger binding of pv was first drawn.
func noteDanger(pv *pageView, binds []binding, now time.Time) {
	seen := map[string]time.Time{}
	for _, b := range binds {
		if !isDanger(b.action) {
			continue
		}
		k := dangerKey(b)
		if t, ok := pv.dangerSeen[k]; ok {
			seen[k] = t
		} else {
			seen[k] = now
		}
	}
	pv.dangerSeen = seen
}

// tooSoon reports whether danger binding b appeared too recently for its
// key to run it: a live update may have just put it under the key.
func tooSoon(pv *pageView, b binding, now time.Time) bool {
	if !isDanger(b.action) {
		return false
	}
	t, ok := pv.dangerSeen[dangerKey(b)]
	if !ok {
		if pv.dangerSeen == nil {
			pv.dangerSeen = map[string]time.Time{}
		}
		pv.dangerSeen[dangerKey(b)] = now
		return true
	}
	return now.Sub(t) < dangerDelay
}

// barLabel cleans and cuts a label for the key bar: one line, no "·" so
// it cannot look like several hints, at most maxHintLabel cells.
func barLabel(s string) string {
	s = strings.ReplaceAll(Line(s), "·", " ")
	return ansi.Truncate(s, maxHintLabel, "…")
}

// keyGlyph draws a key name for the bar.
func keyGlyph(k string) string {
	switch k {
	case "left":
		return "←"
	case "right":
		return "→"
	case "up":
		return "↑"
	case "down":
		return "↓"
	case "space":
		return T("space")
	}
	return k
}

// hint is one entry of the key bar.
type hint struct {
	key, label string
	danger     bool
	// menu draws the label first: "Name ▸ x/y".
	menu bool
}

func (h hint) String() string {
	label := Styles.Dim.Render(h.label)
	if h.danger {
		label = Styles.Problem.Render(h.label)
	}
	switch {
	case h.key == "":
		return label
	case h.menu:
		return label + " " + Styles.Key.Render(h.key)
	case h.label == "":
		return Styles.Key.Render(h.key)
	}
	return Styles.Key.Render(h.key) + " " + label
}

var hintSep = " · "

// fit draws left, then as many hints as fit in width in their order,
// then pin at the right end when pin is set. The first hint that does
// not fit ends the list. When even pin does not fit, left is cut.
func fit(width int, left string, hints []hint, pin *hint) string {
	sep := Styles.Dim.Render(hintSep)
	pinS := ""
	if pin != nil {
		pinS = pin.String()
	}
	room := width - lipgloss.Width(left) - 2
	if pinS != "" {
		room -= lipgloss.Width(pinS)
	}
	var parts []string
	used := 0
	for _, h := range hints {
		s := h.String()
		w := lipgloss.Width(s)
		if len(parts) > 0 || pinS != "" {
			w += lipgloss.Width(hintSep)
		}
		if used+w > room {
			break
		}
		parts = append(parts, s)
		used += w
	}
	body := strings.Join(parts, sep)
	if pinS != "" {
		if body != "" {
			body += sep
		}
		body += pinS
	}
	if room < 0 && pinS != "" {
		left = ansi.Truncate(left, max(0, width-lipgloss.Width(pinS)-2), "…")
	}
	if left == "" {
		return lipgloss.NewStyle().MaxWidth(width).Render(" " + body)
	}
	return lipgloss.NewStyle().MaxWidth(width).Render(left + "  " + body)
}

// helpHint is the hint that is always visible where ? opens the help.
func helpHint() *hint { return &hint{key: "?", label: T("help")} }

// footer is the bottom line: the stream state, the status message, and
// the keys that work now (proposal context-key-bar).
func (m *model) footer() string {
	if m.note != nil {
		return lipgloss.NewStyle().MaxWidth(m.width).Render(m.note.in.View() + Styles.Dim.Render("  "+T("enter save · esc cancel")))
	}
	left := m.footerState()
	if st := m.footerStatus(); st != "" {
		if left != "" {
			left += Styles.Dim.Render(" · ")
		}
		left += st
	}
	switch {
	case m.help:
		return fit(m.width, left, []hint{{key: "j/k", label: T("scroll")}, {label: T("any other key closes")}}, nil)
	case m.menu != nil:
		return fit(m.width, left, m.menu.hints(), nil)
	case m.formFocused():
		return fit(m.width, left, []hint{{label: m.form.hint()}}, nil)
	case m.textSel != nil:
		return fit(m.width, left, m.selectHints(), helpHint())
	}
	return fit(m.width, left, m.keyHints(), helpHint())
}

// footerState is the stream state of the focused page, then a loading
// sign while a page is slow (loading.go).
func (m *model) footerState() string {
	state := m.streamState()
	if m.loading() {
		if state != "" {
			state += Styles.Dim.Render(" · ")
		}
		state += Styles.Dim.Render(T("Loading…"))
	}
	return state
}

// staleDelay is how long a stream may fail before the app says the page
// may not be up to date (spec 11, stream status).
var staleDelay = 3 * time.Second

// noteFailing keeps when the stream of pv started to fail with an error,
// and draws again once that has lasted staleDelay.
func (m *model) noteFailing(pv *pageView) {
	if pv.snap.Stream != session.Reconnecting || pv.snap.Err == nil {
		pv.failing = time.Time{}
		return
	}
	if !pv.failing.IsZero() {
		return
	}
	pv.failing = time.Now()
	time.AfterFunc(staleDelay, func() { m.send(loadTickMsg{}) })
}

// stale reports whether pv may not be up to date: its stream has failed
// for staleDelay, or the page drawn in its place failed to load.
func (pv *pageView) stale() bool {
	return !pv.failing.IsZero() && time.Since(pv.failing) >= staleDelay
}

// streamState is what the key bar says about the stream of the focused
// page, or of the page drawn in its place while it loads. A live, static
// or connecting page says nothing: that is the normal state (spec 11).
func (m *model) streamState() string {
	pv := drawn(m.focusedPV())
	if pv == nil {
		pv = drawn(m.top())
	}
	if pv == nil {
		return ""
	}
	var state string
	switch {
	case pv.snap.Gone != nil:
		state = Styles.Problem.Render(T("✗ gone"))
	case pv.stale():
		state = Styles.Warning.Render(T("▲ not up to date")) + Styles.Dim.Render(" · ") + Styles.Key.Render("r") + " " + Styles.Dim.Render(T("try again"))
	}
	if pv.snap.Pending > 0 {
		if state != "" {
			state += Styles.Dim.Render(" · ")
		}
		state += Styles.Dim.Render(fmt.Sprintf(T("%d pending"), pv.snap.Pending))
	}
	return state
}

func (m *model) footerStatus() string {
	if m.status == "" {
		return ""
	}
	if m.isError {
		return Styles.Problem.Render(m.status)
	}
	return m.status
}

// menuKeyHints are the usable keys of the menu (spec 10.4), with their
// entry labels, in block order.
func (m *model) menuKeyHints() []hint {
	mp := m.shownMenu()
	keys := maps.Clone(mp.keys)
	var hs []hint
	for _, e := range mp.entries {
		if k := e.Action.Key; k != "" && keys[k] == e.Path {
			hs = append(hs, hint{key: k, label: barLabel(e.Label)})
			delete(keys, k)
		}
	}
	return hs
}

// mainHints are the main entries of the menu that have a usable key, as
// "g key" hints (spec 10): a terminal keeps them in reach in its key bar.
func (m *model) mainHints() []hint {
	mp := m.shownMenu()
	var hs []hint
	for _, e := range mp.main {
		if k := e.Action.Key; k != "" && mp.keys[k] == e.Path {
			hs = append(hs, hint{key: "g " + k, label: barLabel(e.Label)})
		}
	}
	return hs
}

// keyHints are the hints for the focused pane, most useful first.
func (m *model) keyHints() []hint {
	qLabel, _ := m.qAction()
	tail := append(m.mainHints(), hint{key: "tab", label: T("pane")}, hint{key: "q", label: qLabel})
	if !m.gAt.IsZero() && time.Since(m.gAt) < 2*time.Second {
		if hs := m.menuKeyHints(); len(hs) > 0 {
			return hs
		}
	}
	pv := m.focusedPV()
	if pv == nil || pv.res == nil || pv.page == nil {
		return tail
	}
	control := pv.selectedControl()
	if len(pv.marked) > 0 {
		hs := []hint{{label: fmt.Sprintf(T("%d selected"), len(pv.marked))}}
		if !control.takes["space"] {
			hs = append(hs, hint{key: T("space"), label: T("mark")})
		}
		return append(append(hs, hint{key: "a", label: T("bulk actions")}, hint{key: "esc", label: T("clear")}), tail...)
	}
	var hs []hint
	if pv.snap.Gone != nil || pv.snap.Stream == session.Static || pv.snap.Stream == session.Reconnecting {
		hs = append(hs, hint{key: "r", label: T("reload")})
	}
	lensHints, taken, lensEnter := m.lensKeys(pv)
	enter := pv.enterLabel()
	if lensEnter != "" {
		enter = lensEnter
	}
	var enterAct *halyard.Action
	if control.takes["enter"] {
		enter = ""
	} else if lensEnter == "" {
		enterAct = pv.enterRuns()
	}
	enterAt := len(hs)
	if enter != "" {
		hs = append(hs, hint{key: "enter", label: barLabel(enter)})
	}
	binds := m.bindings(pv)
	if m.adjacentPanel() != nil && !control.takes["J"] && !control.takes["K"] && !taken["J"] && !taken["K"] &&
		!slices.ContainsFunc(binds, func(b binding) bool { return b.key == "J" || b.key == "K" }) {
		hs = append(hs, hint{key: "J/K", label: T("next/previous")})
	}
	hs = append(hs, viewHints(lensHints, control.takes)...)
	noteDanger(pv, binds, time.Now())
	var main, other, danger []binding
	nSel, nPage := 0, 0
	for _, b := range binds {
		if b.page {
			nPage++
		} else {
			nSel++
		}
		switch {
		case !b.page && b.action == enterAct:
			// Enter already names it; show its key there.
			hs[enterAt].key += "/" + keyGlyph(b.key)
		case b.page && b.action.Weight == "main":
			// Shown in the header (spec 6.1.5).
		case isDanger(b.action):
			danger = append(danger, b)
		case b.action.Weight == "main":
			main = append(main, b)
		default:
			other = append(other, b)
		}
	}
	acts := actionHints(main)
	if h, ok := m.quoteHint(pv); ok {
		acts = append(acts, h)
	}
	acts = append(acts, actionHints(other)...)
	acts = append(acts, actionHints(danger)...)
	if pv.canEdit() {
		acts = append(acts, hint{key: "e", label: T("edit")})
	}
	if r, ok := pv.selected(); ok && len(pv.actionsOf(r)) > nSel {
		acts = append(acts, hint{key: "a", label: T("actions")})
	}
	if len(control.hints) > 0 {
		// A control can say itself how it works, so in a narrow bar the
		// actions it offers come first.
		hs = append(append(acts, viewHints(control.hints, nil)...), hs...)
	} else {
		hs = append(hs, acts...)
	}
	if len(pv.res.PageActions()) > nPage {
		hs = append(hs, hint{key: "p", label: T("page")})
	}
	if pv.hasBulk() && !control.takes["space"] {
		hs = append(hs, hint{key: T("space"), label: T("select")})
	}
	if pv.queryAction() != nil {
		hs = append(hs, hint{key: "/", label: T("filter")})
	}
	if _, ok := shell.SearchPath(m.shell, "x"); ok {
		hs = append(hs, hint{key: ":", label: T("search")})
	}
	if m.menuBoxed() && m.focus != menuID {
		hs = append(hs, hint{key: "m", label: T("menu")})
	}
	switch rg := m.focusedRegion(); {
	case rg != nil && rg.entry.ID == menuID && m.menuBoxed():
		hs = append(hs, hint{key: "esc", label: T("close")})
	case rg != nil && len(rg.paths) > 0:
		hs = append(hs, hint{key: "esc", label: T("close")})
	case rg != nil:
		hs = append(hs, hint{key: "esc", label: T("main")})
	case len(pv.marked) == 0 && m.escRegion() != nil:
		hs = append(hs, hint{key: "esc", label: T("close")})
	case len(pv.marked) == 0 && len(m.stack) <= 1 && m.hasMenu():
		// esc gives the menu the keyboard; with the menu behind m, the
		// m hint already says so.
		if !m.menuBoxed() {
			hs = append(hs, hint{key: "esc", label: T("menu")})
		}
	default:
		hs = append(hs, hint{key: "esc", label: T("back")})
	}
	if len(m.forward) > 0 && m.focusedRegion() == nil {
		hs = append(hs, hint{key: "]", label: T("forward")})
	}
	if m.form != nil && !m.formFocused() {
		hs = append(hs, hint{key: "f6", label: T("form")})
	}
	return append(hs, tail...)
}

// viewHints draws the keys of a lens or a block control, without those in
// taken, at most maxLensHints.
func viewHints(list []KeyHint, taken map[string]bool) []hint {
	var out []hint
	for _, h := range list {
		var keys []string
		for _, k := range h.Keys {
			if !taken[k] {
				keys = append(keys, keyGlyph(k))
			}
		}
		if len(keys) > 0 && len(out) < maxLensHints {
			out = append(out, hint{key: strings.Join(keys, "/"), label: h.Label})
		}
	}
	return out
}

// enterRuns is the action enter runs on the selection of a list page,
// as enterLabel names it, or nil when enter opens, edits or shows a menu.
func (pv *pageView) enterRuns() *halyard.Action {
	if pv.lens != nil || pv.res == nil {
		return nil
	}
	r, ok := pv.selected()
	switch {
	case !ok:
		return nil
	case r.action != nil:
		return r.action
	case r.block != nil && pv.fields[r.block.ID] != nil:
		return nil
	case pv.openAction(r) != nil:
		return nil
	}
	return pv.soleAction(r)
}

// actionHints draws bindings as hints. Actions that share a menu prop
// are one hint at the place of the first: "Name ▸ x/y".
func actionHints(bs []binding) []hint {
	var out []hint
	menus := map[string]int{}
	for _, b := range bs {
		if name := menuOf(b.action); name != "" {
			if i, ok := menus[name]; ok {
				out[i].key += "/" + b.key
				continue
			}
			menus[name] = len(out)
			out = append(out, hint{key: b.key, label: barLabel(name) + " ▸", menu: true})
			continue
		}
		out = append(out, hint{key: keyGlyph(b.key), label: barLabel(b.action.Label), danger: isDanger(b.action)})
	}
	return out
}
