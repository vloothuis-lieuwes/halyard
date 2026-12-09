package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

// hintText is the key bar hints as plain text.
func hintText(hs []hint) string {
	var parts []string
	for _, h := range hs {
		parts = append(parts, plain(h.String()))
	}
	return strings.Join(parts, " · ")
}

// selOf lays out passage lines of a block with text and marks.
func selOf(t *testing.T, text string, marks []halyard.Mark, lines ...PassageLine) *textSel {
	t.Helper()
	b := &halyard.Block{ID: "b", Type: baseline.TypeEntryV1, Props: halyard.Props{"text": text}}
	if marks != nil {
		js := "["
		for i, mk := range marks {
			if i > 0 {
				js += ","
			}
			js += fmt.Sprintf(`{"id":"m%d","start":%d,"end":%d,"label":"L"}`, i, mk.Start, mk.End)
		}
		b.Marks = markList(t, js+"]")
	}
	if lines == nil {
		lines = TextPassage(text, 0)
	}
	s := newTextSel(b, lines)
	if s == nil {
		t.Fatal("no passage")
	}
	s.layout(80)
	return s
}

// keys presses keys in the view of s.
func keys(m *model, ks ...string) {
	for _, k := range ks {
		var msg tea.KeyPressMsg
		switch {
		case k == "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case strings.HasPrefix(k, "shift+"):
			msg = tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift}
		default:
			r := []rune(k)[0]
			msg = tea.KeyPressMsg{Code: r, Text: k}
		}
		m.selectKey(msg)
	}
}

func modelWith(s *textSel) *model {
	s.layout(80)
	return &model{textSel: s}
}

func TestQuoteSelectionSendsThePassage(t *testing.T) {
	s := bodyServer(func(int) *halyard.Outcome { return stored() })
	h := newMulti(t, s, nil)
	h.until("Hello brave")
	h.key("v")
	if h.m.textSel == nil {
		t.Fatal("v did not open the view")
	}
	if !strings.Contains(h.m.status, "Description") {
		t.Fatalf("open not announced: %q", h.m.status)
	}
	h.key("enter")
	if !strings.Contains(h.m.status, T("Select a passage first: v, then move.")) || s.count() != 0 {
		t.Fatalf("enter without a passage: %q, %d submits", h.m.status, s.count())
	}
	h.key("w") // "brave"
	h.key("v")
	for range 5 { // over the space after it, which is trimmed
		h.press(tea.KeyRight, tea.ModShift)
	}
	if f := hintText(h.m.selectHints()); !strings.Contains(f, "5/1000") || !strings.Contains(f, "enter Comment on the passage") {
		t.Fatalf("hint %q", f)
	}
	h.key("enter")
	h.wait(func() bool { return s.count() == 1 })
	got := s.lastSubmit()
	want := map[string]any{"quote": "brave", "prefix": "Hello ", "suffix": " new world"}
	if got.Action != "quote" || got.Subject != "body" || fmt.Sprint(got.Values) != fmt.Sprint(want) {
		t.Fatalf("submit %s %s %v", got.Action, got.Subject, got.Values)
	}
	if h.m.textSel != nil {
		t.Fatal("the view stayed open")
	}
}

// The view replaces the body, and the terminal cursor sits on the
// selection cursor.
func TestQuoteViewDrawsAndPlacesTheCursor(t *testing.T) {
	h := newMulti(t, bodyServer(func(int) *halyard.Outcome { return stored() }), nil)
	h.until("Hello brave")
	h.key("v")
	h.key("w")
	screen := plain(h.m.render())
	if strings.Contains(screen, "Header") || !strings.Contains(screen, "Hello brave new world") {
		t.Fatalf("view:\n%s", screen)
	}
	c := h.m.View().Cursor
	if c == nil {
		t.Fatal("no cursor")
	}
	lines := strings.Split(screen, "\n")
	if c.Y >= len(lines) {
		t.Fatalf("cursor at %d,%d", c.X, c.Y)
	}
	row := []rune(lines[c.Y])
	if c.X >= len(row) || string(row[c.X:c.X+5]) != "brave" {
		t.Fatalf("cursor at %d,%d on %q", c.X, c.Y, lines[c.Y])
	}
	h.key("esc")
	if h.m.textSel != nil || h.m.View().Cursor != nil {
		t.Fatal("esc without a selection did not close the view")
	}
}

