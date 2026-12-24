package tui

import (
	"context"
	"errors"
	"fmt"
	"github.com/charmbracelet/colorprofile"
	"maps"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
	"github.com/vloothuis-lieuwes/halyard/go/client/shell"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

// maxDepth is the deepest markup level drawn with its own indent.
const maxDepth = 64

// Keys the app uses itself. An action whose key clashes is still in its
// menu, without the key.
var reserved = []string{"j", "k", "up", "down", "enter", "a", "p", "e", "r", "q", "esc", "backspace", "tab", "shift+tab", "?", "g", "G", "ctrl+c", "space", "/", "ctrl+b", "ctrl+n", "f6", "v", "pgup", "pgdown", "ctrl+d", "ctrl+u", "home", "end", ":", "ctrl+k", "m", "[", "]", "alt+left", "alt+right"}

// appKeys are the keys the app handles before a lens sees them.
var appKeys = []string{"enter", "a", "p", "e", "r", "esc", "backspace", "space", "/", "v", "m", "alt+left", "alt+right"}

type shellMsg struct {
	shell *halyard.Shell
	err   error
}

type changedMsg struct{ pv *pageView }

// reloadedMsg reports that a reload the user asked for has finished.
type reloadedMsg struct{}

type submittedMsg struct {
	pv     *pageView
	action *halyard.Action
	out    *halyard.Outcome
	err    error
	bulk   bool
	// subjects are the blocks a bulk submit was sent for.
	subjects []string
	// form is the form of a form action's submit.
	form string
	// field is the input of a change of an autosave action, and sent the
	// value it sent (spec 6.5.4).
	field *field
	sent  any
	// then is a lens's callback for the outcome, and lens the lens that
	// sent it (LensEnv.Submit).
	then func(*halyard.Outcome) tea.Cmd
	lens LensView
}

// pageView is one open page.
type pageView struct {
	// rs are the app's renderers, with the states of this page's block
	// controls.
	rs *Renderers
	// notified is set while a change notice is on its way to Update, so
	// changes coalesce into one notice.
	notified atomic.Bool
	sess     *session.Session
	snap     session.Snapshot
	page     *halyard.Page // cleaned
	res      *action.Resolver
	// raw resolves the page as the server sent it. Paths are built from it,
	// so cleaning text for display never changes where the app goes.
	raw  *action.Resolver
	rows []row
	// stops marks the rows the cursor stops on (stops.go); sel is the
	// selected row, or -1.
	stops []bool
	sel   int
	top   int // the first row on screen
	// viewW and viewH are the size of the list as last drawn.
	viewW, viewH int
	// childBlocks holds the ids of the blocks directly in each markup
	// entry, per change.
	childBlocks map[string][]string
	// onBlock holds, per block id, the link control drawn on that block
	// ([LinkEnter]), per change.
	onBlock map[string]*linkControl
	// names maps block ids to cleaned names; problemIDs holds the subjects
	// of the last refused submit. Both are built once per change.
	names      map[string]string
	problemIDs map[string]bool
	// drawn caches drawn rows until the page changes, so a costly row is
	// decoded and drawn once, not on every frame.
	drawn  map[drawKey][]string
	cancel context.CancelFunc
	// pendingSel is a block or markup id to select once it is on the page.
	pendingSel string
	// lens draws the page in place of the list when the page has a
	// registered lens and its shape fits; lensName is its name.
	lens     LensView
	lensName string
	// kindsSeen says, per action of a vocabulary kind, since when it is as
	// it is (kinds.go).
	kindsSeen map[string]settledAt
	// blockByID and markupByID index the cleaned page, per change.
	blockByID  map[string]*halyard.Block
	markupByID map[string]*halyard.Markup
	// marked holds the blocks selected for a bulk action (spec 6.8).
	marked map[string]bool
	// markKey is the group key of the bulk selection while it is not
	// empty (spec 6.8).
	markKey string
	// region is the id of the region showing this page, or "" for a
	// screen (spec 10.2).
	region string
	// intent is how the screen was opened (spec 10.1): "" (drill) or
	// task. revealed is set once it became current again after a screen
	// above it closed.
	intent   string
	revealed bool
	// autoEdit is set on a page opened for needs_input until its first
	// page arrives; then its only long text input opens in the editor.
	autoEdit bool
	// returnFocus is the region whose page opened this task screen for
	// needs_input; the focus goes back to it when the task closes.
	returnFocus string
	// A sidebar destination starts a new breadcrumb trail, retaining Back history.
	menuRoot bool
	// Built once per change: the toolbar, the filter action and whether
	// the page has bulk actions.
	tools string
	// facts are the page facts the app shows in the header (spec 2.2),
	// cleaned and cut, per change.
	facts []halyard.Fact
	// factsLogged is the position of the page whose fact problems are in
	// the log, so each page logs them once.
	factsLogged string
	// menuLogged is the position of the page whose menu problems are in
	// the log: a bad page menu, or menu entries with a bad path.
	menuLogged string
	// factsOver: the facts are over the server budget, so the header may
	// clip them (spec 2.2).
	factsOver bool
	// menu holds the entries of the menu page, per change, when this page
	// view shows the menu (spec 10.6). They come from the page as the
	// server sent it.
	menu menuPage
	// current is the block id of the menu entry marked as current, when
	// this page view shows the menu.
	current string
	// factsClipped is the position of the page whose clipped facts are in
	// the log, so each page logs that once.
	factsClipped string
	// dangerSeen is when each danger key binding was first drawn.
	dangerSeen map[string]time.Time
	query      *halyard.Action
	queryForm  string
	bulk       bool
	// fields hold the inputs of the page's input blocks by block id, with
	// what the user typed (spec 6.5); inputForm maps an input block to its
	// form, for inputs of forms that offer actions. hasInputs is set when
	// the page has an input block: it is then drawn as a list, never by a
	// lens, so no input is hidden.
	fields    map[string]*field
	inputForm map[string]string
	// hiddenActions are form action ids a local presentation hides for the
	// current draft (Renderers.FormActionPresentation).
	hiddenActions map[string]bool
	hasInputs     bool
	// claimed holds the forms the page's lens draws, set when it claims
	// every form with an input (spec 6.5).
	claimed map[string]bool
	// opened is when the page view started. held is the page drawn in its
	// place until it answers, and crumbs the screen titles shown with it
	// (loading.go).
	opened time.Time
	held   *pageView
	crumbs []string
	// failing is when the stream started to fail with an error; zero
	// while it does not (keybar.go, staleDelay).
	failing time.Time
	// selEnd is the line under the selection as last drawn, from the top
	// of the list, or -1; a menu box opens there (layout.go).
	selEnd int
	// goneLogged is set once the gone problem is in the log.
	goneLogged bool
}

type drawKey struct {
	row, width, height        int
	selected, marked, current bool
}

// row is one drawn item of a page. A row with action is a form action,
// drawn after the last block of its form. A link row with ctl is a link
// control ([LinkEnter]).
type row struct {
	block  *halyard.Block
	markup *halyard.Markup
	link   *halyard.Link
	ctl    *linkControl
	action *halyard.Action
	form   string
	depth  int
	// gap draws a blank line before the row, as before a header, for a
	// block that draws its label as a heading ([WithHeading]).
	gap bool
}

// linkControl is a link that enter runs ([LinkEnter]). label names it in
// the footer.
type linkControl struct {
	link  *halyard.Link
	enter func(LensEnv) tea.Cmd
	label string
}

func (r row) id() string {
	switch {
	case r.block != nil:
		return r.block.ID
	case r.markup != nil:
		return r.markup.ID
	case r.action != nil:
		// Not an id on the page: it only keeps the selection.
		return "\x00" + r.form + "\x00" + r.action.ID
	case r.link != nil:
		return "\x00link\x00" + r.link.ID
	}
	return ""
}

type model struct {
	hideSidebar bool
	// anchor is the last screen of the stack that is not a task, at index
	// anchorAt, for transient regions (spec 10.2.4).
	anchor   *pageView
	anchorAt int
	ctx      context.Context
	c        *client.Client
	// q sends the submits of every page in order (spec 7.3); made on first
	// use.
	q      *session.Queue
	r      *Renderers
	send   func(tea.Msg)
	width  int
	height int

	shell *halyard.Shell
	// focus is what has the keyboard: "" the main screen, menuID the
	// menu, else the id of a region.
	focus string
	// flat separates the columns with a rule instead of drawing each in
	// a titled box (Config.Flat).
	flat bool

	// regions are the regions of the current screen (spec 10.2), in
	// display order.
	regions []*region
	// xfer uploads and downloads files with the user's credentials.
	xfer *transfer
	// start is the first page, instead of the shell's home.
	start string
	// lang is the starting language, kept when the shell has none.
	lang string

	stack []*pageView
	menu  *menu
	// find is the open find box (":"), whose menu is menu.
	find *finder
	// browser is the open file browser of a file input, or nil.
	browser *browser
	form    *form
	help    bool
	// menuFrom is the pane that had the keyboard before m or esc gave
	// it to the menu, so closing the menu gives it back.
	menuFrom string
	// forward holds the paths of the screens the user left with back,
	// newest last, for forward (nav.go).
	forward []string
	// leftShown reports whether the last frame drew the left column.
	leftShown bool
	// gAt is when the user last pressed g, to open a menu entry by its key
	// next (spec 10.4).
	gAt time.Time

	status  string
	isError bool

	// reviewDir is the folder of review captures, or "" when they are off
	// (review.go). note is a capture waiting for its note; mark is set
	// while the screen is drawn for a capture. dark is the terminal's
	// background, once known.
	reviewDir string
	note      *reviewNote
	mark      *reviewMark
	dark      *bool
	// helpTop is the first help line on screen, helpH the help's height
	// as last drawn, paneHints the focused pane's keys (help.go).
	helpTop, helpH int
	paneHints      []hint
	// noColor is set when the terminal draws no colour (NO_COLOR).
	noColor bool
	// hasProfile is set once the terminal's colours are known.
	hasProfile bool
	// imagesReady is set while an imagesMsg is on its way.
	imagesReady atomic.Bool
	kitty       kittyModel
	// tempDirs are the directories of external edits still open; Run
	// removes them when the app ends.
	tempDirs []string
	// textSel is the open text selection for a quote, or nil
	// (selection.go).
	textSel *textSel
	// started is when the app asked for the shell.
	started time.Time
	// cursor is where the terminal shows its cursor, or nil: on the
	// cursor of the selection view, for screen readers and magnifiers.
	cursor *tea.Cursor
}

func (m *model) Init() tea.Cmd {
	m.started = time.Now()
	shell := func() tea.Msg {
		s, err := m.c.Shell(m.ctx)
		return shellMsg{s, err}
	}
	tick := tea.Tick(loadDelay, func(time.Time) tea.Msg { return loadTickMsg{} })
	cmds := []tea.Cmd{shell, tick}
	if m.reviewDir != "" {
		cmds = append(cmds, tea.RequestBackgroundColor)
	}
	if m.r.images != nil {
		cmds = append(cmds, m.askTerminal(os.Getenv))
	}
	return tea.Batch(cmds...)
}

func (m *model) top() *pageView {
	if len(m.stack) == 0 {
		return nil
	}
	return m.stack[len(m.stack)-1]
}

// open pushes the page at path, or replaces the top page when replace is set.
// A path that is not valid (spec 10.1) is not opened.
func (m *model) open(path string, replace bool) {
	if !halyard.ValidPath(path) {
		m.setError(T("The server sent a path the app cannot open."))
		return
	}
	prev, crumbs := m.top(), m.crumbs()
	pv := m.newPageView(path, "")
	m.hold(pv, prev, crumbs)
	if replace && len(m.stack) > 0 {
		m.top().close()
		m.stack[len(m.stack)-1] = pv
	} else {
		m.stack = append(m.stack, pv)
		m.forward = nil
	}
	m.focus = ""
	m.status = ""
}

// queue returns the client's submit queue, making it on first use. Results
// of submits from pages the user has left are reported in the status line.
func (m *model) queue() *session.Queue {
	if m.q == nil {
		m.q = session.NewQueue(m.c, session.QueueOptions{})
	}
	return m.q
}

// close stops a page view and detaches its submits: the queue still sends
// them and reports their results.
func (pv *pageView) close() {
	pv.cancel()
	pv.sess.Close()
}

// newPageView starts a page view and its stream.
func (m *model) newPageView(path, region string) *pageView {
	ctx, cancel := context.WithCancel(m.ctx)
	pv := &pageView{cancel: cancel, region: region, rs: m.r.forPage(), opened: time.Now()}
	// Draw again once the page is slow, to show that it loads.
	time.AfterFunc(loadDelay, func() {
		if ctx.Err() == nil {
			m.send(loadTickMsg{})
		}
	})
	pv.sess = session.New(m.queue(), path, session.Options{
		Types: m.r.PropTypes,
		// The session calls this from any goroutine, including Update's own
		// (Close). Bubble Tea's Send blocks until Update reads the message,
		// so send from a goroutine, never inline.
		OnChange: func() {
			if pv.notified.CompareAndSwap(false, true) {
				go m.send(changedMsg{pv})
			}
		},
	})
	go func() {
		// A panic here would leave the terminal in raw mode: report it
		// instead. Bubble Tea recovers panics in commands and Update.
		defer func() {
			if recover() != nil {
				m.send(watchFailedMsg{pv})
			}
		}()
		pv.sess.Watch(ctx)
	}()
	return pv
}

// openNav opens a navigation entry as a new history.
func (m *model) openNav(path string) {
	prev, crumbs := m.top(), m.crumbs()
	for _, pv := range m.stack {
		pv.close()
	}
	m.stack = nil
	m.open(path, false)
	if top := m.top(); top != nil {
		m.hold(top, prev, crumbs)
	}
}

// hold keeps the screen drawn for prev, with its titles crumbs, on view
// while pv loads.
func (m *model) hold(pv, prev *pageView, crumbs []string) {
	hold(pv, prev)
	if pv.held != nil {
		pv.crumbs = crumbs
	}
}

func (m *model) back() {
	if len(m.stack) <= 1 {
		if m.hasMenu() && m.focus != menuID {
			m.menuFrom, m.focus = m.focus, menuID
		}
		return
	}
	ret := m.top().returnFocus
	m.top().close()
	m.stack = m.stack[:len(m.stack)-1]
	m.status = ""
	m.focusRegion(ret)
	// Hidden screens keep their streams, so only a static page can be
	// stale. It stays on view while it loads (spec 10.1).
	m.reveal(m.top())
}

// reloadStatic fetches pv's page again in the background when its stream
// answered 204. The session keeps showing the old page until the fetch
// answers.
func (m *model) reloadStatic(pv *pageView) {
	if pv == nil || pv.snap.Stream != session.Static {
		return
	}
	go func() { _ = pv.sess.Load(m.ctx) }()
}

// refresh rebuilds a page view from its session.
func (m *model) refresh(pv *pageView) {
	var prev string
	prevAt := pv.sel
	if pv.sel >= 0 && pv.sel < len(pv.rows) {
		prev = pv.rows[pv.sel].id()
	}
	pv.snap = pv.sess.Snapshot()
	m.noteFailing(pv)
	if g := pv.snap.Gone; g != nil && !pv.goneLogged {
		pv.goneLogged = true
		m.r.log.Info("page gone", "path", Line(pv.sess.Path()), "code", Line(clip(g.Code, 64)))
	}
	defer func() {
		if pv.answered() {
			pv.held, pv.crumbs = nil, nil
		}
	}()
	pv.page, pv.res, pv.rows, pv.stops, pv.facts, pv.factsOver = nil, nil, nil, nil, nil, false
	pv.menu = menuPage{}
	if pv.snap.Page == nil {
		return
	}
	p := cleanPage(pv.snap.Page)
	res, err := action.NewResolver(p)
	if err != nil {
		m.setError(T("The server sent a page that is not valid."))
		return
	}
	raw, err := action.NewResolver(pv.snap.Page)
	if err != nil {
		m.setError(T("The server sent a page that is not valid."))
		return
	}
	kinds := m.r.kinds()
	pv.page, pv.res, pv.raw = p, res.WithKinds(kinds), raw.WithKinds(kinds)
	pv.noteKinds(time.Now())
	if pv.region == menuID {
		pv.menu = menuPage{entries: raw.MenuEntries(), main: raw.MainEntries(), keys: raw.MenuKeys()}
		// Entries whose path breaks the rules or that have no label are reported (spec 3, 10.6).
		if bad := raw.BadMenuEntries(); len(bad) > 0 && pv.menuLogged != p.Position {
			pv.menuLogged = p.Position
			m.r.log.Warn("menu entries with a bad path or no label", "path", Line(clip(pv.sess.Path(), 512)), "blocks", len(bad))
		}
	}
	var factProbs []manifest.Problem
	pv.facts, factProbs = page.Facts(p)
	pv.factsOver = slices.ContainsFunc(factProbs, func(pr manifest.Problem) bool { return pr.Code == page.CodeBudget })
	if len(factProbs) > 0 && pv.factsLogged != p.Position {
		pv.factsLogged = p.Position
		for _, pr := range factProbs {
			m.r.log.Warn("page fact", "path", Line(clip(pv.sess.Path(), 512)), "at", pr.Path, "code", pr.Code)
		}
	}
	pv.names = make(map[string]string, len(p.Blocks))
	pv.blockByID = make(map[string]*halyard.Block, len(p.Blocks))
	pv.markupByID = make(map[string]*halyard.Markup, len(p.Markup))
	for i := range p.Blocks {
		pv.names[p.Blocks[i].ID] = nameOrItem(&p.Blocks[i])
		pv.blockByID[p.Blocks[i].ID] = &p.Blocks[i]
	}
	for i := range p.Markup {
		pv.markupByID[p.Markup[i].ID] = &p.Markup[i]
	}
	pv.pruneMarks(res)
	maps.DeleteFunc(pv.rs.states, func(id string, _ controlState) bool { return pv.blockByID[id] == nil })
	pv.drawn = map[drawKey][]string{}
	pv.problemIDs = map[string]bool{}
	pv.childBlocks = map[string][]string{}
	pv.onBlock = map[string]*linkControl{}
	inMarkup := map[string]bool{}
	for _, pr := range pv.snap.Problems {
		pv.problemIDs[pr.Subject] = true
	}
	var walk func(n *page.Node, depth int)
	walk = func(n *page.Node, depth int) {
		for _, c := range n.Children {
			if c.Block != nil {
				gap := m.r.headings[c.Block.Type] && c.Block.Label != "" && pv.afterText()
				pv.rows = append(pv.rows, row{block: c.Block, depth: depth, gap: gap})
				inMarkup[c.Block.ID] = n.Markup != nil
				continue
			}
			if c.Markup.Layout() {
				// Layout markup (core 4): no row, no depth.
				walk(c, depth)
				continue
			}
			for _, k := range c.Children {
				if k.Block != nil {
					pv.childBlocks[c.Markup.ID] = append(pv.childBlocks[c.Markup.ID], k.Block.ID)
				}
			}
			inner := depth
			if !pv.repeatsTitle(c.Markup, n.Markup) {
				pv.rows = append(pv.rows, row{markup: c.Markup, depth: depth})
				inner = min(depth+1, maxDepth)
			}
			walk(c, inner)
			if action.IsForm(c.Markup) {
				// Form actions come after the form's last block (spec 6.5).
				for _, a := range pv.formActions(c.Markup.ID) {
					pv.rows = append(pv.rows, row{action: a, form: c.Markup.ID, depth: inner})
				}
			}
		}
	}
	m.syncFields(pv)
	walk(res.Root(), 0)
	for i := range p.Links {
		l := &p.Links[i]
		var ctl *linkControl
		if pv.blockByID[l.From] != nil && pv.blockByID[l.To] != nil {
			// Raw and cleaned links share their order.
			raw := &pv.snap.Page.Links[i]
			if enter := m.r.linkEnter(raw); enter != nil {
				// Cleaning fills an empty label; the footer then names
				// the `to` block instead.
				label := l.Label
				if strings.TrimSpace(raw.Label) == "" {
					label = pv.names[l.To]
				}
				ctl = &linkControl{link: l, enter: enter, label: Line(clip(label, 40))}
			}
		}
		if ctl != nil && inMarkup[l.To] && pv.onBlock[l.To] == nil {
			// The block names the control: drawing both would show it
			// twice.
			pv.onBlock[l.To] = ctl
			continue
		}
		pv.rows = append(pv.rows, row{link: l, ctl: ctl})
	}
	pv.stops = make([]bool, len(pv.rows))
	for i, r := range pv.rows {
		pv.stops[i] = pv.isStop(r)
	}
	if f := pv.sess.TakeFocus(); f != "" {
		pv.pendingSel = f
	}
	m.setLens(pv)
	m.keepSelect(pv)
	pv.tools, pv.bulk = toolbar(pv), findBulk(pv)
	pv.query, pv.queryForm = findQuery(pv)
	want := prev
	if pv.pendingSel != "" {
		want = pv.pendingSel
	}
	pv.sel = -1
	for i, r := range pv.rows {
		if pv.stop(i) && r.id() == want {
			pv.sel = i
			if want == pv.pendingSel {
				pv.pendingSel = ""
			}
			break
		}
	}
	if pv.sel < 0 && prev == "" {
		// Prefer the first block outside the filter form, so a list page
		// starts on its first item (the filter is on "/"), then any block,
		// then any stop; a page without stops has no selection.
		inFilter := func(r row) bool {
			return pv.queryForm != "" && pv.inputForm[r.block.ID] == pv.queryForm
		}
		for i, r := range pv.rows {
			if pv.stop(i) && r.block != nil && !inFilter(r) {
				pv.sel = i
				break
			}
		}
		for i, r := range pv.rows {
			if pv.sel >= 0 {
				break
			}
			if pv.stop(i) && r.block != nil {
				pv.sel = i
			}
		}
		if pv.sel < 0 {
			pv.sel = slices.IndexFunc(pv.stops, func(b bool) bool { return b })
		}
	} else if pv.sel < 0 {
		// The selected row left: take the nearest stop at or after its
		// place.
		pv.sel = min(max(prevAt, 0), len(pv.rows)-1)
		if !pv.stop(pv.sel) {
			if j := pv.nextStop(pv.sel, 1); j >= 0 {
				pv.sel = j
			} else {
				pv.sel = pv.nextStop(pv.sel, -1)
			}
		}
	}
}

func (m *model) setError(s string) { m.status, m.isError = s, true }
func (m *model) setInfo(s string)  { m.status, m.isError = s, false }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	out, cmd := m.update(msg)
	if next := m.afterUpdate(); next != nil {
		cmd = tea.Batch(cmd, next)
	}
	return out, cmd
}

