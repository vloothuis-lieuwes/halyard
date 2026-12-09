package outline

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

// Options select the extra detail of Annotated.
type Options struct {
	// Ranges adds a gutter with the block index and each markup range as
	// declared.
	Ranges bool
	// Props adds each item's props as compact JSON.
	Props bool
}

// maxProps is how many bytes of props JSON Annotated prints before it cuts.
const maxProps = 200

// Annotated renders the page as an annotated outline: the tree with ids,
// types, layout markup, marks, the actions that apply to each node, links,
// warnings and regions. It is for people; the format is not a contract.
//
// On an invalid page it still returns a flat listing, together with the
// *page.InvalidPage error.
func Annotated(p *halyard.Page, o Options) (string, error) {
	w := &writer{p: p, o: o, blockAt: map[string]int{}}
	for i := range p.Blocks {
		w.blockAt[p.Blocks[i].ID] = i
	}
	w.header()
	err := page.Validate(p)
	if err != nil {
		var inv *page.InvalidPage
		if errors.As(err, &inv) {
			w.line(0, "invalid page: "+esc(inv.Code)+" ("+esc(inv.ID)+")")
		} else {
			w.line(0, "invalid page: "+esc(err.Error()))
		}
		w.flat()
	} else {
		r, rerr := action.NewResolver(p)
		if rerr != nil {
			return "", rerr
		}
		w.r = r
		w.used = map[string]bool{}
		w.actions(1, r.PageActions(), nil)
		w.nodes(r.Root(), 0)
		w.unused()
	}
	w.links()
	w.facts()
	for _, x := range p.Warnings {
		w.line(0, "warning "+esc(x.Code)+": "+esc(x.Detail))
	}
	for _, rg := range p.Regions {
		s := "region " + esc(rg.ID) + "  (" + esc(rg.Type)
		if rg.Path != "" {
			s += " path=" + esc(rg.Path)
		}
		w.line(0, s+")")
		w.props(1, rg.Props)
	}
	return w.render(), err
}

// line is one output line. row is the block index for a block line, and -1
// otherwise. diamond names the empty markup the line stands for.
type line struct {
	text    string
	row     int
	diamond string
}

type writer struct {
	p       *halyard.Page
	o       Options
	r       *action.Resolver
	blockAt map[string]int
	used    map[string]bool
	lines   []line
}

func (w *writer) line(depth int, s string) {
	w.lines = append(w.lines, line{text: strings.Repeat("  ", depth) + s, row: -1})
}

func (w *writer) header() {
	p := w.p
	w.line(0, esc(p.Title))
	field := func(k, v string) {
		if v != "" {
			w.line(1, fmt.Sprintf("%-9s %s", k, esc(v)))
		}
	}
	field("path", p.Path)
	field("position", p.Position)
	field("subject", p.Subject)
	field("lens", p.Lens)
	w.props(1, p.Props)
}

func (w *writer) props(depth int, props halyard.Props) {
	if !w.o.Props || len(props) == 0 {
		return
	}
	w.line(depth, "props "+compact(map[string]any(props)))
}

// compact writes v as JSON without HTML escaping, cut at maxProps bytes on
// a rune boundary, then escaped for the terminal.
func compact(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "(" + esc(err.Error()) + ")"
	}
	s := strings.TrimSuffix(buf.String(), "\n")
	if len(s) > maxProps {
		cut := maxProps
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + "…"
	}
	return esc(s)
}

func attrs(id, typ string, match any, class string, decor []halyard.Decoration, extra ...string) string {
	parts := []string{esc(id), esc(typ)}
	if match != nil {
		if s, ok := match.(string); ok {
			parts = append(parts, "match="+esc(s))
		} else {
			parts = append(parts, "match="+compact(match))
		}
	}
	if class != "" {
		parts = append(parts, "class="+esc(class))
	}
	if len(decor) > 0 {
		names := make([]string, len(decor))
		for i, d := range decor {
			names[i] = esc(d.Name)
		}
		parts = append(parts, "decor="+strings.Join(names, ","))
	}
	parts = append(parts, extra...)
	return "(" + strings.Join(parts, " ") + ")"
}

