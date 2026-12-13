package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

// ChoiceMark is what an app control draws with a choice, such as a verdict
// (spec 6.5): Glyph in GlyphStyle after its label, and the rest of its row
// in Style. The glyph stays where the terminal shows no colour, so it says
// what the styles say.
type ChoiceMark struct {
	Glyph             string
	Style, GlyphStyle lipgloss.Style
}

// choiceList reports whether fd is drawn as a list of its choices
// ([InputControl.Choices]).
func (fd *field) choiceList() bool {
	return fd.app != nil && fd.app.Choices && fd.in.Type == "choice"
}

// minBox is the least width of the box of a form.
const minBox = 50

// longChoice reports whether fd is a core choice whose labels do not fit
// on one line of the narrowest box.
func (fd *field) longChoice() bool {
	if fd.in.Type != "choice" || fd.choiceList() || len(fd.in.Tags) > 0 {
		return false
	}
	w := 0
	for _, c := range fd.in.Choices {
		w += lipgloss.Width(Line(clip(c.Label, maxText))) + 2
	}
	return w > minBox-4
}

// boxList reports whether the box of a form draws fd as a list of its
// choices, one per line.
func (fd *field) boxList() bool { return fd.choiceList() || fd.longChoice() }

// take takes the choice under the cursor of fd in the box. After a long
// core choice the next input gets the focus, so a set of them is answered
// with the arrows and enter only.
func (f *form) take(m *model, fd *field) tea.Cmd {
	cmd := m.takeChoice(f.page, f.fid, fd)
	if fd.longChoice() && fd.err == "" && f.focus < len(f.fields)-1 {
		f.focus++
		cmd = tea.Batch(cmd, f.focusCmd())
	}
	return cmd
}

// asChoiceList makes the text field fd a list of its choices. A value that
// is not a choice reads as none.
func (fd *field) asChoiceList() {
	fd.in.Type = "choice"
	if fd.ordered() {
		fd.order = parseOrder(fd.in.Value, fd.in.Choices)
		fd.initOrder = fd.order
		fd.cur = min(len(fd.order), max(0, len(fd.rows())-1))
		return
	}
	fd.choice = choiceIndex(fd.in.Choices, strings.TrimSpace(fd.in.Value))
	fd.initChoice = fd.choice
	fd.cur = max(0, fd.choice)
}

// ordered reports whether the choice list fd puts its choices in an order
// ([InputControl.Ordered]).
func (fd *field) ordered() bool { return fd.choiceList() && fd.app.Ordered }

// parseOrder reads an order: choice values joined by ",", spaces around
// each ignored. A value that is not a choice, or that comes again, is left
// out.
func parseOrder(value string, choices []choice) []int {
	at := map[string]int{}
	for i, c := range choices {
		if _, ok := at[c.Value]; !ok && c.Value != "" {
			at[c.Value] = i
		}
	}
	var out []int
	for v := range strings.SplitSeq(value, ",") {
		v = strings.TrimSpace(v)
		if i, ok := at[v]; ok {
			out = append(out, i)
			delete(at, v)
		}
	}
	return out
}

// orderValue is the value of an ordered list.
func (fd *field) orderValue() string {
	vs := make([]string, len(fd.order))
	for i, c := range fd.order {
		vs[i] = fd.in.Choices[c].Value
	}
	return strings.Join(vs, ",")
}

// rows are the indexes of the choices a choice list draws, from the top: in
// an ordered list the placed ones, then the others unless it is read-only.
func (fd *field) rows() []int {
	var out []int
	placed := map[string]bool{}
	if fd.ordered() {
		out = slices.Clone(fd.order)
		placed[""] = true // the empty value is no place in an order
		for _, i := range out {
			placed[fd.in.Choices[i].Value] = true
		}
		if fd.in.Readonly {
			return out
		}
	}
	for i, c := range fd.in.Choices {
		if !placed[c.Value] {
			out = append(out, i)
		}
	}
	return out
}

// place puts the choice under the cursor of an ordered list at the end, or
// takes a placed one back. The cursor goes to the next choice of the same
// kind where there is one, so the user can place one after another.
func (fd *field) place() {
	if fd.cur < len(fd.order) {
		fd.order = slices.Delete(slices.Clone(fd.order), fd.cur, fd.cur+1)
		fd.cur = min(fd.cur, max(0, len(fd.order)-1))
		return
	}
	rows := fd.rows()
	fd.order = append(slices.Clone(fd.order), rows[fd.cur])
	fd.cur = min(fd.cur+1, len(fd.rows())-1)
}

// takeLabel says what enter does on the choice under the cursor.
func (fd *field) takeLabel() string {
	switch {
	case !fd.ordered():
		return T("choose")
	case fd.cur < len(fd.order):
		return T("take back")
	}
	return T("place")
}

// choiceMarks returns the marks that the control of app input type typ
// gives the choices of input block b, by value, or nil. The control gets
// the decorations the client draws (spec 6.5, 20.3). A hook that panics
// marks nothing: a decoration never carries information (spec 20).
func (r *Renderers) choiceMarks(b *halyard.Block, typ string) (out map[string]ChoiceMark) {
	c := r.inputs[typ]
	if c.Marks == nil || len(b.Decor) == 0 {
		return nil
	}
	defer func() {
		if p := recover(); p != nil {
			out = nil
			r.log.Error("choice marks panicked", "type", Line(typ))
		}
	}()
	return c.Marks(page.DecorFor(r.cat, r.Caps(), manifest.KindBlock, b.Type, b.Decor))
}