func (m *model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	defer m.followAnchor()
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.syncImages()
		if m.r.images.resized() {
			m.redrawImages()
		}
		return m, nil
	case imagesMsg:
		m.imagesReady.Store(false)
		m.redrawImages()
		return m, nil
	case tea.TerminalVersionMsg:
		return m, m.terminalNamed(msg.Name)
	case tea.ModeReportMsg:
		return m, m.screenMode(msg)
	case altPollMsg:
		return m, m.pollAgain()
	case uv.CellSizeEvent:
		m.cellSized(msg)
		return m, nil
	case uv.KittyGraphicsEvent:
		m.kittyAnswer(msg)
		return m, nil
	case placedMsg:
		if m.r.images.enqueue(msg.d) {
			m.redrawImages()
		}
		return m, nil
	case tea.RawMsg:
		if c, ok := msg.Msg.(*kittyCommand); ok {
			m.written(c)
		}
		return m, nil
	case shellMsg:
		if msg.err != nil {
			m.setError(T("Could not load the shell: ") + errText(msg.err))
			return m, nil
		}
		s := *msg.shell
		s.Title = Line(s.Title)
		m.shell = &s
		if s.Menu != "" && !halyard.ValidPath(s.Menu) {
			m.r.log.Warn("shell menu breaks the path rules")
		}
		// A shell without lang keeps the starting language (spec 10).
		lang := s.Lang
		if lang == "" {
			lang = m.lang
		}
		setLocale(lang, s.TimeZone)
		home := s.Home
		if m.start != "" {
			home = m.start
		}
		// The first page and the shell's menu load at once (spec 10.6).
		m.syncMenu(shell.MenuOf(&s, nil))
		if home != "" {
			m.open(home, false)
		} else if m.hasMenu() {
			m.focus = menuID
		}
		return m, nil
	case changedMsg:
		msg.pv.notified.Store(false)
		if rg := m.regionOf(msg.pv); rg != nil {
			m.refresh(msg.pv)
			// A menu that fails shows its problem in its place, with a
			// retry (spec 10.6).
			if msg.pv.snap.Gone != nil && rg.entry.ID != menuID {
				m.failed(rg)
			}
		} else if slices.Contains(m.stack, msg.pv) {
			m.refresh(msg.pv)
			if msg.pv == m.anchorPV() {
				m.followMenu()
			}
			if msg.pv == m.top() {
				m.syncRegions()
				m.dismissGone(msg.pv)
				return m, m.autoEdit(msg.pv)
			}
		}
		return m, nil
	case slowSaveMsg:
		msg.pv.drawn = map[drawKey][]string{}
		return m, nil
	case loadTickMsg:
		return m, nil
	case reloadedMsg:
		// Clear the notice unless something newer has replaced it.
		if m.status == T("Reloading…") {
			m.setInfo("")
		}
		return m, nil
	case submittedMsg:
		return m, m.submitted(msg)
	case watchFailedMsg:
		if msg.pv == m.top() || m.regionOf(msg.pv) != nil {
			m.setError(T("This page stopped updating after an internal error. Press r to reload."))
		}
		return m, nil
	case findTickMsg:
		return m, m.findTick(msg)
	case findMsg:
		m.findDone(msg)
		return m, nil
	case browseMsg:
		m.browsed(msg)
		return m, nil
	case openMenuMsg:
		var cmd tea.Cmd
		if m.menu != nil && m.menu.cancel != nil {
			cmd = m.menu.cancel(m)
		}
		m.menu = msg.menu
		return m, cmd
	case relationMsg:
		m.relationDone(msg)
		return m, nil
	case suggestMsg:
		m.suggestDone(msg)
		return m, nil
	case uploadedMsg:
		return m, m.uploaded(msg)
	case transferMsg:
		if msg.err != nil {
			m.setError(transferText(msg.err))
		} else {
			m.setInfo(msg.text)
		}
		return m, nil
	case openFormMsg:
		if msg.form.page == nil && m.focusedRegion() != nil {
			msg.form.region = m.focus
		}
		m.form = msg.form
		return m, m.form.focusCmd()
	case editedMsg:
		return m, tea.Batch(m.backInTerminal(), m.edited(msg))
	case reviewSavedMsg:
		m.reviewSaved(msg)
		return m, nil
	case tea.BackgroundColorMsg:
		dark := msg.IsDark()
		m.dark = &dark
		adaptStyles(!dark, m.noColor)
		m.redrawAll()
		return m, nil
	case tea.ColorProfileMsg:
		m.noColor = msg.Profile == colorprofile.NoTTY || msg.Profile == colorprofile.ASCII
		m.hasProfile = true
		adaptStyles(m.dark != nil && !*m.dark, m.noColor)
		m.redrawAll()
		m.syncImages()
		if m.r.images.setDepth(msg.Profile == colorprofile.TrueColor) {
			m.redrawImages()
		}
		return m, nil
	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		// The review note takes every key while it is open; the capture
		// key works over menus and forms.
		if m.note != nil {
			return m, m.reviewUpdate(msg)
		}
		if m.reviewDir != "" && msg.String() == reviewKey {
			return m, m.startReview()
		}
		// A menu may ask about the open form, so it comes first.
		if m.menu != nil {
			done, cmd := m.menu.update(m, msg)
			if done {
				m.menu = nil
			}
			return m, cmd
		}
		if m.textSel != nil {
			switch k := msg.String(); {
			case m.form != nil || m.focusedPV() != m.textSel.pv,
				k == "tab" || k == "shift+tab" || k == "ctrl+b" || k == "f6":
				// The view closes; the key does what it does elsewhere.
				m.endSelect()
			default:
				return m, m.selectKey(msg)
			}
		}
		// f6 is the usual next-pane key; ctrl+b stays as an alias, though
		// tmux takes it as its prefix.
		if k := msg.String(); k == "ctrl+b" || k == "f6" {
			m.cycleFocus(1)
			return m, nil
		}
		// The find box opens over any page, not over a form: there the
		// keys are typed text.
		if slices.Contains(findKeys, msg.String()) && m.form == nil {
			m.help = false
			return m, m.openFind()
		}
		// An open form waits while another pane has the focus.
		if m.formFocused() {
			done, cmd := m.form.update(m, msg)
			if done {
				m.form = nil
			}
			return m, cmd
		}
		if m.help {
			m.helpKey(msg.String())
			return m, nil
		}
		// A choice in the menu box that opens a region page closes the
		// box; one that changes the screen already moves the keyboard.
		boxed := m.focus == menuID && m.menuBoxed()
		before := fmt.Sprint(m.stacks())
		cmd := m.key(msg)
		if boxed && m.focus == menuID && fmt.Sprint(m.stacks()) != before {
			m.leaveMenu()
		}
		return m, cmd
	}
	if m.form != nil {
		_, cmd := m.form.update(m, msg)
		return m, cmd
	}
	return m, nil
}