func (w *writer) nodes(n *page.Node, depth int) {
	for _, c := range n.Children {
		if c.Block != nil {
			w.block(c.Block, depth)
			continue
		}
		m := c.Markup
		var extra []string
		if m.Empty() {
			extra = append(extra, "empty")
		}
		at := len(w.lines)
		if m.Layout() {
			w.line(depth, "~ "+attrs(m.ID, m.Kind, m.Match, "", m.Decor, extra...))
		} else {
			w.line(depth, "# "+esc(m.Label)+"  "+attrs(m.ID, m.Kind, m.Match, "", m.Decor, extra...))
		}
		if m.Empty() {
			w.lines[at].diamond = m.ID
		}
		w.props(depth+1, m.Props)
		w.actions(depth+1, w.r.MarkupActions(m.ID), nil)
		w.nodes(c, depth+1)
	}
}

func (w *writer) block(b *halyard.Block, depth int) {
	head := "- "
	if b.Label != "" {
		head += esc(b.Label) + "  "
	}
	text := head + attrs(b.ID, b.Type, b.Match, b.Class, b.Decor)
	w.lines = append(w.lines, line{text: strings.Repeat("  ", depth) + text, row: w.blockAt[b.ID]})
	w.content(b, depth+1)
	w.props(depth+1, b.Props)
	for _, m := range halyard.Marks(b) {
		s := "' " + esc(m.ID) + " " + strconv.Quote(m.Label) + fmt.Sprintf(" [%d,%d)", m.Start, m.End)
		if m.Class != "" {
			s += " class=" + esc(m.Class)
		}
		w.line(depth+1, s)
		w.actions(depth+2, w.r.MarkActions(m.ID), nil)
	}
	var drops []*halyard.Action
	var rest []*halyard.Action
	for _, a := range w.r.BlockActions(b.ID) {
		if a.Scope.Level == halyard.LevelGesture && a.Scope.Gesture == halyard.GestureDrop {
			drops = append(drops, a)
		} else {
			rest = append(rest, a)
		}
	}
	w.actions(depth+1, rest, nil)
	for _, a := range drops {
		w.actions(depth+1, []*halyard.Action{a}, w.r.DropTargets(a.ID, b.ID))
	}
	if cls, ok := w.p.Classes[b.Class]; ok && b.Class != "" {
		for _, f := range cls.Edit {
			for _, a := range w.r.FieldActions(b.ID, f) {
				w.actions(depth+1, []*halyard.Action{a}, nil)
			}
		}
	}
}

// content writes what the canonical outline shows of an entry or input.
func (w *writer) content(b *halyard.Block, depth int) {
	switch b.Type {
	case baseline.TypeInputV1:
		if in, _, ok := baseline.DecodeInputV1(b.Props); ok {
			if vs := action.InputPairs(in); len(vs) > 0 {
				for i := range vs {
					vs[i] = esc(vs[i])
				}
				w.line(depth, "= "+strings.Join(vs, ", "))
			}
		}
	case baseline.TypeEntryV1:
		if e, _, ok := baseline.DecodeEntryV1(b.Props); ok {
			for _, f := range e.Fields {
				if f.Value != "" {
					w.line(depth, esc(f.Label)+": "+esc(f.Value))
				}
			}
			if e.Text != "" {
				w.line(depth, "> "+esc(e.Text))
			}
		}
	}
}

// actions writes one line per action. drop, when not nil, lists the
// markup the block may be dropped on.
func (w *writer) actions(depth int, as []*halyard.Action, drop []string) {
	for _, a := range as {
		if w.used != nil {
			w.used[a.ID] = true
		}
		s := describe(a)
		if drop != nil {
			for i := range drop {
				drop[i] = esc(drop[i])
			}
			s += " -> " + strings.Join(drop, ",")
		}
		w.line(depth, s)
	}
}

func describe(a *halyard.Action) string {
	s := "! " + esc(a.ID) + " " + strconv.Quote(a.Label) + " " + esc(a.Kind)
	sc := a.Scope
	switch sc.Level {
	case halyard.LevelField:
		s += " field=" + esc(sc.Field)
	case halyard.LevelGesture:
		s += " gesture=" + esc(sc.Gesture)
	}
	for _, kv := range [][2]string{{"weight", a.Weight}, {"key", a.Key}, {"to", a.To}, {"region", a.Region}, {"until", a.Until}} {
		if kv[1] != "" {
			s += " " + kv[0] + "=" + esc(kv[1])
		}
	}
	if a.Many {
		s += " many"
	}
	if a.Confirm != "" {
		s += " confirm"
	}
	return s
}

