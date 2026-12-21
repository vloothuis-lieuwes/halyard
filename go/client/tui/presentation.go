package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

// InputState is a draft presentation hint. It cannot grant access or change a value.
type InputState struct{ Hidden, Required bool }

// FormatField describes one control in an optional structured longtext editor.
type FormatField struct {
	Label string
	Props baseline.InputV1
}

// FormatEditor returns nil for a value that needs the ordinary text editor.
type FormatEditor struct {
	Fields []FormatField
	Encode func(map[string]any) (string, error)
}

// present updates hints in place. Keep hidden drafts for a later reveal.
// The server still decides which values to accept.
func (pv *pageView) present(fid string) {
	if pv.rs == nil || pv.res == nil {
		return
	}
	actions := pv.res.FormActions(fid)
	for _, a := range actions {
		delete(pv.hiddenActions, a.ID)
	}
	if pv.isAutosave(fid) || slices.ContainsFunc(actions, func(a *halyard.Action) bool { return a.Kind != halyard.KindSubmit }) {
		return
	}
	pv.presentActions(fid, actions)
	if pv.rs.FormPresentation == nil {
		return
	}
	for _, a := range actions {
		if len(a.Props) == 0 {
			continue
		}
		fields := pv.formFields(fid)
		values := map[string]any{}
		for _, fd := range fields {
			v, problem := fd.value(true)
			if problem != "" && fd.in.Type == "number" {
				v = fd.text.Value()
			}
			values[fd.in.Name] = v
		}
		state := pv.rs.FormPresentation(a.Props, values)
		if state == nil {
			continue
		}
		for _, fd := range fields {
			hint := state[fd.in.Name]
			fd.hidden = hint.Hidden && !fd.in.Required && fd.err == ""
			fd.dynamicRequired = hint.Required && !fd.hidden && !fd.in.Readonly
		}
		return
	}
}

// presentActions hides the form actions the first action carrying a hint
// names for the current draft. A failing rule hides nothing.
func (pv *pageView) presentActions(fid string, actions []*halyard.Action) {
	if pv.rs.FormActionPresentation == nil {
		return
	}
	for _, a := range actions {
		if len(a.Props) == 0 {
			continue
		}
		values := map[string]any{}
		for _, fd := range pv.formFields(fid) {
			v, problem := fd.value(true)
			if problem != "" && fd.in.Type == "number" {
				v = fd.text.Value()
			}
			values[fd.in.Name] = v
		}
		hidden := pv.rs.FormActionPresentation(a.Props, values)
		if hidden == nil {
			continue
		}
		if pv.hiddenActions == nil {
			pv.hiddenActions = map[string]bool{}
		}
		for _, b := range actions {
			if hidden[b.ID] {
				pv.hiddenActions[b.ID] = true
			}
		}
		return
	}
}

// actionHidden reports whether a local rule hides form action a. A form
// that shows a problem shows all its actions, so the user can resend.
func (pv *pageView) actionHidden(a *halyard.Action) bool {
	if a == nil || !pv.hiddenActions[a.ID] {
		return false
	}
	for _, fd := range pv.formFields(action.FormOf(a)) {
		if fd.err != "" {
			return false
		}
	}
	return true
}

func (f *form) refreshPresentation() {
	pv := f.page
	if pv == nil || pv.rs == nil || (pv.rs.FormPresentation == nil && pv.rs.FormActionPresentation == nil) || len(f.fields) == 0 || f.autosave() {
		return
	}
	focused := f.fields[f.focus]
	pv.present(f.fid)
	visible := pv.visibleFields(f.fid)
	if len(visible) > 0 {
		f.fields = visible
		f.focus = max(0, slices.Index(visible, focused))
	}
	for i, r := range pv.rows {
		if r.block != nil && pv.inputForm[r.block.ID] == f.fid {
			pv.stops[i] = pv.isStop(r)
		}
	}
	pv.drawn = map[drawKey][]string{}
}

func (pv *pageView) visibleFields(fid string) []*field {
	return slices.DeleteFunc(pv.formFields(fid), func(fd *field) bool { return fd.hidden })
}

func (f *form) editFormat(m *model, fd *field) tea.Cmd {
	raw := fd.area.Value()
	if raw == fd.shown {
		raw = fd.raw
	}
	editor := m.r.LongtextEditor(fd.in.Format, raw)
	if editor == nil || len(editor.Fields) == 0 {
		return nil
	}
	var fields []input
	for _, part := range editor.Fields {
		fields = append(fields, inputOf(part.Label, part.Props))
	}
	f.child = newForm(fd.in.Label, fields, m.width, func(_ *model, values map[string]any) tea.Cmd {
		text, err := editor.Encode(values)
		if err != nil {
			f.child.fields[f.child.focus].err = Clean(err.Error())
			f.childInvalid = true
			return nil
		}
		fd.area.SetValue(text)
		return nil
	})
	f.child.query = true
	return f.child.focusCmd()
}