// q unwinds one visible layer before quitting. A detail pane can be open
// while the list that opened it still has keyboard focus.
func (m *model) qAction() (string, func() tea.Cmd) {
	if m.focus == menuID && m.menuBoxed() {
		return T("close"), func() tea.Cmd {
			m.leaveMenu()
			return nil
		}
	}
	rg := m.focusedRegion()
	if rg == nil || len(rg.paths) == 0 {
		rg = m.escRegion()
	}
	if rg != nil {
		return T("close"), func() tea.Cmd { return m.closeFrom(rg, len(rg.paths)-1) }
	}
	if len(m.stack) > 1 {
		return T("back"), m.askBack
	}
	return T("quit"), m.quit
}

func (m *model) askBack() tea.Cmd {
	return m.askLeave([]*pageView{m.top()}, T("Discard and go back"), (*model).userBack)
}

func (m *model) key(k tea.KeyPressMsg) tea.Cmd {
	s := k.String()
	if !m.gAt.IsZero() && time.Since(m.gAt) < 2*time.Second {
		m.gAt = time.Time{}
		for _, e := range m.menuEntries() {
			if e.Action.Key == s && halyard.ValidNavKey(s) {
				// The first entry with the key wins (spec 10.4).
				return m.openEntry(e)
			}
		}
	} else {
		m.gAt = time.Time{}
	}
	if s == "g" {
		m.gAt = time.Now()
	}
	switch s {
	case "q":
		_, run := m.qAction()
		return run()
	case "?":
		m.openHelp()
		return nil
	case "tab":
		m.cycleFocus(1)
		return nil
	case "ctrl+n":
		if m.hasMenu() {
			m.hideSidebar = !m.hideSidebar
			if m.hideSidebar && m.focus == menuID {
				m.leaveMenu()
			}
		}
		return nil
	case "m":
		m.toggleMenu()
		return nil
	case "shift+tab":
		m.cycleFocus(-1)
		return nil
	}
	pv := m.focusedPV()
	if pv == nil {
		return nil
	}
	if m.controlKey(pv, s) {
		return nil
	}
	if pv.lens != nil && !slices.Contains(appKeys, s) && m.lensTakes(pv, s) {
		var ok bool
		var cmd tea.Cmd
		if m.guard(pv, func() { ok, cmd = pv.lens.Key(s) }) && ok {
			return cmd
		}
	}
	list := pv.lens == nil
	switch s {
	case "esc", "backspace":
		switch {
		case s == "esc" && m.dropChoice(pv):
		case len(pv.marked) > 0:
			clear(pv.marked)
			pv.drawn = map[drawKey][]string{}
		case pv.region != "":
			// esc closes the top page of the region stack, asking first
			// about unsaved edits, or leaves the region.
			if pv.region == menuID && m.menuBoxed() {
				m.leaveMenu()
				break
			}
			if rg := m.regionOf(pv); rg != nil && len(rg.paths) > 0 {
				return m.closeFrom(rg, len(rg.paths)-1)
			}
			m.focus = ""
		case m.escRegion() != nil:
			// An open overlay or detail page closes before the screen
			// goes back or the menu takes the keyboard.
			rg := m.escRegion()
			return m.closeFrom(rg, len(rg.paths)-1)
		case len(m.stack) <= 1:
			m.back()
		default:
			return m.askBack()
		}
	case "[", "alt+left":
		if pv.region == "" && len(m.stack) > 1 {
			return m.askBack()
		}
	case "]", "alt+right":
		return m.goForward()
	case "space":
		if fd := pv.selectedList(); fd != nil {
			return m.takeChoice(pv, pv.inputForm[pv.selectedID()], fd)
		}
		m.toggleMark(pv)
	case "v":
		m.startSelect(pv)
	case "/":
		return m.filter(pv)
	case "up", "k":
		if list {
			m.moveStep(pv, -1)
		}
	case "down", "j":
		if list {
			m.moveStep(pv, 1)
		}
	case "g", "home":
		if list {
			m.edge(pv, -1)
		}
	case "G", "end":
		if list {
			m.edge(pv, 1)
		}
	case "pgdown", "ctrl+d", "pgup", "ctrl+u":
		if list {
			n := max(1, pv.viewH-1)
			if s == "ctrl+d" || s == "ctrl+u" {
				n = max(1, pv.viewH/2)
			}
			if s == "pgup" || s == "ctrl+u" {
				n = -n
			}
			m.scroll(pv, n)
		}
	case "r":
		if rg := m.regionOf(pv); rg != nil && rg.entry.ID == menuID && (pv.snap.Gone != nil || pv.page == nil) {
			// A failed menu starts afresh: a gone page stays gone in its
			// session (spec 10.6).
			m.show(rg)
			return nil
		}
		m.setInfo(T("Reloading…"))
		if m.r.images.forget() {
			m.redrawImages()
		}
		pv.sess.Retry()
		return tea.Batch(m.askTerminal(os.Getenv), func() tea.Msg {
			if err := pv.sess.Load(m.ctx); err != nil {
				return submittedMsg{pv: pv, err: err}
			}
			return reloadedMsg{}
		})
	case "enter":
		if act, ok := pv.lens.(LensActivator); ok {
			var done bool
			var cmd tea.Cmd
			if m.guard(pv, func() { done, cmd = act.Activate() }) && done {
				return cmd
			}
		}
		return m.activate(pv)
	case "a":
		m.actionMenu(pv)
	case "p":
		m.pageMenu(pv)
	case "e":
		return m.edit(pv)
	default:
		return m.hotkey(pv, s)
	}
	return nil
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// selectedID returns the id of the selected block or markup, or "".
func (pv *pageView) selectedID() string {
	if pv.lens != nil {
		return pv.lens.Selected()
	}
	if r, ok := pv.selected(); ok {
		return r.id()
	}
	return ""
}

func (pv *pageView) selected() (row, bool) {
	if pv.lens != nil && pv.res != nil {
		id := pv.lens.Selected()
		if b := pv.blockByID[id]; b != nil {
			return row{block: b}, true
		}
		if mk := pv.markupByID[id]; mk != nil {
			return row{markup: mk}, true
		}
		return row{}, false
	}
	if pv.res == nil || !pv.stop(pv.sel) {
		return row{}, false
	}
	return pv.rows[pv.sel], true
}

// afterText reports whether the next row added to rows comes after one that
// is not a header, so a heading there needs a blank line before it.
func (pv *pageView) afterText() bool {
	n := len(pv.rows)
	return n > 0 && pv.rows[n-1].markup == nil
}

// repeatsTitle reports whether form markup mk only repeats the page title
// or the label of parent, its enclosing section (trimmed, exact text), and
// has no actions of its own besides form actions, as on a task page that
// holds one form (spec 6.5). The header line or the section row already
// shows the text, so the form gets no header row.
func (pv *pageView) repeatsTitle(mk, parent *halyard.Markup) bool {
	label := strings.TrimSpace(mk.Label)
	if !action.IsForm(mk) || label == "" || len(pv.actionsOf(row{markup: mk})) > 0 {
		return false
	}
	return label == strings.TrimSpace(pv.page.Title) ||
		parent != nil && parent.Kind == baseline.TypeSectionV1 && label == strings.TrimSpace(parent.Label)
}

// actionsOf returns the actions of the selected row. A form action scoped
// to its own form is drawn after the form, not here (spec 6.5). Actions the lens controls
// (LensControls) and those a block control holds back (BlockControl.Offers)
// are left out.
func (pv *pageView) actionsOf(r row) []*halyard.Action {
	if r.block != nil {
		return pv.controlOffers(r.block, pv.blockActions(r.block.ID))
	}
	if r.markup != nil {
		var out []*halyard.Action
		for _, a := range pv.res.MarkupActions(r.markup.ID) {
			if action.FormOf(a) != r.markup.ID && !pv.actionHidden(a) {
				out = append(out, a)
			}
		}
		return out
	}
	return nil
}

// pageActions returns the page's actions without the form actions a local
// presentation hides.
func (pv *pageView) pageActions() []*halyard.Action {
	return slices.DeleteFunc(slices.Clone(pv.res.PageActions()), pv.actionHidden)
}

// blockActions returns the actions of block id without those the lens
// controls (LensControls).
func (pv *pageView) blockActions(id string) []*halyard.Action {
	acts := slices.DeleteFunc(slices.Clone(pv.res.BlockActions(id)), pv.actionHidden)
	if lc, ok := pv.lens.(LensControls); ok {
		acts = slices.DeleteFunc(slices.Clone(acts), func(a *halyard.Action) bool { return lc.Controls(a, id) })
	}
	return acts
}

// activate runs the first navigation action of the selection, else its
// link control, else its sole action (soleAction). Without one, a page
// action whose key is enter runs, such as a form's Create; else the action
// menu opens.
func (m *model) activate(pv *pageView) tea.Cmd {
	r, ok := pv.selected()
	switch {
	case ok && r.action != nil:
		return m.formAction(pv, r.action, r.form)
	case ok && pv.selectedList() != nil:
		return m.takeChoice(pv, pv.inputForm[r.block.ID], pv.selectedList())
	case ok && r.block != nil && pv.fields[r.block.ID] != nil:
		return m.editInput(pv, r.block.ID)
	case ok && r.ctl != nil:
		return m.linkEnter(pv, r.ctl.enter)
	}
	if ok {
		if a := pv.openAction(r); a != nil {
			return m.perform(pv, a, r.id())
		}
		if r.block != nil {
			if c := pv.onBlock[r.block.ID]; c != nil {
				return m.linkEnter(pv, c.enter)
			}
		}
		if a := pv.soleAction(r); a != nil {
			return m.perform(pv, a, r.id())
		}
	}
	if pv.res != nil {
		for _, a := range pv.pageActions() {
			if a.Key == "enter" {
				return m.perform(pv, a, pv.page.Subject)
			}
		}
	}
	if ok {
		m.actionMenu(pv)
	}
	return nil
}

// linkEnter runs the enter of a link control. One that panics does
// nothing.
func (m *model) linkEnter(pv *pageView, enter func(LensEnv) tea.Cmd) (cmd tea.Cmd) {
	defer func() {
		if recover() != nil {
			cmd = nil
			m.r.log.Error("link enter panicked")
		}
	}()
	return enter(m.lensEnv(pv))
}

// withMark ends the first line of s with mark, after a space.
func withMark(s, mark string) string {
	if mark == "" {
		return s
	}
	first, rest, cut := strings.Cut(s, "\n")
	first += " " + mark
	if cut {
		first += "\n" + rest
	}
	return first
}

func (m *model) hotkey(pv *pageView, s string) tea.Cmd {
	for _, b := range m.bindings(pv) {
		if b.key != s {
			continue
		}
		if tooSoon(pv, b, time.Now()) {
			m.setInfo(fmt.Sprintf(T("%s just appeared under this key; press it again to run it."), b.action.Label))
			return nil
		}
		return m.perform(pv, b.action, b.subject)
	}
	// Explicit action, control and lens keys take precedence.
	if s == "J" || s == "K" {
		if rg := m.adjacentPanel(); rg != nil {
			if s == "J" {
				return m.stepDetail(rg, 1)
			}
			return m.stepDetail(rg, -1)
		}
	}
	return nil
}

func itemFor(pv *pageView, a *halyard.Action, subject string) menuItem {
	key := a.Key
	if slices.Contains(reserved, key) {
		key = ""
	}
	return menuItem{
		label: a.Label, key: key, help: a.Help, decline: isDanger(a), action: a,
		run: func(m *model) tea.Cmd { return m.perform(pv, a, subject) },
	}
}

func (m *model) actionMenu(pv *pageView) {
	if len(pv.marked) > 0 {
		m.bulkMenu(pv)
		return
	}
	r, ok := pv.selected()
	if !ok {
		m.pageMenu(pv)
		return
	}
	if r.action != nil {
		m.setInfo(fmt.Sprintf(T("Press enter to run %s."), r.action.Label))
		return
	}
	items := m.grouped(pv, pv.actionsOf(r), r.id())
	if r.block != nil {
		items = append(items, m.fieldItems(pv, r.block)...)
		items = append(items, m.markItems(pv, r.block)...)
	}
	name := ""
	if r.block != nil {
		name = nameOrItem(r.block)
	} else {
		name = r.markup.Name()
	}
	if len(items) == 0 {
		m.setInfo(fmt.Sprintf(T("No actions on %s."), name))
		return
	}
	m.menu = picker(name, items)
}

// markItems returns one item per mark of block b, by label in mark order
// (spec 3.1). Each opens a menu of the mark's actions, or says it has none.
func (m *model) markItems(pv *pageView, b *halyard.Block) []menuItem {
	var items []menuItem
	for _, mk := range halyard.Marks(b) {
		items = append(items, menuItem{label: mk.Label, run: func(m *model) tea.Cmd {
			acts := m.grouped(pv, pv.res.MarkActions(mk.ID), mk.ID)
			if len(acts) == 0 {
				m.setInfo(fmt.Sprintf(T("No actions on %s."), mk.Label))
				return nil
			}
			// Opened after the current menu closes.
			menu := actionsMenu(mk.Label, acts)
			if pv.rs != nil && pv.rs.MarkContent != nil {
				menu.body = Clean(pv.rs.MarkContent(pv.page, mk.ID))
			}
			return func() tea.Msg { return openMenuMsg{menu} }
		}})
	}
	return items
}

func (m *model) pageMenu(pv *pageView) {
	if pv.res == nil {
		return
	}
	items := m.grouped(pv, pv.pageActions(), pv.page.Subject)
	if len(items) == 0 {
		m.setInfo(T("This page has no actions."))
		return
	}
	m.menu = picker(pv.page.Title, items)
}

// fieldItems returns the field actions of block b, one per editable field.
func (m *model) fieldItems(pv *pageView, b *halyard.Block) []menuItem {
	cls := pv.page.Classes[b.Class]
	var items []menuItem
	for _, f := range cls.Edit {
		for _, a := range pv.res.FieldActions(b.ID, f) {
			it := itemFor(pv, a, b.ID)
			it.label = a.Label
			if lbl := fieldLabel(b, f); lbl != "" && !strings.EqualFold(lbl, a.Label) {
				it.label = lbl + ": " + a.Label
			}
			field := f
			it.run = func(m *model) tea.Cmd { return m.performField(pv, a, b.ID, field) }
			items = append(items, it)
		}
	}
	return items
}

// edit runs e on the selection: a long text input opens in the user's
// editor; else the menu of its field actions opens; else its edit action
// runs, as enter does on a block whose only action edits it.
func (m *model) edit(pv *pageView) tea.Cmd {
	if cmd, ok := m.editExternal(pv); ok {
		return cmd
	}
	r, ok := pv.selected()
	if !ok || r.block == nil {
		return nil
	}
	if items := m.fieldItems(pv, r.block); len(items) > 0 {
		m.menu = actionsMenu(T("Edit ")+nameOrItem(r.block), items)
		return nil
	}
	acts := pv.editActions(r)
	switch len(acts) {
	case 0:
		m.setInfo(fmt.Sprintf(T("No fields to edit on %s."), nameOrItem(r.block)))
		return nil
	case 1:
		return m.perform(pv, acts[0], r.id())
	}
	var items []menuItem
	for _, a := range acts {
		items = append(items, itemFor(pv, a, r.id()))
	}
	m.menu = actionsMenu(T("Edit ")+nameOrItem(r.block), items)
	return nil
}

// editActions returns the actions that edit block row r: its submit
// actions of block level that change a field of it (touches), with no
// confirm question and not of weight danger.
func (pv *pageView) editActions(r row) []*halyard.Action {
	if r.block == nil || pv.res == nil {
		return nil
	}
	var out []*halyard.Action
	for _, a := range pv.actionsOf(r) {
		if a.Kind == halyard.KindSubmit && a.Scope.Level == halyard.LevelBlock && len(a.Touches) > 0 && a.Confirm == "" && !isDanger(a) {
			out = append(out, a)
		}
	}
	return out
}

// canEdit reports whether e does something on the selection, for the
// footer.
func (pv *pageView) canEdit() bool {
	r, ok := pv.selected()
	if !ok || r.block == nil || pv.res == nil || pv.page == nil {
		return false
	}
	if fd, _ := pv.externalField(); fd != nil {
		return true
	}
	for _, f := range pv.page.Classes[r.block.Class].Edit {
		if len(pv.res.FieldActions(r.block.ID, f)) > 0 {
			return true
		}
	}
	return len(pv.editActions(r)) > 0
}

// fieldValue returns the label and value of field key in the block's
// field lists.
func fieldEntry(b *halyard.Block, key string) (label, value string) {
	for _, v := range b.Props {
		list, ok := v.([]any)
		if !ok {
			continue
		}
		for _, e := range list {
			o, ok := e.(map[string]any)
			if !ok {
				continue
			}
			if f, _ := o["field"].(string); f == key {
				label, _ = o["label"].(string)
				value, _ = o["value"].(string)
				return label, value
			}
		}
	}
	return "", ""
}

func fieldLabel(b *halyard.Block, key string) string {
	l, _ := fieldEntry(b, key)
	return l
}

// perform runs action a on subject: it opens a path, asks for a drop
// target or form values, or submits.
func (m *model) perform(pv *pageView, a *halyard.Action, subject string) tea.Cmd {
	if b := pv.blockByID[subject]; b != nil && len(pv.controlOffers(b, []*halyard.Action{a})) == 0 {
		// A menu may have opened before the control held the action back.
		m.setError(T("This action is not available here."))
		return nil
	}
	if m.quoteTwin(pv, a, subject) {
		return nil
	}
	if halyard.IsVocabularyKind(a.Kind) {
		return m.runKind(pv, a, subject)
	}
	if a.Scope.Level == halyard.LevelField {
		return m.performField(pv, a, subject, a.Scope.Field)
	}
	if a.Scope.Level == halyard.LevelGesture && a.Scope.Gesture == halyard.GestureDrop {
		var items []menuItem
		for _, t := range pv.res.DropTargets(a.ID, subject) {
			target := t
			// A drop target is labelled markup; never show its id (spec 3).
			label := T("Item")
			if i := slices.IndexFunc(pv.page.Markup, func(mk halyard.Markup) bool { return mk.ID == target }); i >= 0 && pv.page.Markup[i].Label != "" {
				label = pv.page.Markup[i].Label
			}
			items = append(items, menuItem{label: Line(label), run: func(m *model) tea.Cmd {
				return m.ask(pv, a, session.Performance{Subject: subject, Target: target})
			}})
		}
		if len(items) == 0 {
			m.setInfo(T("Nowhere to move it."))
			return nil
		}
		// Opened after the current menu closes.
		return func() tea.Msg { return openMenuMsg{&menu{title: a.Label, items: items}} }
	}
	if a.Kind == halyard.KindDismiss {
		if rg := m.regionOf(pv); rg != nil {
			m.closeTop(rg)
			return nil
		}
		if pv != m.top() {
			return nil
		}
		raw := rawAction(pv, a)
		n := halyard.Nav{Dismiss: true, Until: raw.Until, To: raw.To, Intent: raw.Intent}
		return m.askLeave([]*pageView{pv}, T("Discard and go back"), func(m *model) { m.follow(n) })
	}
	if raw := rawAction(pv, a); action.IsFormAction(raw) {
		return m.formAction(pv, a, raw.Form)
	}
	if a.Kind != halyard.KindSubmit {
		return m.navigate(pv, a, subject, "")
	}
	return m.ask(pv, a, session.Performance{Subject: subject})
}

type openMenuMsg struct{ menu *menu }
type watchFailedMsg struct{ pv *pageView }
type openFormMsg struct{ form *form }

// performField runs a field action. A submit is sent without values
// (spec 6.5): a field that needs a value has an action that opens a page
// with a form.
func (m *model) performField(pv *pageView, a *halyard.Action, subject, field string) tea.Cmd {
	if halyard.IsVocabularyKind(a.Kind) {
		return m.runKind(pv, a, subject)
	}
	if a.Kind != halyard.KindSubmit {
		return m.navigate(pv, a, subject, "")
	}
	return m.ask(pv, a, session.Performance{Subject: subject, Field: field})
}

// ask asks the action's confirm question, if any (spec 6.1.5), then
// submits.
func (m *model) ask(pv *pageView, a *halyard.Action, perf session.Performance) tea.Cmd {
	return m.confirmFirst(a, a.Confirm, func(m *model) tea.Cmd { return m.submit(pv, a, perf) })
}

// confirmFirst runs do, after the user answers question with the action's
// label. An empty question runs do at once.
func (m *model) confirmFirst(a *halyard.Action, question string, do func(*model) tea.Cmd) tea.Cmd {
	return m.confirmOr(a, question, do, func(*model) tea.Cmd { return nil })
}

// confirmOr is confirmFirst that runs cancel when the user does not
// answer with the label: Cancel, Esc, or another menu taking its place.
func (m *model) confirmOr(a *halyard.Action, question string, do, cancel func(*model) tea.Cmd) tea.Cmd {
	if question == "" {
		return do(m)
	}
	mn := &menu{title: question, cancel: cancel, items: []menuItem{
		{label: T("Cancel"), run: cancel},
		{label: a.Label, decline: isDanger(a), run: do},
	}}
	return func() tea.Msg { return openMenuMsg{mn} }
}

// isDanger reports whether a destroys data (weight danger, spec 6.1.5).
func isDanger(a *halyard.Action) bool { return a.Weight == "danger" }

// navigate opens an action's `to`. A form action runs with its form's
// values (spec 6.5.1).
func (m *model) navigate(pv *pageView, a *halyard.Action, subject, target string) tea.Cmd {
	raw := rawAction(pv, a)
	if action.IsFormAction(raw) {
		return m.formAction(pv, a, raw.Form)
	}
	to, ok := pv.raw.Fill(raw, subject, target)
	if !ok {
		return nil
	}
	if e, ok := m.entryOf(pv, raw, subject); ok {
		return m.openEntry(e)
	}
	if rg := m.regionOf(pv); rg != nil && raw.Region == "" && raw.Scope.Level == halyard.LevelPage && m.r != nil && m.r.FullPage != nil && m.r.FullPage(raw) {
		return m.regionNav(rg, halyard.Nav{To: to, Intent: raw.Intent})
	}
	if raw.Region == "" && m.regionOf(pv) == nil {
		m.follow(halyard.Nav{To: to, Intent: raw.Intent})
		return nil
	}
	return m.goTo(pv, to, raw.Region, raw.Intent, actionOpener(pv, a.ID, subject))
}

// rawAction returns the action as the server sent it.
func rawAction(pv *pageView, a *halyard.Action) *halyard.Action {
	if i := slices.IndexFunc(pv.snap.Page.Actions, func(x halyard.Action) bool { return x.ID == a.ID }); i >= 0 {
		return &pv.snap.Page.Actions[i]
	}
	return a
}

func (m *model) submit(pv *pageView, a *halyard.Action, perf session.Performance) tea.Cmd {
	// Submit the raw action: the cleaned copy differs only in text.
	raw := rawAction(pv, a)
	form := action.FormOf(raw)
	if form != "" {
		// A form action's subject is its form (spec 6.5).
		perf.Subject = form
	}
	m.setInfo(a.Label + "…")
	perf.Stack = m.stackOf(pv)
	return func() tea.Msg {
		out, err := pv.sess.Submit(m.ctx, raw, perf)
		return submittedMsg{pv: pv, action: raw, out: out, err: err, form: form}
	}
}

func (m *model) submitted(msg submittedMsg) tea.Cmd {
	rg := m.regionOf(msg.pv)
	if rg == nil && !slices.Contains(m.stack, msg.pv) {
		// Every submit of the app ends here, so the result of one from a
		// page the user has left is never lost silently (spec 7.3).
		m.leftSubmit(msg)
		return nil
	}
	m.refresh(msg.pv)
	cmd := m.afterSubmit(msg, rg)
	if msg.then != nil {
		out := msg.out
		if msg.err != nil {
			out = nil
		}
		cmd = tea.Batch(cmd, m.lensThen(msg.pv, msg.lens, msg.then, out))
	}
	return cmd
}

// afterSubmit handles the outcome of a submit of a page the user has not
// left.
func (m *model) afterSubmit(msg submittedMsg, rg *region) tea.Cmd {
	if msg.field != nil {
		return m.autosaved(msg, rg)
	}
	if m.editorOutcome(msg) {
		return nil
	}
	if msg.err != nil {
		m.setError(errText(msg.err))
		return nil
	}
	if msg.out == nil {
		m.setInfo("")
		return nil
	}
	if msg.out.Outcome != halyard.Stored {
		if cmd, ok := m.needsInput(msg, rg); ok {
			return cmd
		}
		m.setError(T("Refused.") + bulkProblem(msg))
		return nil
	}
	if msg.form != "" {
		m.resetForm(msg.pv, msg.form)
	}
	if msg.bulk {
		msg.pv.unmarkDone(msg.subjects, msg.out.Warnings)
	}
	if n := msg.out.Nav(); n.To != "" || n.Dismiss {
		m.setInfo("") // the screen that opens shows the result
	} else {
		m.setInfo(Line(msg.action.Label) + ": " + T("done."))
	}
	// No stream shows the write on a static region page (spec 10.2.5).
	for _, r := range m.regions {
		m.reloadStatic(r.pv)
	}
	if rg != nil {
		// A region page is still the top of its stack here. Its outcome
		// follows the region's rule; its frame applied to it only (spec
		// 10.2.5).
		return m.regionNav(rg, msg.out.Nav())
	}
	// Navigation applies only while the submit's screen is current (spec
	// 10.1).
	if n := msg.out.Nav(); (n.To != "" || n.Dismiss) && msg.pv == m.top() {
		m.follow(n)
		m.setInfo(Line(msg.action.Label) + ": " + T("done."))
	}
	return nil
}

func errText(err error) string {
	var pe *client.ProblemError
	if errors.As(err, &pe) {
		if pe.Problem.Detail != "" {
			return Line(clip(pe.Problem.Detail, maxText))
		}
		return fmt.Sprintf(T("The server answered %d %s."), pe.Status, Line(clip(pe.Problem.Code, 64)))
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return T("Cannot reach the server.")
	}
	switch {
	case errors.Is(err, session.ErrGone):
		return T("This page is gone.")
	case errors.Is(err, session.ErrQueueFull):
		return T("Too many changes are waiting. Try again shortly.")
	}
	if d, ok := errors.AsType[*session.Dropped](err); ok {
		switch d.Reason {
		case session.DropRefused:
			return T("Not sent: an earlier change to the same item was refused.")
		case session.DropUnknown:
			return T("Not sent: an earlier change has an unknown result.")
		case session.DropGone:
			return T("Not sent: the page is gone.")
		case session.DropCancelled:
			return T("Cancelled.")
		}
		return T("Not sent.")
	}
	if _, ok := errors.AsType[*session.Unknown](err); ok {
		return T("No answer from the server: the change may or may not be saved. The page is reloaded.")
	}
	switch {
	case errors.Is(err, context.Canceled):
		return ""
	}
	// Other errors are internal: show a fixed text, never err.Error().
	return T("The request failed.")
}

// View draws the app.
func (m *model) View() tea.View {
	v := tea.NewView(m.render())
	m.r.images.seen()
	v.AltScreen = true
	v.Cursor = m.cursor
	if m.shell != nil {
		v.WindowTitle = m.shell.Title
	}
	return v
}

// renderPage draws the page rows, scrolled so the selection shows. Only the
// rows on screen are drawn, so the work per frame does not grow with the
// page.
func (m *model) renderPage(pv *pageView, width, height int) string {
	// The menu never goes empty without a sign: it shows its problem
	// with a way to try again (spec 10.6).
	retry := ""
	if pv.region == menuID {
		retry = "\n" + Styles.Key.Render("r") + " " + Styles.Dim.Render(T("try again"))
	}
	if pv.snap.Gone != nil {
		g := pv.snap.Gone
		msg := T("This page is no longer available.")
		if g.Detail != "" {
			msg = Clean(clip(g.Detail, maxText))
		}
		return lipgloss.NewStyle().MaxWidth(width).Render(Styles.Problem.Render(msg) + retry)
	}
	if pv.page == nil {
		if pv.snap.Err != nil {
			return lipgloss.NewStyle().MaxWidth(width).Render(Styles.Problem.Render(errText(pv.snap.Err)) + retry)
		}
		// Nothing was on view before this page: a placeholder, only once
		// it is slow.
		if pv.slow() {
			return Styles.Dim.Render(T("Loading…"))
		}
		return ""
	}
	if pv.region == menuID {
		pv.current = m.currentEntry(pv)
	}
	problems := m.renderProblems(pv, width)
	listH := height
	if problems != "" {
		listH = max(1, height-lipgloss.Height(problems)-1)
	}
	pv.selEnd = -1
	if pv.lens != nil {
		out := m.lensView(pv, width, listH)
		if problems != "" {
			out = lipgloss.NewStyle().Height(listH).Render(out) + "\n" + problems
		}
		return out
	}
	if len(pv.rows) == 0 {
		return Styles.Dim.Render(T("Nothing here yet. p for page actions."))
	}
	if pv.viewW != width || pv.viewH != listH {
		pv.viewW, pv.viewH = width, listH
	}
	pv.top = min(max(pv.top, 0), len(pv.rows)-1)
	sel := pv.sel
	if sel >= 0 && sel < pv.top {
		pv.top = sel
	}
	lines, selEnd := m.rowsFrom(pv, pv.top, width, listH)
	if sel >= 0 && (selEnd < 0 || selEnd > listH) {
		// The selection is below the screen: find the first row from which
		// it fits, going up from the selection.
		top, h := sel, 0
		for j := sel; j >= 0; j-- {
			n := len(m.rowLines(pv, j, width, listH))
			if h+n > listH && j < sel {
				break
			}
			h += n
			top = j
		}
		pv.top = top
		lines, selEnd = m.rowsFrom(pv, pv.top, width, listH)
	}
	pv.selEnd = selEnd
	out := strings.Join(lines, "\n")
	if problems != "" {
		out = lipgloss.NewStyle().Height(listH).Render(out) + "\n" + problems
	}
	return out
}

// rowsFrom draws rows from row top until height lines are full. selEnd is
// the line after the selection, or -1 when the selection is not drawn.
func (m *model) rowsFrom(pv *pageView, top, width, height int) (lines []string, selEnd int) {
	selEnd = -1
	selStart := -1
	for i := top; i < len(pv.rows) && len(lines) < height; i++ {
		if i == pv.sel {
			selStart = len(lines)
		}
		lines = append(lines, m.rowLines(pv, i, width, height)...)
		if i == pv.sel {
			selEnd = len(lines)
		}
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	if m.mark != nil && m.mark.pv == pv && selStart >= 0 && pv.stop(pv.sel) {
		// The lines are cached: mark a copy.
		lines = slices.Clone(lines)
		m.markLine(lines, selStart, selEnd-selStart, width)
	}
	return lines, selEnd
}

// dimMarker returns the lines of a selected row with the selection marker
// dim: the selection of a pane without the keyboard stays in view, but
// only the focused pane shows the bright marker. The rows are cached with
// the bright marker, so a change of focus redraws nothing.
func dimMarker(lines []string) []string {
	out := make([]string, len(lines))
	for j, l := range lines {
		l = strings.Replace(l, Styles.Marker.Render("▌◆"), Styles.Dim.Render("▌")+Styles.Marker.Render("◆"), 1)
		l = strings.Replace(l, Styles.Marker.Render("▌•"), Styles.Dim.Render("▌")+Styles.Marker.Render("•"), 1)
		out[j] = strings.Replace(l, Styles.Marker.Render("▌ "), Styles.Dim.Render("▌ "), 1)
	}
	return out
}

// titled reports whether block row i is the only child of the section
// header just above it and has the same name, so its title is on screen. A
// block that draws its label as a heading ([WithHeading]) may have siblings.
func (pv *pageView) titled(i int) bool {
	if i == 0 {
		b := pv.rows[i].block
		return b != nil && pv.page != nil && pv.page.Subject == b.ID && b.Label != "" && b.Label == pv.page.Title
	}
	if pv.rows[i].block == nil {
		return false
	}
	h, b := pv.rows[i-1], pv.rows[i]
	if h.markup == nil || h.markup.Layout() || b.depth != h.depth+1 || h.markup.Name() != b.block.Label {
		return false
	}
	if pv.rs != nil && pv.rs.headings[b.block.Type] {
		return true
	}
	return i+1 >= len(pv.rows) || pv.rows[i+1].depth <= h.depth
}

// rowLines draws row i, at most height lines, with a blank line before a
// markup header or the first link.
func (m *model) rowLines(pv *pageView, i, width, height int) []string {
	b := pv.rows[i].block
	key := drawKey{i, width, height, i == pv.sel, b != nil && pv.marked[b.ID], b != nil && b.ID == pv.current}
	out, ok := pv.drawn[key]
	if !ok {
		out = m.drawRow(pv, i, width, height)
		pv.drawn[key] = out
	}
	if i == pv.sel && m.focusedPV() != pv {
		out = dimMarker(out)
	}
	return out
}

func (m *model) drawRow(pv *pageView, i, width, height int) []string {
	r := pv.rows[i]
	if r.block != nil {
		if fd := pv.fields[r.block.ID]; fd != nil && fd.hidden {
			return nil
		}
	}
	if r.action != nil && pv.actionHidden(r.action) {
		return nil
	}
	ind := strings.Repeat("  ", r.depth)
	w := max(10, width-len(ind)-2)
	// A row whose enter opens a page ends its first line with a dim ›.
	opens := pv.stop(i) && (r.block != nil || r.markup != nil) && pv.openAction(r) != nil && !pv.controlOf(r.block).takes["enter"]
	if opens {
		w = max(10, w-2)
	}
	var s string
	gap := r.gap
	var parts []string
	switch {
	case r.action != nil:
		s = drawButton(r.action)
	case r.block != nil && pv.fields[r.block.ID] != nil && pv.fields[r.block.ID].choiceList():
		parts = drawChoiceField(pv.fields[r.block.ID], w, height, i == pv.sel)
		if pv.problemIDs[r.block.ID] {
			parts = append(parts, Styles.Problem.Render("  ⚠ see below"))
		}
	case r.block != nil && pv.fields[r.block.ID] != nil:
		s = drawField(pv.fields[r.block.ID], i == pv.sel)
		if pv.problemIDs[r.block.ID] {
			s += "\n" + Styles.Problem.Render("  ⚠ see below")
		}
	case r.block != nil:
		s = pv.rs.blockTitled(r.block, w, i == pv.sel, pv.titled(i))
		if c := pv.onBlock[r.block.ID]; c != nil {
			s = withMark(s, m.r.linkItem(LinkItem{Link: c.link, From: pv.names[c.link.From], To: pv.names[c.link.To], Width: w, OnBlock: true}))
		}
		if pv.problemIDs[r.block.ID] {
			s += "\n" + Styles.Problem.Render("  ⚠ see below")
		}
	case r.markup != nil:
		gap = i > 0
		acts := headerHints(pv.headerActions(r.markup))
		s = m.r.markupHeader(r.markup, max(10, w-lipgloss.Width(acts)), r.depth)
		if acts != "" {
			first, rest, _ := strings.Cut(s, "\n")
			s = first + acts
			if rest != "" {
				s += "\n" + rest
			}
		}
	case r.link != nil:
		from, ok1 := pv.names[r.link.From]
		to, ok2 := pv.names[r.link.To]
		if !ok1 || !ok2 {
			return nil
		}
		gap = i == 0 || pv.rows[i-1].link == nil
		s = m.r.link(r.link, from, to, w)
	}
	// A renderer may return any amount of text: draw what fits.
	if parts == nil {
		s = clip(s, maxRowBytes)
		parts = wrapRow(s, w, height)
	}
	if opens && len(parts) > 0 {
		parts[0] += Styles.Dim.Render(" ›")
	}
	var out []string
	if gap {
		out = append(out, "")
	}
	marker := "  "
	current := r.block != nil && r.block.ID == pv.current
	switch {
	case current && i == pv.sel:
		marker = Styles.Marker.Render("▌•")
	case current:
		marker = Styles.Marker.Render(" •")
	case r.block != nil && pv.marked[r.block.ID] && i == pv.sel:
		marker = Styles.Marker.Render("▌◆")
	case r.block != nil && pv.marked[r.block.ID]:
		marker = Styles.Marker.Render(" ◆")
	case i == pv.sel:
		marker = Styles.Marker.Render("▌ ")
	}
	for _, l := range parts {
		out = append(out, ind+marker+l)
	}
	return out
}

// headerHints draws a header's actions inline: " · label [key]", dim.
func headerHints(acts []*halyard.Action) string {
	var b strings.Builder
	for _, a := range acts {
		b.WriteString(Styles.Dim.Render(" · " + Line(clip(a.Label, 40))))
		if a.Key != "" && !slices.Contains(reserved, a.Key) {
			b.WriteString(" " + Styles.Key.Render(a.Key))
		}
	}
	return b.String()
}

// Limits on what one row or text may cost to draw.
const (
	maxRowBytes = 64 << 10
	maxText     = 16 << 10
)

// clip cuts s to at most n bytes, on a rune boundary, marking the cut.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := n
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i] + "…"
}

