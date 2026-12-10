package action

import (
	"slices"
	"strings"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

// Input types and formats (spec 6.5, 6.5.2).
const (
	InputBoolean     = "boolean"
	InputMultichoice = "multichoice"
	InputRelation    = "relation"
	InputFile        = "file"
	FormatMarkdown   = "markdown"
	// CommitChange is the Commit of an autosave action (spec 6.5.4).
	CommitChange = "change"
)

// AppInputType reports whether typ is an app input type (spec 6.5):
// `vocab.name`, where the vocabulary is not `halyard`. A client draws one
// with an app control, or else as text.
func AppInputType(typ string) bool {
	vocab, name, ok := strings.Cut(typ, ".")
	return ok && vocab != "halyard" && halyard.IsCoreWord(vocab) && halyard.IsCoreWord(name)
}

// FormInput is one input block of a form with its decoded props.
type FormInput struct {
	Block *halyard.Block
	In    baseline.InputV1
}

// IsForm reports whether m is form markup (spec 6.5).
func IsForm(m *halyard.Markup) bool { return m != nil && m.Kind == baseline.TypeFormV1 }

// InitialValue returns the initial value of an input from its props (spec
// 6.5.1): a list of strings for multichoice, a bool for boolean and a
// string otherwise.
func InitialValue(in baseline.InputV1) any {
	switch in.Input {
	case InputMultichoice:
		return append([]string{}, in.Values...)
	case InputBoolean:
		return in.Value == "true"
	case InputFile:
		// A file input never has an initial value (spec 6.5.2).
		return ""
	}
	return in.Value
}

// InputPairs returns the query values of the input's initial value (spec
// 6.5.1). The outline prints them (spec 13).
func InputPairs(in baseline.InputV1) []string {
	vs, _ := QueryValues(in.Input, InitialValue(in))
	return vs
}

// FormInputs returns the input blocks in the subtree of markup id, in block
// order (spec 6.5). It returns nil when id is not markup on the page.
func (r *Resolver) FormInputs(id string) []*halyard.Block {
	n := r.nodes[id]
	if n == nil {
		return nil
	}
	var out []*halyard.Block
	var walk func(n *page.Node)
	walk = func(n *page.Node) {
		for _, c := range n.Children {
			if c.Block != nil {
				if c.Block.Type == baseline.TypeInputV1 {
					out = append(out, c.Block)
				}
				continue
			}
			walk(c)
		}
	}
	walk(n)
	return out
}

// Form returns the inputs of form id with their props. ok is false when
// the form offers no form action (spec 6.5): id is not form markup, it has
// no label, it holds or lies in another form, an input name is empty or
// used twice, or an input's props do not decode.
func (r *Resolver) Form(id string) (inputs []FormInput, ok bool) {
	m := r.markup[id]
	if !IsForm(m) || m.Layout() {
		return nil, false
	}
	for p := r.parent[id]; p != ""; p = r.parent[p] {
		if IsForm(r.markup[p]) {
			return nil, false
		}
	}
	if r.holdsForm(r.nodes[id]) {
		return nil, false
	}
	seen := map[string]bool{}
	for _, b := range r.FormInputs(id) {
		in, _, ok := baseline.DecodeInputV1(b.Props)
		if !ok || in.Name == "" || seen[in.Name] {
			return nil, false
		}
		seen[in.Name] = true
		inputs = append(inputs, FormInput{Block: b, In: in})
	}
	return inputs, true
}

// holdsForm reports whether markup below n is form markup.
func (r *Resolver) holdsForm(n *page.Node) bool {
	if n == nil {
		return false
	}
	for _, c := range n.Children {
		if c.Block == nil && (IsForm(c.Markup) || r.holdsForm(c)) {
			return true
		}
	}
	return false
}

// FormOf returns the form a names when a is a form action (spec 6.5): an
// action of kind submit or open with a non-empty Form. It returns "" for
// any other action.
func FormOf(a *halyard.Action) string {
	if a == nil || a.Kind != halyard.KindSubmit && a.Kind != halyard.KindOpen {
		return ""
	}
	return a.Form
}

// IsFormAction reports whether a is a form action (spec 6.5). It does not
// say whether it is offered.
func IsFormAction(a *halyard.Action) bool { return FormOf(a) != "" }

// IsQueryForm reports whether a is an open form action (spec 6.5.1).
func IsQueryForm(a *halyard.Action) bool { return a.Kind == halyard.KindOpen && IsFormAction(a) }

// FormActions returns the form's actions (spec 6.5): the offered form
// actions that name form, in action order, wherever their scope draws
// them. An action scoped at level markup counts when it applies to at
// least one markup entry.
func (r *Resolver) FormActions(form string) []*halyard.Action {
	if form == "" {
		return nil
	}
	var out []*halyard.Action
	for i := range r.p.Actions {
		a := &r.p.Actions[i]
		if FormOf(a) != form || !r.usable(a, form, "") {
			continue
		}
		switch a.Scope.Level {
		case halyard.LevelPage:
			out = append(out, a)
		case halyard.LevelMarkup:
			for _, m := range r.p.Markup {
				if !m.Layout() && r.matchMarkup(a.Scope.Target, &m) {
					out = append(out, a)
					break
				}
			}
		}
	}
	return out
}

// EnterAction returns the action Enter in a one-line input of form runs
// (spec 6.5): the form's one action of weight main, else its only action.
// It returns nil when there is no such action, or when the form has an
// autosave action, where Enter keeps the input (spec 6.5.4).
func (r *Resolver) EnterAction(form string) *halyard.Action {
	if r.AutosaveAction(form) != nil {
		return nil
	}
	acts := r.FormActions(form)
	var main []*halyard.Action
	for _, a := range acts {
		if a.Weight == "main" {
			main = append(main, a)
		}
	}
	switch {
	case len(main) == 1:
		return main[0]
	case len(acts) == 1:
		return acts[0]
	}
	return nil
}

func hasFile(inputs []FormInput) bool {
	for _, in := range inputs {
		if in.In.Input == InputFile {
			return true
		}
	}
	return false
}

// formValue returns the value of in for typed, the values the user
// entered by name: a readonly input or an absent name takes the initial
// value. pairs are its query values; ok is false for a wrong shape.
func formValue(in baseline.InputV1, typed map[string]any) (v any, pairs []string, ok bool) {
	v, given := typed[in.Name]
	// A file input is never readonly: it sends only what the user picked
	// (spec 6.5.2).
	if in.Readonly && in.Input != InputFile || !given {
		v = InitialValue(in)
	}
	pairs, ok = QueryValues(in.Input, v)
	return v, pairs, ok
}

// FormValues returns the values a submit form action on form sends (spec
// 6.5), keyed by input name: a bool for boolean, a list of strings for
// multichoice and a string otherwise. typed holds what the user entered by
// input name; a name absent from typed, and every readonly input, takes the
// initial value. It returns ErrNotOffered when the form offers no form
// action or a value has the wrong shape, and ErrRequired when a required
// input has no value.
func (r *Resolver) FormValues(form string, typed map[string]any) (map[string]any, error) {
	inputs, ok := r.Form(form)
	if !ok {
		return nil, ErrNotOffered
	}
	out := make(map[string]any, len(inputs))
	missing := false
	for _, fi := range inputs {
		_, pairs, ok := formValue(fi.In, typed)
		if !ok {
			return nil, ErrNotOffered
		}
		if fi.In.Required && len(pairs) == 0 {
			missing = true
		}
		out[fi.In.Name] = submitValue(fi.In.Input, pairs)
	}
	if missing {
		return nil, ErrRequired
	}
	return out, nil
}

// AutosaveAction returns the autosave action of form id (spec 6.5.4): its
// one offered submit form action with Commit "change". It returns nil when
// the form offers none or several, when that action has a Confirm, or when
// the form holds a file input.
func (r *Resolver) AutosaveAction(id string) *halyard.Action {
	inputs, ok := r.Form(id)
	if !ok || hasFile(inputs) {
		return nil
	}
	var auto []*halyard.Action
	for _, a := range r.FormActions(id) {
		if a.Kind == halyard.KindSubmit && a.Commit == CommitChange {
			auto = append(auto, a)
		}
	}
	if len(auto) != 1 || auto[0].Confirm != "" {
		return nil
	}
	return auto[0]
}

// ChangeSubmit returns what the change of autosave action a on form id
// sends when the user keeps value in input name (spec 6.5.4): values with
// that one input, and the form's token for its field when touches names
// it. effective is the value of the input's last pending change, or nil
// when none is pending; then its value on this page counts. It returns
// ErrNotOffered when a is not the form's autosave action, name is not a
// non-readonly input of the form, or a value has the wrong shape;
// ErrRequired when a required input has no value; and ErrUnchanged when
// value equals the effective value.
func (r *Resolver) ChangeSubmit(a *halyard.Action, id, name string, value, effective any) (values map[string]any, pre map[string]string, err error) {
	auto := r.AutosaveAction(id)
	if auto == nil || a == nil || auto.ID != a.ID {
		return nil, nil, ErrNotOffered
	}
	inputs, _ := r.Form(id)
	i := slices.IndexFunc(inputs, func(fi FormInput) bool { return fi.In.Name == name })
	if i < 0 || inputs[i].In.Readonly {
		return nil, nil, ErrNotOffered
	}
	in := inputs[i].In
	if effective == nil {
		effective = InitialValue(in)
	}
	pairs, ok := QueryValues(in.Input, value)
	was, ok2 := QueryValues(in.Input, effective)
	switch {
	case !ok || !ok2:
		return nil, nil, ErrNotOffered
	case in.Required && len(pairs) == 0:
		return nil, nil, ErrRequired
	case slices.Equal(pairs, was):
		return nil, nil, ErrUnchanged
	}
	return map[string]any{name: submitValue(in.Input, pairs)}, r.PreconditionsFor(auto, id, []string{name}), nil
}

// submitValue returns the value a submit sends for an input of type typ
// that gives pairs (spec 6.5).
func submitValue(typ string, pairs []string) any {
	switch typ {
	case InputBoolean:
		return len(pairs) > 0
	case InputMultichoice:
		return append([]string{}, pairs...)
	}
	if len(pairs) > 0 {
		return pairs[0]
	}
	return ""
}

// NeedsInput returns the path a refused outcome asks the client to open
// with intent task (spec 7.2): the outcome is refused with exactly one
// problem, of code needs_input, and its To follows the path rules. ok is
// false otherwise; the client then shows the refusal as usual.
func NeedsInput(o *halyard.Outcome) (to string, ok bool) {
	if o == nil || o.Outcome != halyard.Refused || len(o.Refused) != 1 || o.Refused[0].Code != halyard.CodeNeedsInput {
		return "", false
	}
	if o.To == "" || len(o.To) > halyard.MaxPath || !halyard.ValidPath(o.To) {
		return "", false
	}
	return o.To, true
}

// Created returns the stored outcome of a create page opened from a
// relation input (spec 6.5.2): it dismisses the create page and names the
// new item, so the input that opened it takes value, shown as label.
func Created(value, label string) *halyard.Outcome {
	return &halyard.Outcome{Outcome: halyard.Stored, Dismiss: true, Choice: &halyard.Choice{Value: value, Label: label}}
}

// OnFileForm reports whether a is a form action on a form that holds a
// file input (spec 6.5.2).
func (r *Resolver) OnFileForm(a *halyard.Action) bool {
	form := FormOf(a)
	if !IsForm(r.markup[form]) {
		return false
	}
	for _, b := range r.FormInputs(form) {
		if in, _, _ := baseline.DecodeInputV1(b.Props); in.Input == InputFile {
			return true
		}
	}
	return false
}
