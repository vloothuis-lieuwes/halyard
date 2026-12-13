package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/rivo/uniseg"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
)

// Passage selection for a quote gesture (spec 6.4, proposal
// tui-quote-selection). v on a block with a quote action, or the action
// in the a menu, opens a view of the block's displayed text (its
// passage, [WithPassage]) in place of the page body. Keys move a cursor
// by grapheme cluster as in vim; v and V start a selection; enter sends
// the quote action with the passage; esc drops the selection, then
// closes the view.

// textSel is the open selection view on one block.
type textSel struct {
	pv    *pageView
	id    string // the block
	label string // its name, cleaned
	key   string // the passage as built, to see it change
	// twin is set when the view opened from the action menu: enter
	// without a selection then sends the action without values.
	twin bool

	cells     []gcell
	leads     []string         // per passage line: drawn before its first part
	hangs     []string         // per passage line: drawn before its wrapped parts
	gaps      []bool           // per passage line: a blank row before it
	styles    []lipgloss.Style // run styles; cells point in by index, 0 unstyled
	lineStart []int            // first cell of each passage line, and len(cells)
	disp      []rune           // the displayed text: no Extra, "\n" between lines
	bound     []bool           // cluster boundaries of disp

	cur    int // the cursor, a cell
	anchor int // the other end, or -1 before there is a selection
	lines  bool
	gWait  bool // g pressed; gg goes to the start

	rows  []srow
	width int
	col   int // the column j and k keep, or -1
}

// gcell is one grapheme cluster of the passage.
type gcell struct {
	s     string
	w     int // terminal cells
	src   int // offset in the block's text, or -1
	extra bool
	line  int // passage line
	off   int // offset in disp, or -1 for Extra
	mark  bool
	space bool
	style int // index in textSel.styles
}

// srow is one drawn row: cells [start, end) of passage line line.
type srow struct {
	line, start, end int
	first            bool
	blank            bool // a Gap row: drawn empty, never holds the cursor
}

// isQuoteSpace reports whether r is white space as JavaScript's \s
// matches it, so that every client trims a quote alike.
func isQuoteSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// quoteActions returns the quote gesture actions of block id.
func (pv *pageView) quoteActions(id string) []*halyard.Action {
	if pv.res == nil {
		return nil
	}
	var out []*halyard.Action
	for _, a := range pv.controlOffers(pv.blockByID[id], pv.res.BlockActions(id)) {
		if action.IsQuote(a) && a.Kind == halyard.KindSubmit {
			out = append(out, a)
		}
	}
	return out
}

// selectedBlock returns the block selected on pv: the cursor row of a
// list, or the lens's selection when it is a block.
func (m *model) selectedBlock(pv *pageView) *halyard.Block {
	if pv.lens != nil {
		var id string
		if !m.guard(pv, func() { id = pv.lens.Selected() }) {
			return nil
		}
		return pv.blockByID[id]
	}
	if r, ok := pv.selected(); ok {
		return r.block
	}
	return nil
}

// buildSel lays out the passage of block b, or returns nil when it has
// no text to select.
func (m *model) buildSel(pv *pageView, b *halyard.Block) *textSel {
	plines, ok := m.r.passage(b)
	if !ok {
		return nil
	}
	s := newTextSel(b, plines)
	if s != nil {
		s.pv = pv
	}
	return s
}