func (m *model) renderProblems(pv *pageView, width int) string {
	var lines []string
	name := func(id string) string {
		if n, ok := pv.names[id]; ok {
			return n + ": "
		}
		return ""
	}
	const most = 5
	ps := append(cleanProblems(pv.snap.Problems), cleanProblems(pv.snap.Warnings)...)
	ps = append(ps, pv.page.Warnings...)
	nProblems := len(pv.snap.Problems)
	for i, p := range ps {
		if i == most {
			lines = append(lines, Styles.Dim.Render(fmt.Sprintf(T("and %d more"), len(ps)-most)))
			break
		}
		text := name(p.Subject) + clip(problemText(p), maxText)
		if i < nProblems {
			lines = append(lines, Styles.Problem.Render("✗ "+text))
		} else {
			lines = append(lines, Styles.Warning.Render("! "+text))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return lipgloss.NewStyle().Width(width).MaxHeight(most + 4).Render(strings.Join(lines, "\n"))
}

func problemText(p halyard.Problem) string {
	if p.Detail != "" {
		return p.Detail
	}
	return p.Code
}

const helpText = `Keys

  j/k, ↑/↓     next item that acts; scrolls past text
  J/K          next/previous item in the open detail panel
  g/G          first, last
  pgdn/pgup    scroll a screen (ctrl+d/ctrl+u half)
  enter        what the status line says: open, edit, run
  a            actions of the selection
  e            edit the selection: a field, or its edit
               action; a long text opens in $EDITOR
  v            choose a passage to quote (vim keys, v, enter)
  p            page actions
  space        select for a bulk action
  /            filter
  : or ctrl+k  search items
  r            reload
  esc          close an open overlay or detail page, else
               back; on the first screen, open the menu; in a
               region, close its top page
  [ and ]      back and forward (alt+←/→ too)
  m            menu: open it, or close it again
  tab, f6      next pane: nav, regions, main (f6 also from
               a form; ctrl+b works too)
  shift+tab    previous pane
  ctrl+n       toggle automatic or hidden sidebar
  q            close panel, go back, or quit at the root

An action's own key runs it on the selection. g then a
navigation key opens that entry.`

var _ tea.Model = (*model)(nil)

// redrawAll drops the drawn rows of every open page, after a style
// change.
func (m *model) redrawAll() {
	for _, pv := range m.stack {
		pv.drawn = map[drawKey][]string{}
	}
	for _, rg := range m.regions {
		if rg.pv != nil {
			rg.pv.drawn = map[drawKey][]string{}
		}
	}
}

// leftSubmit reports the result of a submit from a page the user has left
// (spec 7.3), so a refused save is never lost silently.
func (m *model) leftSubmit(msg submittedMsg) {
	switch {
	case msg.err != nil:
		if pe, ok := errors.AsType[*client.ProblemError](msg.err); ok && client.StreamStatus(pe.Status) == client.StreamGone {
			m.setError(T("A change on a page you left was not saved: the page is gone."))
		} else if _, ok := errors.AsType[*session.Unknown](msg.err); ok {
			m.setError(T("A change on a page you left got no answer: it may or may not be saved."))
		} else {
			m.setError(T("A change on a page you left was not sent."))
		}
	case msg.out != nil && msg.out.Outcome != halyard.Stored:
		text := T("A change on a page you left was refused.")
		// Only a problem with a code is shown, as on an open page.
		if i := slices.IndexFunc(msg.out.Refused, func(p halyard.Problem) bool { return p.Code != "" }); i >= 0 {
			text += " " + Line(clip(problemText(cleanProblems(msg.out.Refused[i : i+1])[0]), 512))
		}
		m.setError(text)
	}
}

// samePage reports whether two paths differ at most in their query.
func samePage(a, b string) bool {
	a, _, _ = strings.Cut(a, "?")
	b, _, _ = strings.Cut(b, "?")
	return a == b
}
