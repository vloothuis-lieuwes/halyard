package tui

import (
	"errors"
	"reflect"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

// syncFields builds the fields of the page's input blocks (spec 6.5) from
// the page as sent. A field the user changed is kept across frames, as is
// every field while a box of this page is open, so what the user typed is
// never overwritten. An input block outside a form that offers actions is
// read-only.
func (m *model) syncFields(pv *pageView) {
	old := pv.fields
	keepAll := m.form != nil && m.form.page == pv
	pv.fields, pv.inputForm, pv.hasInputs = map[string]*field{}, map[string]string{}, false
	for i := range pv.snap.Page.Markup {
		id := pv.snap.Page.Markup[i].ID
		if inputs, ok := pv.raw.Form(id); ok {
			for _, fi := range inputs {
				pv.inputForm[fi.Block.ID] = id
			}
		}
	}
	for i := range pv.snap.Page.Blocks {
		b := &pv.snap.Page.Blocks[i]
		if b.Type != baseline.TypeInputV1 {
			continue
		}
		pv.hasInputs = true
		in, ok := pv.blockInput(b)
		if !ok {
			continue
		}
		fd := old[b.ID]
		// An input that becomes readonly loses its draft (spec 6.5.4), also
		// when its form lost its autosave action with the same change.
		locked := fd != nil && in.Readonly && !fd.in.Readonly
		if locked || fd != nil && pv.isAutosave(pv.inputForm[b.ID]) {
			// An input of an autosave form follows the page in place, so an
			// open box keeps its fields, unless it holds a draft.
			if locked || !fd.dirty() && !fd.same(in) {
				fd.edited, fd.unsent, fd.read = false, false, nil
				fd.rebase(in, m.width, m.r)
			}
			if locked {
				fd.err, fd.save = "", saveNone
			}
			pv.fields[b.ID] = fd
			continue
		}
		if fd != nil && (keepAll || fd.dirty() || fd.same(in)) {
			pv.fields[b.ID] = fd
			continue
		}
		pv.fields[b.ID] = newField(in, m.width).setApp(m.r)
	}
	for _, fd := range pv.fields {
		fd.hidden = false
		fd.dynamicRequired = false
	}
	if m.r != nil && m.r.LongtextEditor != nil {
		for _, fd := range pv.fields {
			fd.structured = fd.in.Type == "longtext" && !fd.in.Readonly && m.r.LongtextEditor(fd.in.Format, fd.in.Value) != nil
		}
	}
	// An update may keep an action's id but take it out of its form.
	pv.hiddenActions = nil
	for _, mk := range pv.snap.Page.Markup {
		if mk.Kind == baseline.TypeFormV1 {
			pv.present(mk.ID)
		}
	}
}

// blockInput returns the input of input block b as the page has it. An
// input block outside a form that offers actions is read-only.
func (pv *pageView) blockInput(b *halyard.Block) (input, bool) {
	props, _, ok := baseline.DecodeInputV1(b.Props)
	if !ok {
		return input{}, false
	}
	label := b.Label
	if label == "" {
		// An input without a label is named by the neutral word, never its id (spec 3).
		label = T("Field")
	}
	in := inputOf(label, props)
	in.Headed = pv.formSays(pv.inputForm[b.ID], b.Label)
	if in.Type == "choice" && pv.rs != nil {
		in.Tags = pv.rs.choiceTags(b, in.Choices)
	}
	if pv.rs != nil {
		in.Marks = pv.rs.choiceMarks(b, in.Type)
	}
	if pv.inputForm[b.ID] == "" && in.Type != "file" {
		in.Readonly = true
	}
	return in, true
}

// formSays reports whether the label of form fid equals label (trimmed,
// exact text). An input with that label does not draw it: the form's
// heading already shows it (spec 6.5).
func (pv *pageView) formSays(fid, label string) bool {
	label = strings.TrimSpace(label)
	if fid == "" || label == "" {
		return false
	}
	i := slices.IndexFunc(pv.snap.Page.Markup, func(mk halyard.Markup) bool { return mk.ID == fid })
	return i >= 0 && strings.TrimSpace(pv.snap.Page.Markup[i].Label) == label
}

// pageInput returns the input of fd as the page now has it.
func (pv *pageView) pageInput(fd *field) (input, bool) {
	for id, f := range pv.fields {
		if f != fd || pv.snap.Page == nil {
			continue
		}
		for i := range pv.snap.Page.Blocks {
			if b := &pv.snap.Page.Blocks[i]; b.ID == id {
				return pv.blockInput(b)
			}
		}
	}
	return input{}, false
}

// resetForm drops what the user typed in the inputs of form, after the
// form was submitted (spec 6.5).
func (m *model) resetForm(pv *pageView, form string) {
	for id, f := range pv.inputForm {
		if f == form {
			delete(pv.fields, id)
		}
	}
	if pv.raw != nil {
		m.syncFields(pv)
	}
	pv.drawn = map[drawKey][]string{}
}

// formFields returns the fields of form's inputs, in block order.
func (pv *pageView) formFields(form string) []*field {
	inputs, _ := pv.raw.Form(form)
	var out []*field
	for _, fi := range inputs {
		if fd := pv.fields[fi.Block.ID]; fd != nil {
			out = append(out, fd)
		}
	}
	return out
}

// formActions returns the form actions drawn after form: those of its
// actions scoped to the form itself, in action order (spec 6.5). Others
// are drawn where their scope places them. An autosave action has no
// button (spec 6.5.4), so it is left out.
func (pv *pageView) formActions(form string) []*halyard.Action {
	var out []*halyard.Action
	auto := pv.res.AutosaveAction(form)
	for _, a := range pv.res.MarkupActions(form) {
		if a != auto && action.FormOf(a) == form {
			out = append(out, a)
		}
	}
	return out
}

// enterAction is the action Enter in a one-line input runs: the form's
// sole action of weight main, else its sole action, wherever it is drawn
// (spec 6.5).
func (pv *pageView) enterAction(form string) *halyard.Action {
	if a := pv.res.EnterAction(form); !pv.actionHidden(a) {
		return a
	}
	return nil
}

// editInput opens a box over the form of input block id, at that input.
func (m *model) editInput(pv *pageView, id string) tea.Cmd {
	form := pv.inputForm[id]
	if form == "" {
		m.setInfo(T("This input is read-only."))
		return nil
	}
	fields := pv.visibleFields(form)
	at := 0
	for i, fd := range fields {
		if fd == pv.fields[id] {
			at = i
		}
	}
	if f := m.pageForm(pv, form, at); f.editorField() != nil {
		if cmd := m.editDirect(f); cmd != nil {
			m.form = f
			return tea.Batch(f.focusCmd(), cmd)
		}
	}
	return m.editForm(pv, form, at)
}

// editForm opens a box over the inputs of form, focused on input at. The
// box shares the page's fields; Enter runs the form's enter action.
func (m *model) editForm(pv *pageView, fid string, at int) tea.Cmd {
	f := m.pageForm(pv, fid, at)
	if len(f.fields) == 0 {
		if a := pv.enterAction(fid); a != nil {
			return m.formAction(pv, a, fid)
		}
		return nil
	}
	return func() tea.Msg { return openFormMsg{f} }
}

// pageForm makes the box over the inputs of form fid, focused on input at.
func (m *model) pageForm(pv *pageView, fid string, at int) *form {
	title := ""
	if mk := pv.markupByID[fid]; mk != nil {
		title = mk.Name()
	}
	return &form{title: title, fields: pv.visibleFields(fid), focus: at, query: true, page: pv, fid: fid,
		submit: func(m *model, _ map[string]any) tea.Cmd {
			if a := pv.enterAction(fid); a != nil {
				return m.formAction(pv, a, fid)
			}
			return nil
		}}
}

// formAction runs form action a on form: it gathers the values of the
// form's inputs, then opens the query (spec 6.5.1) or sends the submit
// (spec 6.5). An input whose value breaks a hint opens the box there.
func (m *model) formAction(pv *pageView, a *halyard.Action, form string) tea.Cmd {
	if pv.actionHidden(a) {
		return nil
	}
	raw := rawAction(pv, a)
	fields := pv.visibleFields(form)
	typed := map[string]any{}
	for i, fd := range fields {
		v, err := fd.value(true)
		fd.err = err
		if err != "" {
			pv.drawn = map[drawKey][]string{}
			return m.editForm(pv, form, i)
		}
		if v == nil {
			v = emptyQueryValue(fd.in.Type)
		}
		typed[fd.in.Name] = v
	}
	if raw.Kind == halyard.KindOpen {
		to, err := pv.raw.Query(raw, typed)
		switch {
		case errors.Is(err, action.ErrTooLong):
			m.setError(T("The input is too long."))
		case errors.Is(err, action.ErrRequired):
			m.setError(T("Fill in the required inputs."))
		case err != nil:
			m.setError(T("This search cannot be opened."))
		case raw.Region == "" && m.regionOf(pv) == nil && len(m.stack) > 0 && m.top() == pv && samePage(pv.sess.Path(), to):
			// A query on its own page replaces the screen in place (spec 6.5.1).
			m.open(to, true)
		default:
			// A query form has no opener: sending it again shows new results (spec 10.2.3).
			return m.goTo(pv, to, raw.Region, raw.Intent, nil)
		}
		return nil
	}
	return m.confirmFirst(a, a.Confirm, func(m *model) tea.Cmd {
		values, err := pv.raw.FormValues(form, typed)
		switch {
		case errors.Is(err, action.ErrRequired):
			m.setError(T("Fill in the required inputs."))
			return nil
		case err != nil:
			m.setError(T("This form cannot be sent."))
			return nil
		}
		send := func(m *model, values map[string]any) tea.Cmd {
			return m.submit(pv, a, session.Performance{Subject: form, Values: values})
		}
		// The upload set comes from what the user typed, never from a
		// value the server sent (spec 6.5.2).
		if fs := files(fields, typed); len(fs) > 0 {
			return m.uploadAll(nil, fields, fs, values, send)
		}
		return send(m, values)
	})
}

// needsInput follows a needs_input refusal (spec 7.2): it opens `to` as a
// task screen when the submit's screen is still current. ok is false when
// the outcome is an ordinary refusal.
func (m *model) needsInput(msg submittedMsg, rg *region) (cmd tea.Cmd, ok bool) {
	to, ok := action.NeedsInput(msg.out)
	if !ok {
		return nil, false
	}
	m.setInfo("")
	if rg == nil && msg.pv != m.top() {
		return nil, true
	}
	m.push(to, halyard.IntentTask)
	if top := m.top(); top != nil && top.sess.Path() == to {
		top.autoEdit = true
		if rg != nil {
			top.returnFocus = rg.entry.ID
		}
	}
	return nil, true
}

// labelText is what fd draws of its label, with a * when the input is
// required. Of a label that its form's heading already shows, only the *
// is left, and nothing when the input is read-only.
func (fd *field) labelText() string {
	label := Line(fd.in.Label)
	if fd.in.Headed {
		label = ""
	}
	if (fd.in.Required || fd.dynamicRequired) && !(fd.in.Headed && fd.in.Readonly) {
		label = strings.TrimPrefix(label+" *", " ")
	}
	return label
}

// drawField draws input fd in the page: its label, its value and its help.
func drawField(fd *field, selected bool) string {
	in := fd.in
	var value string
	switch in.Type {
	case "boolean":
		value = "[ ]"
		if fd.on {
			value = "[x]"
		}
	case "choice":
		if fd.choice >= 0 && fd.choice < len(in.Choices) {
			value = Line(in.Choices[fd.choice].Label)
		}
	case "multichoice":
		for i, c := range in.Choices {
			if fd.multi[i] {
				if value != "" {
					value += ", "
				}
				value += Line(c.Label)
			}
		}
	case "relation":
		value = fd.relLabel
	case "longtext":
		value = Line(clip(fd.area.Value(), 512))
	default:
		value = Line(clip(fd.text.Value(), 512))
	}
	if value == "" && in.Placeholder != "" && !in.Readonly && in.Type != "relation" && in.Type != "file" {
		value = Styles.Dim.Render(in.Placeholder)
	} else if value == "" {
		value = Styles.Dim.Render("—")
	}
	s := fd.labelText()
	if s != "" {
		s = Styles.Label.Render(s)
		if !in.Headed {
			s += ":"
		}
		s += " "
	}
	s += value + fd.saveText()
	if in.Readonly {
		s += Styles.Dim.Render(" (read-only)")
	}
	if in.Help != "" {
		s += "\n  " + Styles.Dim.Render(Line(clip(in.Help, 512)))
	}
	if fd.err != "" {
		s += "\n  " + Styles.Problem.Render(fd.err)
	}
	return s
}

// drawButton draws a form action after its form.
func drawButton(a *halyard.Action) string {
	label := "[ " + Line(clip(a.Label, 80)) + " ]"
	switch {
	case isDanger(a):
		return Styles.Problem.Render(label)
	case a.Weight == "main":
		return Styles.Selected.Bold(true).Render(label)
	}
	return label
}

// same reports whether fd shows input in, once its type is read.
func (fd *field) same(in input) bool {
	if appInputType(in) != fd.appType {
		return false
	}
	in.Type = knownType(in)
	if fd.choiceList() {
		in.Type = fd.in.Type
	}
	return reflect.DeepEqual(fd.in, in)
}