// newTextSel lays out passage plines of block b, or returns nil when
// nothing in it can be selected.
func newTextSel(b *halyard.Block, plines []PassageLine) *textSel {
	text, _ := b.Props["text"].(string)
	textLen := len([]rune(text))
	covered := markCover(halyard.Marks(b), textLen)
	s := &textSel{id: b.ID, label: Line(clip(nameOrItem(b), 200)), anchor: -1, col: -1, styles: []lipgloss.Style{{}}}
	var key strings.Builder
	gap := false
	for _, pl := range plines {
		start := len(s.cells)
		line := len(s.leads)
		gap = gap || pl.Gap
		for _, run := range pl.Runs {
			t := Line(run.Text)
			src := run.Src
			if t != run.Text || src < 0 || src+len([]rune(t)) > textLen {
				src = -1
			}
			key.WriteString(t)
			key.WriteByte(0)
			first := len(s.cells)
			s.addRun(t, src, run.Extra, line, covered)
			if !isPlain(run.Style) && len(s.cells) > first {
				for i := first; i < len(s.cells); i++ {
					s.cells[i].style = len(s.styles)
				}
				s.styles = append(s.styles, run.Style)
			}
		}
		if len(s.cells) == start {
			continue
		}
		key.WriteString(pl.Lead + "\x00" + pl.Hang + "\n")
		s.leads = append(s.leads, Line(pl.Lead))
		s.hangs = append(s.hangs, Line(pl.Hang))
		s.gaps = append(s.gaps, gap && line > 0)
		gap = false
		s.lineStart = append(s.lineStart, start)
	}
	s.lineStart = append(s.lineStart, len(s.cells))
	s.key = key.String()
	// The displayed text and its cluster boundaries.
	s.bound = []bool{true}
	for i := range s.cells {
		c := &s.cells[i]
		if c.extra {
			c.off = -1
			continue
		}
		if len(s.disp) > 0 && i > 0 && s.cells[i-1].line != c.line {
			s.disp = append(s.disp, '\n')
			s.bound = append(s.bound, true)
		}
		c.off = len(s.disp)
		for range []rune(c.s) {
			s.disp = append(s.disp, 0)
			s.bound = append(s.bound, false)
		}
		copy(s.disp[c.off:], []rune(c.s))
		s.bound[len(s.disp)] = true
	}
	first := s.step(-1, 1)
	if first < 0 {
		return nil
	}
	s.cur = first
	return s
}

// markCover returns for each code point of a text of n code points
// whether a mark covers it: one sweep over the mark ends.
func markCover(marks []halyard.Mark, n int) []bool {
	if len(marks) == 0 {
		return nil
	}
	depth := make([]int, n+1)
	for _, mk := range marks {
		if from, to := max(mk.Start, 0), min(mk.End, n); from < to {
			depth[from]++
			depth[to]--
		}
	}
	out := make([]bool, n)
	for i, d := 0, 0; i < n; i++ {
		d += depth[i]
		out[i] = d > 0
	}
	return out
}

// addRun splits t into grapheme clusters. A cluster that takes no cells
// joins the one before it, so the cursor never rests where nothing shows.
func (s *textSel) addRun(t string, src int, extra bool, line int, covered []bool) {
	state := -1
	at := src
	for t != "" {
		var c string
		var w int
		c, t, w, state = uniseg.FirstGraphemeClusterInString(t, state)
		n := len([]rune(c))
		if c == "\t" {
			c, w = " ", 1
		}
		if w == 0 && len(s.cells) > 0 {
			last := &s.cells[len(s.cells)-1]
			if last.line == line && last.extra == extra {
				last.s += c
				if src >= 0 {
					at += n
				}
				continue
			}
		}
		cell := gcell{s: c, w: w, src: -1, extra: extra, line: line}
		if src >= 0 {
			cell.src = at
			if covered != nil && at < len(covered) {
				cell.mark = covered[at]
			}
			at += n
		}
		r := []rune(c)
		cell.space = len(r) == 1 && isQuoteSpace(r[0])
		s.cells = append(s.cells, cell)
	}
}

// step returns the next cell the cursor can rest on from i in direction
// d (Extra is skipped), or -1.
func (s *textSel) step(i, d int) int {
	for i += d; i >= 0 && i < len(s.cells); i += d {
		if !s.cells[i].extra {
			return i
		}
	}
	return -1
}

// move returns the cell d steps from the cursor, staying at the ends.
func (s *textSel) move(d int) int {
	if n := s.step(s.cur, d); n >= 0 {
		return n
	}
	return s.cur
}

// wordAt reports whether cell i is part of a word.
func (s *textSel) wordAt(i int) bool { return i >= 0 && !s.cells[i].space }