func target(a *halyard.Action) string {
	t := a.Scope.Target
	if t == nil {
		return "any " + esc(a.Scope.Level)
	}
	if t.Selector == nil {
		return esc(a.Scope.Level) + " " + esc(t.ID)
	}
	keys := make([]string, 0, len(t.Selector))
	for k := range t.Selector {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for i, k := range keys {
		keys[i] = esc(k) + "=" + esc(t.Selector[k])
	}
	return esc(a.Scope.Level) + " {" + strings.Join(keys, ",") + "}"
}

// unused lists actions that apply to no node, with a reason.
func (w *writer) unused() {
	first := true
	for i := range w.p.Actions {
		a := &w.p.Actions[i]
		if w.used[a.ID] {
			continue
		}
		if first {
			w.line(0, "unused actions")
			first = false
		}
		w.line(1, describe(a)+"  on "+target(a)+": "+w.reason(a))
	}
}

func (w *writer) reason(a *halyard.Action) string {
	if halyard.IsVocabularyKind(a.Kind) {
		return "vocabulary kind, not resolved without its manifest"
	}
	switch a.Kind {
	case halyard.KindOpen, halyard.KindSubmit, halyard.KindDismiss:
	default:
		return "unknown kind"
	}
	if a.Kind == halyard.KindOpen && a.To == "" {
		return "open without to"
	}
	if t := a.Scope.Target; t != nil && t.Selector == nil {
		found := false
		for i := range w.p.Markup {
			if m := &w.p.Markup[i]; m.ID == t.ID {
				found = true
				if m.Layout() {
					return "targets layout markup"
				}
			}
		}
		if _, ok := w.blockAt[t.ID]; ok {
			found = true
		}
		if !found {
			return "target not on the page"
		}
	}
	return "no node takes it: class, field or placeholders"
}

// flat lists an invalid page: blocks in order, then markup, then actions
// by declared scope.
func (w *writer) flat() {
	for i := range w.p.Blocks {
		b := &w.p.Blocks[i]
		head := "- "
		if b.Label != "" {
			head += esc(b.Label) + "  "
		}
		w.lines = append(w.lines, line{text: head + attrs(b.ID, b.Type, b.Match, b.Class, b.Decor), row: i})
		w.props(1, b.Props)
	}
	for i := range w.p.Markup {
		m := &w.p.Markup[i]
		var extra []string
		if m.Parent != "" {
			extra = append(extra, "parent="+esc(m.Parent))
		}
		if m.Start != "" || m.End != "" {
			extra = append(extra, "range="+esc(m.Start)+".."+esc(m.End))
		}
		if m.At != "" {
			extra = append(extra, "at="+esc(m.At))
		}
		head := "~ "
		if !m.Layout() {
			head = "# " + esc(m.Label) + "  "
		}
		w.line(0, head+attrs(m.ID, m.Kind, m.Match, "", m.Decor, extra...))
	}
	for i := range w.p.Actions {
		a := &w.p.Actions[i]
		w.line(0, describe(a)+"  on "+target(a))
	}
}

func (w *writer) links() {
	for i := range w.p.Links {
		l := &w.p.Links[i]
		w.line(0, "link "+esc(l.Name())+": "+esc(l.From)+" -> "+esc(l.To)+"  "+attrs(l.ID, l.Kind, nil, "", nil))
	}
}

func (w *writer) facts() {
	facts, probs := page.Facts(w.p)
	for _, f := range facts {
		s := "fact " + esc(f.Label) + ": " + esc(f.Value)
		if f.Tone != "" && f.Tone != halyard.ToneNeutral {
			s += "  tone=" + esc(string(f.Tone))
		}
		if f.Action != "" {
			s += "  action=" + esc(f.Action)
		}
		w.line(0, s)
	}
	for _, pr := range probs {
		w.line(0, "fact problem "+esc(pr.Path)+": "+esc(pr.Code))
	}
}

// span is a placed markup range, by block index.
type span struct {
	id     string
	lo, hi int
	col    int
}

// render joins the lines, with the gutter when Options.Ranges is set.
func (w *writer) render() string {
	var sb strings.Builder
	if !w.o.Ranges {
		for _, l := range w.lines {
			sb.WriteString(l.text + "\n")
		}
		return sb.String()
	}
	spans, unplaced := w.spans()
	cols := 0
	for _, s := range spans {
		cols = max(cols, s.col+1)
	}
	digits := len(strconv.Itoa(max(len(w.p.Blocks)-1, 0)))
	// prev and next are the block rows around each line.
	next := make([]int, len(w.lines))
	n := -1
	for i := len(w.lines) - 1; i >= 0; i-- {
		next[i] = n
		if w.lines[i].row >= 0 {
			n = w.lines[i].row
		}
	}
	prev := -1
	for i, l := range w.lines {
		g := make([]rune, cols)
		for c := range g {
			g[c] = ' '
		}
		for _, s := range spans {
			var ch rune
			switch {
			case l.row >= 0 && s.lo == l.row && s.hi == l.row:
				ch = '─'
			case l.row >= 0 && s.lo == l.row:
				ch = '┌'
			case l.row >= 0 && s.hi == l.row:
				ch = '└'
			case l.row >= 0 && s.lo < l.row && l.row < s.hi:
				ch = '│'
			case l.row < 0 && next[i] >= 0 && s.lo <= prev && next[i] <= s.hi:
				ch = '│'
			}
			if ch != 0 {
				g[s.col] = ch
			}
		}
		if l.diamond != "" {
			for c := range g {
				if g[c] == ' ' {
					g[c] = '◆'
					break
				}
				if c == len(g)-1 {
					g = append(g, '◆')
				}
			}
			if len(g) == 0 {
				g = append(g, '◆')
			}
		}
		idx := strings.Repeat(" ", digits)
		if l.row >= 0 {
			idx = fmt.Sprintf("%*d", digits, l.row)
			prev = l.row
		}
		gs := string(g)
		for utf8.RuneCountInString(gs) < cols+1 {
			gs += " "
		}
		sb.WriteString(idx + " " + gs + " " + l.text + "\n")
	}
	for _, m := range unplaced {
		sb.WriteString("unplaced range " + esc(m.ID) + ": " + esc(m.Start) + ".." + esc(m.End) + "\n")
	}
	return sb.String()
}

// spans places every markup range whose ends are blocks in order, and
// assigns columns greedily so ranges that do not overlap share one. Outer
// ranges get the left columns.
func (w *writer) spans() ([]span, []*halyard.Markup) {
	var spans []span
	var unplaced []*halyard.Markup
	for i := range w.p.Markup {
		m := &w.p.Markup[i]
		if m.Start == "" && m.End == "" {
			continue
		}
		lo, ok1 := w.blockAt[m.Start]
		hi, ok2 := w.blockAt[m.End]
		if !ok1 || !ok2 || lo > hi {
			unplaced = append(unplaced, m)
			continue
		}
		spans = append(spans, span{id: m.ID, lo: lo, hi: hi})
	}
	sort.SliceStable(spans, func(i, j int) bool {
		if spans[i].lo != spans[j].lo {
			return spans[i].lo < spans[j].lo
		}
		return spans[i].hi > spans[j].hi
	})
	var ends []int // last row used per column
	for i := range spans {
		placed := false
		for c, e := range ends {
			if e < spans[i].lo {
				spans[i].col, ends[c], placed = c, spans[i].hi, true
				break
			}
		}
		if !placed {
			spans[i].col = len(ends)
			ends = append(ends, spans[i].hi)
		}
	}
	return spans, unplaced
}

// esc makes page text safe to print on a terminal: a backslash is doubled,
// and control characters, line and paragraph separators and bidi controls
// are written as \u{XXXX}.
func esc(s string) string {
	var sb strings.Builder
	for _, r := range s {
		switch {
		case r == '\\':
			sb.WriteString(`\\`)
		case r == utf8.RuneError:
			sb.WriteString(`\u{FFFD}`)
		case r < 0x20, r >= 0x7f && r <= 0x9f, r == 0x2028, r == 0x2029,
			r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x200e, r == 0x200f, r == 0x061c:
			fmt.Fprintf(&sb, `\u{%04X}`, r)
		default:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}
