package tui

import (
	"fmt"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/session"
)

// Text selection for a quote gesture (spec 6.4). v on a block with a quote
// action shows the block's text with a cursor. The arrows move it; v drops
// an anchor, after which the arrows extend the selection, and the shift
// arrows extend it at once. o moves to the other end, w and b move by
// word, home and end to the ends of the line. enter runs the quote action
// with the passage; esc cancels.

// textSel is a text selection in one block of a list page.
type textSel struct {
	pv   *pageView
	id   string // the block
	text []rune // its displayed text
	cur  int    // the cursor, a code point offset
	// anchor is the other end of the selection, or -1 before there is one.
	anchor int
	// lines is the text laid out at width, as last drawn; col the column
	// up and down keep.
	lines []span
	width int
	col   int
}

// span is one drawn line of the text: code points [start, end).
type span struct{ start, end int }

// selText returns the displayed text of block b that a selection may take,
// or false: the text of a halyard.entry@1, which the app draws as it is.
func selText(b *halyard.Block) ([]rune, bool) {
	if b.Type != baseline.TypeEntryV1 {
		return nil, false
	}
	s, _ := b.Props["text"].(string)
	if s == "" {
		return nil, false
	}
	if len(s) > maxText {
		s = strings.TrimSuffix(clip(s, maxText), "…")
	}
	return []rune(s), true
}

// quoteActions returns the quote gesture actions of block id.
func (pv *pageView) quoteActions(id string) []*halyard.Action {
	var out []*halyard.Action
	for _, a := range pv.res.BlockActions(id) {
		if halyard.IsQuote(a) && a.Kind == halyard.KindSubmit {
			out = append(out, a)
		}
	}
	return out
}

// startSelect starts a selection on the selected block.
func (m *model) startSelect(pv *pageView) {
	r, ok := pv.selected()
	if !ok || r.block == nil || pv.lens != nil {
		return
	}
	if len(pv.quoteActions(r.block.ID)) == 0 {
		m.setInfo(T("Nothing here takes a passage."))
		return
	}
	text, ok := selText(r.block)
	if !ok {
		m.setInfo(T("This text cannot be selected here. a offers the action without a passage."))
		return
	}
	m.textSel = &textSel{pv: pv, id: r.block.ID, text: text, anchor: -1}
	pv.drawn = map[drawKey][]string{}
	m.setInfo("")
}

// bounds returns the selection's first and last code point, inclusive.
func (s *textSel) bounds() (lo, hi int, ok bool) {
	if s.anchor < 0 || len(s.text) == 0 {
		return 0, 0, false
	}
	return min(s.anchor, s.cur), max(s.anchor, s.cur), true
}

// values returns the submit values of the selection (spec 6.4): the
// passage without white space at either end, and up to 32 code points of
// the text before and after it.
func (s *textSel) values() (map[string]any, int) {
	lo, hi, ok := s.bounds()
	if !ok {
		return nil, 0
	}
	for lo <= hi && unicode.IsSpace(s.text[lo]) {
		lo++
	}
	for hi >= lo && unicode.IsSpace(s.text[hi]) {
		hi--
	}
	n := hi - lo + 1
	if n < 1 || n > halyard.MaxQuote {
		return nil, max(n, 0)
	}
	return map[string]any{
		"quote":  string(s.text[lo : hi+1]),
		"prefix": string(s.text[max(0, lo-halyard.MaxContext):lo]),
		"suffix": string(s.text[hi+1 : min(len(s.text), hi+1+halyard.MaxContext)]),
	}, n
}

// selectKey handles a key while a selection is open.
func (m *model) selectKey(k tea.KeyPressMsg) tea.Cmd {
	s := m.textSel
	key := k.String()
	extend := strings.HasPrefix(key, "shift+")
	if extend && s.anchor < 0 {
		s.anchor = s.cur
	}
	switch strings.TrimPrefix(key, "shift+") {
	case "esc":
		m.endSelect()
		return nil
	case "enter":
		return m.runQuote()
	case "v":
		if s.anchor < 0 {
			s.anchor = s.cur
		} else {
			s.anchor = -1
		}
	case "o":
		if s.anchor >= 0 {
			s.anchor, s.cur = s.cur, s.anchor
		}
	case "left", "h":
		s.cur = max(0, s.cur-1)
	case "right", "l":
		s.cur = min(len(s.text)-1, s.cur+1)
	case "w":
		s.cur = s.word(1)
	case "b":
		s.cur = s.word(-1)
	case "up", "k":
		s.vertical(-1)
		return nil
	case "down", "j":
		s.vertical(1)
		return nil
	case "home", "0":
		if l, ok := s.line(); ok {
			s.cur = s.lines[l].start
		}
	case "end", "$":
		if l, ok := s.line(); ok {
			s.cur = max(s.lines[l].start, s.lines[l].end-1)
		}
	default:
		return nil
	}
	s.col = -1
	return nil
}

// word returns the start of the next word (d > 0) or of this or the
// previous word (d < 0).
func (s *textSel) word(d int) int {
	i := s.cur
	space := func(i int) bool { return unicode.IsSpace(s.text[i]) }
	if d > 0 {
		for i < len(s.text)-1 && !space(i) {
			i++
		}
		for i < len(s.text)-1 && space(i) {
			i++
		}
		return i
	}
	if i > 0 {
		i--
	}
	for i > 0 && space(i) {
		i--
	}
	for i > 0 && !space(i-1) {
		i--
	}
	return i
}