// wordStart reports whether movable cell i starts a word.
func (s *textSel) wordStart(i int) bool {
	p := s.step(i, -1)
	return s.wordAt(i) && (p < 0 || !s.wordAt(p) || s.cells[p].line != s.cells[i].line)
}

// wordEnd reports whether movable cell i ends a word.
func (s *textSel) wordEnd(i int) bool {
	n := s.step(i, 1)
	return s.wordAt(i) && (n < 0 || !s.wordAt(n) || s.cells[n].line != s.cells[i].line)
}

// find returns the first movable cell from the cursor in direction d for
// which ok holds, or the last one in that direction.
func (s *textSel) find(d int, ok func(int) bool) int {
	last := s.cur
	for i := s.step(s.cur, d); i >= 0; i = s.step(i, d) {
		if ok(i) {
			return i
		}
		last = i
	}
	return last
}

// lineEdge returns the first (d < 0) or last movable cell of passage
// line l, or -1.
func (s *textSel) lineEdge(l, d int) int {
	if d < 0 {
		return s.step(s.lineStart[l]-1, 1)
	}
	return s.step(s.lineStart[l+1], -1)
}

// bounds returns the first and last selected cell, whole lines in line
// mode.
func (s *textSel) bounds() (lo, hi int, ok bool) {
	if s.anchor < 0 {
		return 0, 0, false
	}
	lo, hi = min(s.anchor, s.cur), max(s.anchor, s.cur)
	if s.lines {
		lo = s.lineEdge(s.cells[lo].line, -1)
		hi = s.lineEdge(s.cells[hi].line, 1)
	}
	return lo, hi, true
}

// values returns the submit values of the selection (spec 6.4) and the
// quote's length in code points. They are nil without a selection or
// when the length is out of bounds.
func (s *textSel) values() (map[string]any, int) {
	lo, hi, ok := s.bounds()
	if !ok {
		return nil, 0
	}
	// The selected displayed text: from the first movable cell to the
	// end of the last.
	start := s.cells[lo].off
	end := s.cells[hi].off + len([]rune(s.cells[hi].s))
	for start < end && isQuoteSpace(s.disp[start]) {
		start++
	}
	for end > start && isQuoteSpace(s.disp[end-1]) {
		end--
	}
	n := end - start
	if n < 1 || n > halyard.MaxQuote {
		return nil, n
	}
	pre := max(0, start-halyard.MaxContext)
	for pre < start && !s.bound[pre] {
		pre++
	}
	post := min(len(s.disp), end+halyard.MaxContext)
	for post > end && !s.bound[post] {
		post--
	}
	return map[string]any{
		"quote":  string(s.disp[start:end]),
		"prefix": string(s.disp[pre:start]),
		"suffix": string(s.disp[end:post]),
	}, n
}

// startSelect opens the view on the selected block of pv, from v.
func (m *model) startSelect(pv *pageView) {
	b := m.selectedBlock(pv)
	if b == nil {
		return
	}
	if len(pv.quoteActions(b.ID)) == 0 {
		m.setInfo(T("Nothing here takes a passage."))
		return
	}
	if !m.openSelect(pv, b, false) {
		m.setInfo(T("This text cannot be selected here. a offers the action without a passage."))
	}
}

// openSelect opens the view on block b, and reports whether b has a
// passage.
func (m *model) openSelect(pv *pageView, b *halyard.Block, twin bool) bool {
	s := m.buildSel(pv, b)
	if s == nil {
		return false
	}
	s.twin = twin
	m.textSel = s
	m.setInfo(fmt.Sprintf(T("Choose a passage in %s."), s.label))
	return true
}

