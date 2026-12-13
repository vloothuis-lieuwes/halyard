package tui

import (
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

// asChoiceList makes the text field fd a list of its choices. A value that
// is not a choice reads as none.
func (fd *field) asChoiceList() {
	fd.in.Type = "choice"
	fd.choice = choiceIndex(fd.in.Choices, strings.TrimSpace(fd.in.Value))
	fd.initChoice = fd.choice
	fd.cur = max(0, fd.choice)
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
	const lead = 6 // "› ( ) "
	for i := max(0, fd.cur-most); i < len(fd.in.Choices) && i <= fd.cur+most; i++ {
		c := fd.in.Choices[i]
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
		if i == fd.choice {
			box, st = "(•) ", st.Bold(true)
		}
		cursor := "  "
		if at {
			cursor, first = Styles.Marker.Render("› "), len(lines)
		}
		rows := strings.Split(lipgloss.Wrap(text, max(10, width-lead), " "), "\n")
		for j, l := range rows {
			if j > 0 {
				cursor, box = "  ", "    "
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
		if at := fd.cur + d; at >= 0 && at < len(fd.in.Choices) {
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
			fd.cur = len(fd.in.Choices) - 1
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
// change failed.
func (m *model) takeChoice(pv *pageView, fid string, fd *field) tea.Cmd {
	if fd.in.Readonly || fd.cur >= len(fd.in.Choices) {
		return nil
	}
	again := fd.choice == fd.cur
	fd.choice, fd.err = fd.cur, ""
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
