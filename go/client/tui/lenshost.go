package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
)

// lensSubmit sends submit action a of pv's lens on subject with values
// (LensEnv.Submit). then runs once with the outcome, or with nil when the
// action cannot be sent, the user cancels its question or no outcome came.
func (m *model) lensSubmit(pv *pageView, a *halyard.Action, subject string, values map[string]any, then func(*halyard.Outcome) tea.Cmd) tea.Cmd {
	lens := pv.lens
	none := func(m *model) tea.Cmd { return m.lensThen(pv, lens, then, nil) }
	raw := rawAction(pv, a)
	if raw.Kind != halyard.KindSubmit || !pv.offers(raw, subject) || action.IsFormAction(raw) {
		m.setError(T("This action is not available here."))
		return none(m)
	}
	perf := session.Performance{Subject: subject, Values: values, Stack: m.stackOf(pv)}
	if raw.Scope.Level == halyard.LevelField {
		perf.Field = raw.Scope.Field
	}
	return m.confirmOr(a, a.Confirm, func(m *model) tea.Cmd {
		m.setInfo(a.Label + "…")
		return func() tea.Msg {
			out, err := pv.sess.Submit(m.ctx, raw, perf)
			return submittedMsg{pv: pv, action: raw, out: out, err: err, then: then, lens: lens}
		}
	}, none)
}

// offers reports whether the page offers action a on subject: a page
// action when subject is empty or the page's subject, else an action of
// the block, markup entry, mark or field.
func (pv *pageView) offers(a *halyard.Action, subject string) bool {
	if pv.res == nil {
		return false
	}
	var acts []*halyard.Action
	switch {
	case a.Scope.Level == halyard.LevelField:
		acts = pv.res.FieldActions(subject, a.Scope.Field)
	case subject == "" || pv.page != nil && subject == pv.page.Subject:
		acts = pv.res.PageActions()
	default:
		acts = slices.Concat(pv.controlOffers(pv.blockByID[subject], pv.res.BlockActions(subject)), pv.res.MarkupActions(subject), pv.res.MarkActions(subject))
	}
	for _, x := range acts {
		if x.ID == a.ID {
			return true
		}
	}
	return false
}

// lensThen runs a lens's then with out, when lens still draws pv.
func (m *model) lensThen(pv *pageView, lens LensView, then func(*halyard.Outcome) tea.Cmd, out *halyard.Outcome) tea.Cmd {
	if then == nil || lens == nil || pv.lens != lens {
		return nil
	}
	var cmd tea.Cmd
	m.guard(pv, func() { cmd = then(out) })
	return cmd
}

// prompt asks for one line of text (LensEnv.Prompt).
func (m *model) prompt(pv *pageView, label, value string, then func(string) tea.Cmd) tea.Cmd {
	lens := pv.lens
	in := input{Name: "value", Label: label, Type: "text", Value: value}
	f := newForm(label, []input{in}, m.width, func(m *model, values map[string]any) tea.Cmd {
		if lens == nil || pv.lens != lens {
			return nil
		}
		s, _ := values["value"].(string)
		var cmd tea.Cmd
		m.guard(pv, func() { cmd = then(s) })
		return cmd
	})
	f.query = true
	return func() tea.Msg { return openFormMsg{f} }
}

// lensEditForm opens the box over form, a form pv's lens claims
// (LensEnv.EditForm).
func (m *model) lensEditForm(pv *pageView, form string) tea.Cmd {
	if !pv.claimed[form] {
		m.setError(T("This form is not available here."))
		return nil
	}
	return m.editForm(pv, form, 0)
}