// selectKey handles a key while the view is open.
func (m *model) selectKey(k tea.KeyPressMsg) tea.Cmd {
	s := m.textSel
	key := k.String()
	if m.help {
		m.helpKey(key)
		return nil
	}
	if s.gWait {
		s.gWait = false
		if key == "g" {
			s.cur = s.step(-1, 1)
			s.col = -1
		}
		return nil
	}
	if strings.HasPrefix(key, "shift+") && s.anchor < 0 {
		s.anchor = s.cur
	}
	keepCol := false
	switch strings.TrimPrefix(key, "shift+") {
	case "esc":
		if s.anchor >= 0 {
			s.anchor, s.lines = -1, false
			m.setInfo(T("Selection cleared."))
			return nil
		}
		m.endSelect()
		m.setInfo(T("Cancelled."))
		return nil
	case "enter":
		return m.runQuote()
	case "?":
		m.openHelp()
		return nil
	case "v", "V":
		lines := key == "V"
		switch {
		case s.anchor >= 0 && s.lines == lines:
			s.anchor, s.lines = -1, false
			m.setInfo(T("Selection cleared."))
			return nil
		case s.anchor < 0:
			s.anchor = s.cur
		}
		s.lines = lines
		if lines {
			m.setInfo(T("Selecting whole lines."))
		} else {
			m.setInfo(T("Selection starts here."))
		}
		return nil
	case "o":
		if s.anchor >= 0 {
			s.anchor, s.cur = s.cur, s.anchor
		}
	case "left", "h":
		s.cur = s.move(-1)
	case "right", "l":
		s.cur = s.move(1)
	case "w":
		s.cur = s.find(1, s.wordStart)
	case "b":
		s.cur = s.find(-1, s.wordStart)
	case "e":
		s.cur = s.find(1, s.wordEnd)
	case "up", "k":
		s.vertical(-1)
		keepCol = true
	case "down", "j":
		s.vertical(1)
		keepCol = true
	case "home", "0":
		if r, ok := s.row(); ok {
			if c := s.step(s.rows[r].start-1, 1); c >= 0 && c < s.rows[r].end {
				s.cur = c
			}
		}
	case "end", "$":
		if r, ok := s.row(); ok {
			if c := s.step(s.rows[r].end, -1); c >= s.rows[r].start {
				s.cur = c
			}
		}
	case "}":
		if l := s.cells[s.cur].line + 1; l < len(s.leads) {
			s.cur = s.lineEdge(l, -1)
		} else {
			s.cur = s.lineEdge(len(s.leads)-1, 1)
		}
	case "{":
		l := s.cells[s.cur].line
		if first := s.lineEdge(l, -1); first != s.cur || l == 0 {
			s.cur = first
		} else {
			s.cur = s.lineEdge(l-1, -1)
		}
	case "g":
		s.gWait = true
	case "G":
		s.cur = s.step(len(s.cells), -1)
	default:
		return nil
	}
	if !keepCol {
		s.col = -1
	}
	return nil
}

// layout wraps the passage at width: between words where a row is full,
// a word longer than a row cut at a cluster. Leads and hangs take their
// own width.
func (s *textSel) layout(width int) {
	if s.rows != nil && s.width == width {
		return
	}
	s.rows, s.width = nil, width
	for l := range s.leads {
		start, end := s.lineStart[l], s.lineStart[l+1]
		if s.gaps[l] {
			s.rows = append(s.rows, srow{line: l, start: start, end: start, blank: true})
		}
		first := true
		for start < end {
			pre := s.hangs[l]
			if first {
				pre = s.leads[l]
			}
			room := max(1, width-lipgloss.Width(pre))
			w, j, lastSpace := 0, start, -1
			for j < end {
				if w+s.cells[j].w > room {
					break
				}
				if s.cells[j].space {
					lastSpace = j
				}
				w += s.cells[j].w
				j++
			}
			if j < end && lastSpace >= start && lastSpace+1 > start {
				j = lastSpace + 1
			}
			if j == start {
				j++
			}
			s.rows = append(s.rows, srow{line: l, start: start, end: j, first: first})
			start, first = j, false
		}
	}
}

// row returns the drawn row that holds the cursor.
func (s *textSel) row() (int, bool) {
	for i, r := range s.rows {
		if s.cur >= r.start && s.cur < r.end {
			return i, true
		}
	}
	return 0, false
}