func TestQuoteEscDropsTheSelectionFirst(t *testing.T) {
	m := modelWith(selOf(t, "Hello brave new world", nil))
	keys(m, "v", "w", "o")
	if s := m.textSel; s.cur != 0 || s.anchor != 6 {
		t.Fatalf("o: cur %d anchor %d", s.cur, s.anchor)
	}
	keys(m, "esc")
	if m.textSel == nil || m.textSel.anchor >= 0 {
		t.Fatal("first esc should drop the selection and keep the view")
	}
	keys(m, "esc")
	if m.textSel != nil {
		t.Fatal("second esc kept the view")
	}
}

func TestQuoteMovement(t *testing.T) {
	text := "one two  three\nfour five\n\nsix"
	s := selOf(t, text, nil)
	m := modelWith(s)
	at := func(want string) {
		t.Helper()
		if got := s.cells[s.cur].s; got != want || s.cells[s.cur].off < 0 {
			t.Fatalf("cursor on %q, want %q", got, want)
		}
	}
	keys(m, "w")
	at("t")
	keys(m, "e")
	at("o") // end of "two"
	keys(m, "w")
	at("t") // "three"
	keys(m, "w")
	at("f") // "four": a line break is a gap
	keys(m, "b")
	at("t")
	keys(m, "$")
	at("e")
	keys(m, "0")
	at("o")
	keys(m, "}")
	at("f")
	keys(m, "}")
	at("s") // the blank line is not a passage line
	keys(m, "{")
	at("f")
	keys(m, "G")
	at("x")
	keys(m, "g", "x")
	at("x") // g then another key does nothing
	keys(m, "g", "g")
	at("o")
	keys(m, "j")
	at("f")
	keys(m, "l", "l", "k")
	at("e") // the column is kept
}

func TestQuoteLinesAndJoins(t *testing.T) {
	text := "one two\nthree\n\nfour"
	s := selOf(t, text, nil)
	m := modelWith(s)
	keys(m, "w", "V")
	v, _ := s.values()
	if v["quote"] != "one two" || v["prefix"] != "" || v["suffix"] != "\nthree\nfour" {
		t.Fatalf("V: %q", v)
	}
	keys(m, "j", "j")
	v, _ = s.values()
	if v["quote"] != "one two\nthree\nfour" || v["suffix"] != "" {
		t.Fatalf("V over lines: %q", v)
	}
	keys(m, "v") // to character mode, keeping the anchor
	v, _ = s.values()
	if v["quote"] != "two\nthree\nfour" { // the column clamps to the last character
		t.Fatalf("v after V: %q", v)
	}
}

// A wrap adds no break, and the space at a wrap stays.
func TestQuoteWrapAddsNoBreak(t *testing.T) {
	s := selOf(t, "alpha beta gamma", nil)
	s.layout(7)
	if len(s.rows) != 3 {
		t.Fatalf("%d rows", len(s.rows))
	}
	m := &model{textSel: s}
	keys(m, "v", "j", "j", "$")
	v, _ := s.values()
	if v["quote"] != "alpha beta gamma" {
		t.Fatalf("quote %q", v["quote"])
	}
}

// Leads and Extra runs are drawn but never sent or rested on.
func TestQuoteSkipsLeadAndExtra(t *testing.T) {
	src := "- see [docs](https://x.test) now"
	s := selOf(t, src, []halyard.Mark{{Start: 7, End: 11}},
		PassageLine{Lead: "• ", Hang: "  ", Runs: []PassageRun{
			{Text: "see ", Src: 2},
			{Text: "docs", Src: 7},
			{Text: " <https://x.test>", Src: -1, Extra: true},
			{Text: " now", Src: 28},
		}})
	m := modelWith(s)
	keys(m, "v", "G")
	v, n := s.values()
	if v["quote"] != "see docs now" || n != 12 {
		t.Fatalf("quote %q", v["quote"])
	}
	keys(m, "esc", "g", "g", "w", "l", "l", "l", "l")
	if c := s.cells[s.cur]; c.extra || c.s != " " {
		t.Fatalf("cursor on %+v", c)
	}
	marked := ""
	for _, c := range s.cells {
		if c.mark {
			marked += c.s
		}
	}
	if marked != "docs" {
		t.Fatalf("marked %q", marked)
	}
	out, _, _ := m.selectView(80, 10)
	if !strings.Contains(plain(out), "• see docs <https://x.test> now") {
		t.Fatalf("view:\n%s", plain(out))
	}
}