// line returns the drawn line that holds the cursor.
func (s *textSel) line() (int, bool) {
	for i, l := range s.lines {
		if s.cur >= l.start && (s.cur < l.end || i == len(s.lines)-1 || s.cur == l.end && s.lines[i+1].start > l.end) {
			return i, true
		}
	}
	return 0, false
}

// vertical moves the cursor d drawn lines, keeping its column.
func (s *textSel) vertical(d int) {
	l, ok := s.line()
	if !ok {
		return
	}
	if s.col < 0 {
		s.col = s.cur - s.lines[l].start
	}
	n := l + d
	if n < 0 || n >= len(s.lines) {
		return
	}
	t := s.lines[n]
	s.cur = min(t.start+s.col, max(t.start, t.end-1))
}

// layout splits the text into drawn lines of at most width cells: at
// each \n, and between words where a line is full. A word longer than a
// line is cut.
func layout(text []rune, width int) []span {
	width = max(1, width)
	var out []span
	start := 0
	for start <= len(text) {
		end := start
		for end < len(text) && text[end] != '\n' {
			end++
		}
		// One paragraph: [start, end).
		i := start
		for {
			w, j, lastSpace := 0, i, -1
			for j < end {
				cw := max(1, lipgloss.Width(string(text[j])))
				if w+cw > width {
					break
				}
				if text[j] == ' ' {
					lastSpace = j
				}
				w += cw
				j++
			}
			if j < end && lastSpace > i {
				j = lastSpace + 1
			}
			if j == i && j < end {
				j++
			}
			out = append(out, span{i, j})
			if j >= end {
				break
			}
			i = j
		}
		start = end + 1
	}
	return out
}

// selectLines draws the selection's block in width by height cells, around
// the cursor.
func (m *model) selectLines(width, height int) []string {
	s := m.textSel
	if s.width != width || s.lines == nil {
		s.lines, s.width = layout(s.text, width), width
	}
	lo, hi, has := s.bounds()
	hl := lipgloss.NewStyle().Reverse(true)
	cursor := lipgloss.NewStyle().Underline(true).Bold(true)
	var out []string
	for _, l := range s.lines {
		var b strings.Builder
		for i := l.start; i < l.end; i++ {
			c := string(s.text[i])
			switch {
			case i == s.cur:
				b.WriteString(cursor.Inherit(hl).Render(c))
			case has && i >= lo && i <= hi:
				b.WriteString(hl.Render(c))
			default:
				b.WriteString(c)
			}
		}
		if s.cur == l.end && l.end < len(s.text) && s.text[l.end] == '\n' {
			// The cursor on a line break.
			b.WriteString(cursor.Render(" "))
		}
		out = append(out, b.String())
	}
	if len(out) > height {
		at, _ := s.line()
		top := min(max(0, at-height/2), len(out)-height)
		out = out[top : top+height]
	}
	return out
}

// runQuote runs the block's quote action with the selected passage. With
// several quote actions a menu picks one.
func (m *model) runQuote() tea.Cmd {
	s := m.textSel
	values, n := s.values()
	if values == nil {
		if s.anchor < 0 {
			m.setError(T("Select a passage first: v, then the arrows."))
		} else {
			m.setError(fmt.Sprintf(T("Select 1 to %d characters."), halyard.MaxQuote))
		}
		return nil
	}
	if p := halyard.QuoteProblem(values); p != "" || n == 0 {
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

// endSelect closes the selection.
func (m *model) endSelect() {
	if m.textSel != nil {
		m.textSel.pv.drawn = map[drawKey][]string{}
	}
	m.textSel = nil
}

// keepSelect follows a change of pv: a selection whose block left, or
// whose text changed, closes.
func (m *model) keepSelect(pv *pageView) {
	s := m.textSel
	if s == nil || s.pv != pv {
		return
	}
	b := pv.blockByID[s.id]
	if b == nil {
		m.endSelect()
		return
	}
	text, ok := selText(b)
	if !ok || string(text) != string(s.text) {
		m.endSelect()
		m.setInfo(T("The text changed; the selection was cleared."))
	}
}

// selectHint is the footer while a selection is open.
func (m *model) selectHint() string {
	s := m.textSel
	values, n := s.values()
	var count string
	switch {
	case s.anchor < 0:
		return T("arrows move · v or shift+arrows select · esc cancel")
	case values == nil && n > halyard.MaxQuote:
		count = Styles.Problem.Render(fmt.Sprintf("%d/%d", n, halyard.MaxQuote))
	default:
		count = fmt.Sprintf("%d/%d", n, halyard.MaxQuote)
	}
	hint := count + " · " + T("arrows extend · o other end · w/b word")
	if values != nil {
		label := T("quote")
		if acts := s.pv.quoteActions(s.id); len(acts) == 1 {
			label = Line(clip(acts[0].Label, 40))
		}
		hint += " · enter " + label
	}
	return hint + " · " + T("esc cancel")
}