// colOf returns the column of cell i in row r, after the lead.
func (s *textSel) colOf(r srow, i int) int {
	c := 0
	for j := r.start; j < i; j++ {
		c += s.cells[j].w
	}
	return c
}

// vertical moves the cursor d drawn rows, keeping its column.
func (s *textSel) vertical(d int) {
	r, ok := s.row()
	if !ok {
		return
	}
	if s.col < 0 {
		s.col = s.colOf(s.rows[r], s.cur)
	}
	for n := r + d; n >= 0 && n < len(s.rows); n += d {
		t := s.rows[n]
		best, c := -1, 0
		for j := t.start; j < t.end; j++ {
			if !s.cells[j].extra && (best < 0 || c <= s.col) {
				best = j
			}
			c += s.cells[j].w
		}
		if best >= 0 {
			s.cur = best
			return
		}
	}
}

// selectView draws the view in width by height cells, and returns where
// the cursor is: its row and column in the view.
func (m *model) selectView(width, height int) (string, int, int) {
	s := m.textSel
	s.layout(max(1, width))
	lo, hi, has := s.bounds()
	sel := lipgloss.NewStyle().Reverse(true)
	cur := lipgloss.NewStyle().Reverse(true).Bold(true)
	bodyH := max(1, height-2)
	at, _ := s.row()
	top := 0
	if len(s.rows) > bodyH {
		top = min(max(0, at-bodyH/2), len(s.rows)-bodyH)
	}
	out := []string{Styles.Title.Render(ansiCut(s.label, width)), ""}
	curRow, curCol := 0, 0
	for i := top; i < len(s.rows) && i < top+bodyH; i++ {
		r := s.rows[i]
		if r.blank {
			out = append(out, "")
			continue
		}
		pre := s.hangs[r.line]
		if r.first {
			pre = s.leads[r.line]
		}
		var b strings.Builder
		b.WriteString(Styles.Dim.Render(pre))
		// Cells of one look are drawn in one piece: kind 0 plain, 1 the
		// cursor, 2 selected, 3 Extra; +4 under a mark.
		kind := func(j int) int {
			c := s.cells[j]
			k := 0
			switch {
			case j == s.cur:
				k = 1
			case has && j >= lo && j <= hi && !c.extra:
				k = 2
			case c.extra:
				k = 3
			}
			if c.mark {
				k += 4
			}
			return k
		}
		styles := [8]lipgloss.Style{lipgloss.NewStyle(), cur, sel, Styles.Dim}
		for k := range 4 {
			styles[k+4] = styles[k].Underline(true)
		}
		var piece strings.Builder
		for j := r.start; j < r.end; {
			k, st := kind(j), s.cells[j].style
			if j == s.cur {
				curRow, curCol = len(out), lipgloss.Width(pre)+s.colOf(r, j)
			}
			piece.Reset()
			for ; j < r.end && kind(j) == k && s.cells[j].style == st; j++ {
				piece.WriteString(s.cells[j].s)
			}
			switch {
			case k == 0 && st == 0:
				b.WriteString(piece.String())
			case st == 0 || k == 3 || k == 7:
				b.WriteString(styles[k].Render(piece.String()))
			default:
				// The run's look under the cursor, selection and mark.
				b.WriteString(styles[k].Inherit(s.styles[st]).Render(piece.String()))
			}
		}
		out = append(out, b.String())
	}
	return strings.Join(out, "\n"), curRow, curCol
}

// isPlain reports whether st draws text as it is.
func isPlain(st lipgloss.Style) bool {
	return st.String() == "" && st.Render("x") == "x"
}

// ansiCut cuts plain s to width cells.
func ansiCut(s string, width int) string {
	return lipgloss.NewStyle().MaxWidth(max(1, width)).Render(s)
}