// Steps are grapheme clusters: emoji, flags and combining accents.
func TestQuoteClusters(t *testing.T) {
	text := "a👍🏽b🇳🇱éx"
	s := selOf(t, text, nil)
	m := modelWith(s)
	var got []string
	for range 6 {
		got = append(got, s.cells[s.cur].s)
		keys(m, "l")
	}
	want := []string{"a", "👍🏽", "b", "🇳🇱", "é", "x"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("steps %q", got)
	}
	keys(m, "g", "g", "l", "v")
	v, _ := s.values()
	if v["quote"] != "👍🏽" || v["prefix"] != "a" || v["suffix"] != "b🇳🇱éx" {
		t.Fatalf("values %q", v)
	}
}

// A wide character wraps whole when one cell is left, and the cursor
// column counts two cells for it.
func TestQuoteWideCharacters(t *testing.T) {
	s := selOf(t, "ab日本語", nil)
	s.layout(5)
	if len(s.rows) != 2 || s.rows[0].end != 3 {
		t.Fatalf("rows %+v", s.rows)
	}
	m := &model{textSel: s, width: 80}
	keys(m, "l", "l")
	if _, row, col := m.selectView(5, 10); row != 2 || col != 2 {
		t.Fatalf("cursor on 日 at %d,%d", row, col)
	}
	keys(m, "l", "l")
	if _, row, col := m.selectView(5, 10); row != 3 || col != 2 {
		t.Fatalf("cursor on 語 at %d,%d", row, col)
	}
}

// Prefix and suffix are whole clusters within 32 code points, and the
// quote is trimmed of JavaScript's \s.
func TestQuoteContextAndTrim(t *testing.T) {
	text := "e\u0301" + strings.Repeat("x", 30) + "\u00a0q\u2003" + strings.Repeat("y", 30) + "👍🏽"
	s := selOf(t, text, nil)
	s.anchor, s.cur = 31, 33
	v, n := s.values()
	if v["quote"] != "q" || n != 1 {
		t.Fatalf("quote %q", v["quote"])
	}
	if v["prefix"] != strings.Repeat("x", 30)+"\u00a0" {
		t.Fatalf("prefix %q", v["prefix"])
	}
	if v["suffix"] != "\u2003"+strings.Repeat("y", 30) {
		t.Fatalf("suffix %q", v["suffix"])
	}
	for _, r := range "\ufeff\u00a0\u2028\u3000\t" {
		if !isQuoteSpace(r) {
			t.Fatalf("%U is \\s", r)
		}
	}
	if isQuoteSpace(0x200b) || isQuoteSpace(0x85) {
		t.Fatal("not \\s")
	}
}

func TestQuoteValuesBounds(t *testing.T) {
	text := strings.Repeat("x", 40) + "  " + strings.Repeat("q", 1000) + " " + strings.Repeat("y", 40)
	s := selOf(t, text, nil)
	s.anchor, s.cur = 40, 40+2+1000
	v, n := s.values()
	if v == nil || n != 1000 {
		t.Fatalf("1000 code points refused: %d", n)
	}
	if p := action.QuoteProblem(v); p != "" {
		t.Fatalf("values break the bounds at %s", p)
	}
	if v["prefix"] != strings.Repeat("x", 30)+"  " || v["suffix"] != " "+strings.Repeat("y", 31) {
		t.Fatalf("context %q %q", v["prefix"], v["suffix"])
	}
	s.cur++
	if v, n := s.values(); v != nil || n != 1002 {
		t.Fatalf("over the bound: %v %d", v != nil, n)
	}
	s.anchor, s.cur = 40, 41
	if v, _ := s.values(); v != nil {
		t.Fatal("white space sent as a passage")
	}
}