// drawChoices draws the choices of fd, one per row, in lines at most width
// cells wide. focused marks the choice under the cursor. first and count
// are its lines. At most most choices on each side of the cursor are
// drawn.
func (fd *field) drawChoices(width, most int, focused bool) (lines []string, first, count int) {
	list, order := fd.rows(), fd.ordered()
	wide := len("( ) ")
	if order {
		wide = len(strconv.Itoa(len(list))) + len(". ")
		if len(list) == 0 {
			return []string{"  " + Styles.Dim.Render(T("Nothing placed yet."))}, 0, 0
		}
	}
	lead := 2 + wide // after "› "
	for i := max(0, fd.cur-most); i < len(list) && i <= fd.cur+most; i++ {
		c := fd.in.Choices[list[i]]
		at := focused && i == fd.cur
		text, glyph, st := Line(clip(c.Label, maxText)), "", lipgloss.NewStyle()
		mark, marked := fd.in.Marks[c.Value]
		switch {
		case marked:
			st, glyph = mark.Style, Line(mark.Glyph)
			if glyph != "" {
				text += " " + glyph
			}
		case at:
			st = Styles.Selected
		}
		box := "( ) "
		switch {
		case order && i < len(fd.order):
			box, st = fmt.Sprintf("%*d. ", wide-2, i+1), st.Bold(true)
		case order:
			box = fmt.Sprintf("%*s  ", wide-2, "·")
		case i == fd.choice:
			box, st = "(•) ", st.Bold(true)
		}
		cursor := "  "
		if at {
			cursor, first = Styles.Marker.Render("› "), len(lines)
		}
		rows := strings.Split(lipgloss.Wrap(text, max(10, width-lead), " "), "\n")
		for j, l := range rows {
			if j > 0 {
				cursor, box = "  ", strings.Repeat(" ", wide)
			}
			end := ""
			if rest, ok := strings.CutSuffix(l, glyph); ok && glyph != "" && j == len(rows)-1 {
				l, end = rest, mark.GlyphStyle.Render(glyph)
			}
			lines = append(lines, cursor+st.Render(box+l)+end)
		}
		if at {
			count = len(lines) - first
		}
	}
	return lines, first, count
}

// drawChoiceField draws a choice list in the page: its label, its choices
// and its help, in at most height lines around the cursor. Read-only, it
// draws the same lines without a cursor.
func drawChoiceField(fd *field, width, height int, selected bool) []string {
	var out []string
	if l := strings.TrimPrefix(fd.labelText()+fd.saveText(), " "); l != "" {
		out = wrapRow(l, width, height)
	}
	head := len(out)
	lines, first, count := fd.drawChoices(width, height, selected)
	out = append(out, lines...)
	if fd.in.Help != "" {
		out = append(out, wrapRow("  "+Styles.Dim.Render(Line(clip(fd.in.Help, 512))), width, height)...)
	}
	if fd.err != "" {
		out = append(out, wrapRow("  "+Styles.Problem.Render(fd.err), width, height)...)
	}
	if len(out) > height {
		top := min(max(0, head+first+count-height), len(out)-height)
		out = out[top : top+height]
	}
	return out
}

// selectedList returns the choice list under the cursor of a list page, or
// nil. A read-only one is no cursor stop.
func (pv *pageView) selectedList() *field {
	r, ok := pv.selected()
	if !ok || r.block == nil || pv.lens != nil {
		return nil
	}
	if fd := pv.fields[r.block.ID]; fd != nil && fd.choiceList() && !fd.in.Readonly {
		return fd
	}
	return nil
}

// moveStep moves the cursor of a list page by one: over the choices of a
// choice list first, then to the next stop (move). A list entered from
// above starts at its first choice, one entered from below at its last.
func (m *model) moveStep(pv *pageView, d int) {
	if fd := pv.selectedList(); fd != nil {
		if at := fd.cur + d; at >= 0 && at < len(fd.rows()) {
			fd.cur = at
			pv.redraw(pv.sel)
			return
		}
	}
	before := pv.sel
	m.move(pv, d)
	if fd := pv.selectedList(); fd != nil && pv.sel != before {
		fd.cur = 0
		if d < 0 {
			fd.cur = len(fd.rows()) - 1
		}
		pv.redraw(pv.sel)
	}
}

// redraw drops the drawn lines of row i.
func (pv *pageView) redraw(i int) {
	for k := range pv.drawn {
		if k.row == i {
			delete(pv.drawn, k)
		}
	}
}

// takeChoice takes the choice under the cursor of choice list fd of form fid.
// That is a pick, so an autosave form keeps the input at once (spec
// 6.5.4). Taking the chosen one again sends it again only when its last
// change failed. In an ordered list it places the choice or takes it back.
func (m *model) takeChoice(pv *pageView, fid string, fd *field) tea.Cmd {
	if fd.in.Readonly || fd.cur >= len(fd.rows()) {
		return nil
	}
	fd.err = ""
	again := false
	if fd.ordered() {
		fd.place()
	} else {
		again = fd.choice == fd.cur
		fd.choice = fd.cur
	}
	if pv == nil {
		return nil
	}
	pv.drawn = map[drawKey][]string{}
	if !pv.isAutosave(fid) || again && fd.save != saveFailed && !fd.unsent {
		return nil
	}
	pv.edited(fd)
	return m.keep(pv, fid, fd)
}

// dropChoice drops the draft of the choice list under the cursor, such as
// one whose change failed (spec 6.5.4). ok is false without one.
func (m *model) dropChoice(pv *pageView) (ok bool) {
	fd := pv.selectedList()
	if fd == nil {
		return false
	}
	fid := pv.inputForm[pv.rows[pv.sel].block.ID]
	if !pv.isAutosave(fid) || !pv.hasDraft(fid, fd) {
		return false
	}
	m.dropDraft(pv, fd)
	return true
}