// runQuote runs the block's quote action with the selected passage. With
// several quote actions a menu picks one. In a view opened from the
// action menu, enter without a selection sends no values (spec 6.4).
func (m *model) runQuote() tea.Cmd {
	s := m.textSel
	values, n := s.values()
	switch {
	case s.anchor < 0 && s.twin:
		values = nil
	case s.anchor < 0:
		m.setError(T("Select a passage first: v, then move."))
		return nil
	case values == nil:
		m.setError(fmt.Sprintf(T("Select 1 to %d characters."), halyard.MaxQuote))
		return nil
	case action.QuoteProblem(values) != "" || n == 0:
		m.setError(T("This passage cannot be sent."))
		return nil
	}
	pv, id := s.pv, s.id
	acts := pv.quoteActions(id)
	m.endSelect()
	run := func(a *halyard.Action) tea.Cmd {
		return m.ask(pv, a, session.Performance{Subject: id, Values: values})
	}
	switch len(acts) {
	case 0:
		m.setError(T("This action is not available here."))
		return nil
	case 1:
		return run(acts[0])
	}
	mn := &menu{title: T("Passage")}
	for _, a := range acts {
		mn.items = append(mn.items, menuItem{label: a.Label, run: func(*model) tea.Cmd { return run(a) }})
	}
	return func() tea.Msg { return openMenuMsg{mn} }
}

// endSelect closes the view.
func (m *model) endSelect() {
	m.textSel = nil
}

// keepSelect follows a change of pv: the view closes when its block
// left or its passage changed.
func (m *model) keepSelect(pv *pageView) {
	s := m.textSel
	if s == nil || s.pv != pv {
		return
	}
	b := pv.blockByID[s.id]
	if b != nil && len(pv.quoteActions(s.id)) > 0 {
		if n := m.buildSel(pv, b); n != nil && n.key == s.key {
			return
		}
	}
	m.endSelect()
	m.setInfo(T("The text changed; the selection was cleared."))
}

// selectHints are the key bar's hints while the view is open, most
// needed first so a narrow bar keeps enter and esc.
func (m *model) selectHints() []hint {
	s := m.textSel
	if s.anchor < 0 {
		hs := []hint{{key: "v", label: T("select")}, {key: "V", label: T("lines")}}
		if s.twin {
			hs = append([]hint{{key: "enter", label: m.quoteLabel()}}, hs...)
		}
		return append(hs, hint{key: "esc", label: T("close")}, hint{key: "w/b", label: T("word")})
	}
	values, n := s.values()
	count := fmt.Sprintf("%d/%d", n, halyard.MaxQuote)
	if values == nil && n > halyard.MaxQuote {
		count = Styles.Problem.Render(count)
	}
	hs := []hint{{label: count}}
	if values != nil {
		hs = append(hs, hint{key: "enter", label: m.quoteLabel()})
	}
	return append(hs, hint{key: "esc", label: T("clear")}, hint{key: "o", label: T("other end")}, hint{key: "w/b", label: T("word")})
}

// quoteLabel is what enter does in the view: the action's label when the
// block has one quote action.
func (m *model) quoteLabel() string {
	s := m.textSel
	if acts := s.pv.quoteActions(s.id); len(acts) == 1 {
		return barLabel(acts[0].Label)
	}
	return T("quote")
}

// quoteHint is the key bar hint for v on the selected block: the quote
// action's label, when the block takes a passage and its type gives one.
func (m *model) quoteHint(pv *pageView) (hint, bool) {
	b := m.selectedBlock(pv)
	if b == nil {
		return hint{}, false
	}
	acts := pv.quoteActions(b.ID)
	if _, ok := m.r.passages[b.Type]; !ok || len(acts) == 0 {
		return hint{}, false
	}
	label := T("quote")
	if len(acts) == 1 {
		label = barLabel(acts[0].Label)
	}
	return hint{key: "v", label: label}, true
}

// quoteTwin reports whether a is a quote action whose block has a
// passage, and opens the view on it.
func (m *model) quoteTwin(pv *pageView, a *halyard.Action, subject string) bool {
	if !action.IsQuote(a) || a.Kind != halyard.KindSubmit ||
		!slices.ContainsFunc(pv.quoteActions(subject), func(q *halyard.Action) bool { return q.ID == a.ID }) {
		return false
	}
	b := pv.blockByID[subject]
	return b != nil && m.openSelect(pv, b, true)
}