func TestQuoteRefusesOverTheBound(t *testing.T) {
	s := bodyServer(func(int) *halyard.Outcome { return stored() })
	h := newMulti(t, s, nil)
	h.until("Hello brave")
	h.key("v")
	h.key("v")
	h.key("G")
	sel := h.m.textSel
	*sel = *selOf(t, strings.Repeat("q ", maxText/2), nil)
	sel.pv = h.m.top()
	sel.anchor, sel.cur = 0, len(sel.cells)-2
	start := time.Now()
	out, _, _ := h.m.selectView(80, 40)
	if d := time.Since(start); d > 200*time.Millisecond || strings.Count(out, "\n") != 39 {
		t.Fatalf("worst case: %v, %d lines", d, strings.Count(out, "\n")+1)
	}
	if f := hintText(h.m.selectHints()); !strings.Contains(f, fmt.Sprintf("%d/1000", maxText-1)) || strings.Contains(f, "enter") {
		t.Fatalf("hint %q", f)
	}
	h.key("enter")
	if s.count() != 0 || h.m.textSel == nil || !strings.Contains(h.m.status, "1 to 1000") {
		t.Fatalf("over the bound: %d submits, status %q", s.count(), h.m.status)
	}
}

// 16 KiB of text under 256 marks builds and draws fast.
func TestQuoteManyMarks(t *testing.T) {
	text := strings.Repeat("abcd ", 16<<10/5)
	var marks []halyard.Mark
	for i := range 256 {
		marks = append(marks, halyard.Mark{Start: i, End: len(text) - i})
	}
	start := time.Now()
	s := selOf(t, text, marks)
	m := modelWith(s)
	for range 50 {
		keys(m, "w")
		m.selectView(80, 40)
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("took %v", d)
	}
	if !s.cells[0].mark || !s.cells[300].mark {
		t.Fatal("marks not drawn")
	}
}

// A live change of the text closes the view.
func TestQuoteViewClosesWhenTheTextChanges(t *testing.T) {
	s := bodyServer(func(int) *halyard.Outcome { return stored() })
	h := newMulti(t, s, nil)
	h.until("Hello brave")
	h.key("v")
	pv := h.m.textSel.pv
	h.m.keepSelect(pv)
	if h.m.textSel == nil {
		t.Fatal("an unchanged text closed the view")
	}
	pv.blockByID["body"].Props["text"] = "Goodbye"
	h.m.keepSelect(pv)
	if h.m.textSel != nil {
		t.Fatal("a changed text kept the view")
	}
}

// Tab closes the view and moves focus; a key the view does not use is
// ignored and space never marks for bulk.
func TestQuoteViewKeys(t *testing.T) {
	h := newMulti(t, bodyServer(func(int) *halyard.Outcome { return stored() }), nil)
	h.until("Hello brave")
	if f := hintText(h.m.keyHints()); !strings.Contains(f, "v Comment on the passage") {
		t.Fatalf("no v hint on the row: %s", f)
	}
	h.key("v")
	h.key("space")
	if len(h.m.top().marked) != 0 || h.m.textSel == nil {
		t.Fatal("space changed the bulk selection")
	}
	h.key("b") // the edit action's key: a movement here
	if h.m.textSel == nil {
		t.Fatal("b left the view")
	}
	h.key("tab")
	if h.m.textSel != nil {
		t.Fatal("tab kept the view")
	}
}

// A renderer whose passage panics offers no view.
func TestQuotePassagePanics(t *testing.T) {
	r := NewRenderers()
	Block(r, baseline.TypeEntryV1, baseline.DecodeEntryV1, viewEntry, WithPassage(func(Item[baseline.EntryV1]) []PassageLine { panic("x") }))
	b := &halyard.Block{ID: "b", Type: baseline.TypeEntryV1, Props: halyard.Props{"text": "t"}}
	if _, ok := r.passage(b); ok {
		t.Fatal("a panic gave a passage")
	}
	Block(r, baseline.TypeEntryV1, baseline.DecodeEntryV1, viewEntry)
	if _, ok := r.passage(b); ok {
		t.Fatal("registering without a passage kept the old one")
	}
}

// Bad offsets from a renderer draw no marks; they never change what is
// sent.
func TestQuoteBadSrc(t *testing.T) {
	s := selOf(t, "abc", []halyard.Mark{{Start: 0, End: 3}},
		PassageLine{Runs: []PassageRun{{Text: "abc", Src: 2}}})
	for _, c := range s.cells {
		if c.mark || c.src >= 0 {
			t.Fatalf("cell %+v", c)
		}
	}
}

// On a lens page, v takes the lens's selected block before the lens sees
// the key.
func TestQuoteOnALensPage(t *testing.T) {
	var views []*testLens
	r := hostRenderers(&views, func(l *testLens) map[string]func() tea.Cmd {
		return map[string]func() tea.Cmd{"v": func() tea.Cmd { t.Error("the lens got v"); return nil }}
	}, nil)
	s := bodyServer(func(int) *halyard.Outcome { return stored() })
	s.pages["/t"].Lens = "t.strip@1"
	h := newMulti(t, s, r)
	h.until("LENS")
	h.key("v")
	if h.m.textSel != nil {
		t.Fatal("the header block has no quote action")
	}
	h.key("right")
	h.key("v")
	if h.m.textSel == nil || h.m.textSel.id != "body" {
		t.Fatal("v did not open the view on the lens's block")
	}
}

// Server text in runs, leads, hangs and the block name reaches the screen
// cleaned: no escapes, C1 controls, line separators or bidi overrides.
func TestQuoteViewCleansServerText(t *testing.T) {
	evil := "x\x1b[31m\u0085 ‮\x07y"
	b := &halyard.Block{ID: "b", Type: baseline.TypeEntryV1, Label: "T" + evil, Props: halyard.Props{"text": "abc"}}
	s := newTextSel(b, []PassageLine{{Lead: "• " + evil, Hang: evil, Runs: []PassageRun{
		{Text: "abc " + evil, Src: 0}, {Text: evil, Src: -1, Extra: true}, {Text: strings.Repeat("w ", 60) + evil, Src: -1}}}})
	m := modelWith(s)
	out, _, _ := m.selectView(30, 20)
	stripped := plain(out)
	for _, bad := range []string{"\x1b", "\u0085", " ", "‮", "\x07"} {
		if strings.Contains(stripped, bad) {
			t.Fatalf("%q drawn:\n%q", bad, stripped)
		}
	}
	if strings.Count(out, "\n") != strings.Count(stripped, "\n") {
		t.Fatal("a line separator split a row")
	}
	keys(m, "v", "G")
	if v, _ := s.values(); strings.ContainsAny(v["quote"].(string), "\x1b\u0085 ‮\x07") {
		t.Fatalf("quote %q", v["quote"])
	}
}

// A passage draws as the block view does: run styles and blank lines
// between paragraphs, neither of which is selected or sent.
func TestQuoteViewKeepsTheLook(t *testing.T) {
	bold := lipgloss.NewStyle().Bold(true)
	s := selOf(t, "# Title\n\nBody text", nil,
		PassageLine{Runs: []PassageRun{{Text: "Title", Src: 2, Style: bold}}},
		PassageLine{Gap: true, Runs: []PassageRun{{Text: "Body text", Src: 9}}})
	m := modelWith(s)
	out, _, _ := m.selectView(80, 10)
	lines := strings.Split(plain(out), "\n")
	if len(lines) < 5 || lines[2] != "Title" || lines[3] != "" || lines[4] != "Body text" {
		t.Fatalf("view:\n%q", lines)
	}
	if !strings.Contains(out, bold.Render("itle")) {
		t.Fatalf("the heading lost its style:\n%q", out)
	}
	keys(m, "V", "j")
	v, _ := s.values()
	if v["quote"] != "Title\nBody text" {
		t.Fatalf("quote %q", v["quote"])
	}
	// j from the heading lands on the body, not on the blank row.
	keys(m, "esc", "g", "g", "j")
	if c := s.cells[s.cur]; c.line != 1 {
		t.Fatalf("cursor on line %d", c.line)
	}
}
