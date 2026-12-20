package explore

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// EditTrace reads the current fixture and proposes two different single-input
// edits to an ordinary edit form. No submits or resets occur during discovery.
func (c Config) EditTrace(ctx context.Context, seed uint64, id string) (Trace, error) {
	t := Trace{Seed: seed}
	if len(c.Clients) != 2 || !c.Write || id == "" {
		return t, errors.New("edit discovery requires two actors, write permission and an action")
	}
	if c.Catalog == nil {
		c.Catalog = manifest.BaselineCatalog()
	}
	path := c.Start
	if path == "" {
		path = c.Home
	}
	if !h.ValidPath(path) {
		return t, errors.New("invalid edit path")
	}
	r := run{Config: c, rng: rand.New(rand.NewPCG(seed, 0))}
	a := &actor{client: c.Clients[0]}
	p, err := r.lookup(ctx, a, path)
	if err != nil {
		return t, err
	}
	res, err := action.NewResolver(p)
	if err != nil {
		return t, err
	}
	for _, o := range r.offers(p, res, 0, false) {
		if o.step.Action != id || !action.IsFormAction(o.action) || o.action.Kind != h.KindSubmit || o.action.Commit == action.CommitChange {
			continue
		}
		inputs, _ := res.Form(o.action.Form)
		for _, i := range r.rng.Perm(len(inputs)) {
			in := inputs[i].In
			if in.Readonly || in.Input == action.InputFile {
				continue
			}
			s := o.step
			s.Actor = len(t.Steps)
			s.From = path
			values, ok, err := r.values(ctx, a, p, res, o, &s, in.Name)
			if err != nil {
				return t, err
			}
			if !ok || len(values) != 1 || reflect.DeepEqual(values[in.Name], action.InitialValue(in)) {
				continue
			}
			s.Values = values
			t.Steps = append(t.Steps, s)
			if len(t.Steps) == 2 {
				return t, nil
			}
		}
		return Trace{}, errors.New("need two editable inputs with distinct new values")
	}
	return t, fmt.Errorf("%w: no permitted ordinary form submit %q", ErrDiverged, id)
}

type formState map[string]any

func inputsOn(p *h.Page, form string) (formState, error) {
	res, err := action.NewResolver(p)
	if err != nil {
		return nil, err
	}
	fields, ok := res.Form(form)
	if !ok {
		return nil, fmt.Errorf("%w: edit form unavailable", ErrDiverged)
	}
	values := formState{}
	for _, f := range fields {
		if !f.In.Readonly && f.In.Input != action.InputFile {
			values[f.In.Name] = action.InitialValue(f.In)
		}
	}
	return values, nil
}

// CheckEdits runs a refreshed control and a stale variant against separate
// resets. Compare persisted inputs through the same reader in both runs.
// A stale refusal must preserve the state just after the first write.
func (c Config) CheckEdits(ctx context.Context, t Trace) ([2]Report, error) {
	var reports [2]Report
	if c.Reset == nil || !c.Write || len(c.Clients) != 2 || len(t.Steps) != 2 {
		return reports, errors.New("need reset, write permission, two actors and two edits")
	}
	a, b := t.Steps[0], t.Steps[1]
	if !singleEdit(a, 0) || !singleEdit(b, 1) || a.Action != b.Action || a.Subject != b.Subject {
		return reports, errors.New("expected two single-input edits on one form")
	}
	for name := range a.Values {
		if _, ok := b.Values[name]; ok {
			return reports, errors.New("choose distinct inputs")
		}
	}
	// Reject traces that would dispatch something other than an ordinary
	// submit, even when a recording is replayed against a changed page.
	allow := c.Allow
	c.Allow = func(p *h.Page, s Step) bool {
		if allow != nil && !allow(p, s) {
			return false
		}
		if s.Op == "refresh" {
			return true
		}
		if s.Action != a.Action || s.Subject != a.Subject {
			return false
		}
		for _, act := range p.Actions {
			if act.ID == s.Action {
				return act.Kind == h.KindSubmit && act.Form == a.Subject && act.Commit != action.CommitChange
			}
		}
		return false
	}
	a.Result = h.Stored
	b.Result = ""
	stale := Trace{Seed: t.Seed, Steps: []Step{a, b}}
	fresh := stale.Insert(1, Step{Actor: 1, Op: "refresh"})
	fresh.Steps[2].Result = h.Stored
	control, err := c.editRun(ctx, fresh, &reports[0])
	if err != nil {
		return reports, fmt.Errorf("refreshed control: %w", err)
	}
	if reflect.DeepEqual(control.first, control.final) {
		return reports, fmt.Errorf("%w: refreshed edit had no visible effect", ErrDiverged)
	}
	variant, err := c.editRun(ctx, stale, &reports[1])
	if err != nil {
		return reports, fmt.Errorf("stale variant: %w", err)
	}
	if !reflect.DeepEqual(control.first, variant.first) {
		return reports, fmt.Errorf("%w: different first edit after reset", ErrDiverged)
	}
	want := control.final
	switch variant.result {
	case h.Stored:
	case "refused/stale":
		want = control.first
	default:
		return reports, fmt.Errorf("%w: unexpected second outcome %s", ErrDiverged, variant.result)
	}
	keys := append(slices.Sorted(maps.Keys(want)), slices.Sorted(maps.Keys(variant.final))...)
	for _, key := range keys {
		if !reflect.DeepEqual(want[key], variant.final[key]) {
			reports[1].Failure = "property/concurrent edits"
			return reports, fmt.Errorf("%w: persisted input %q", ErrDifference, key)
		}
	}
	return reports, nil
}

func singleEdit(s Step, actor int) bool {
	return s.Actor == actor && s.Action != "" && s.Subject != "" && len(s.Values) == 1 &&
		s.Op == "" && s.Lookup == "" && s.Change == ""
}

type editState struct {
	first, final formState
	result       string
}

func (c Config) editRun(ctx context.Context, t Trace, report *Report) (editState, error) {
	var state editState
	form := t.Steps[0].Subject
	properties := c.Properties
	c.Properties = func() []Property {
		var checks []Property
		if properties != nil {
			checks = properties()
		}
		return append(checks, Property{Name: "first edit persisted", Check: func(ctx context.Context, e Event) error {
			if e.Step.Actor != 0 {
				return ErrSkip
			}
			before, err := inputsOn(e.Before, form)
			if err != nil {
				return err
			}
			state.first, err = c.readInputs(ctx, e.Before.Path, form)
			if err != nil {
				return err
			}
			if reflect.DeepEqual(before, state.first) {
				return fmt.Errorf("%w: first edit had no visible effect", ErrDiverged)
			}
			return nil
		}})
	}
	var last Event
	var err error
	*report, err = c.walk(ctx, t, len(t.Steps), &last, nil)
	if err != nil {
		if errors.Is(err, ErrDiverged) {
			report.Failure = ""
		}
		return state, err
	}
	state.result = last.Step.Result
	state.final, err = c.readInputs(ctx, last.Before.Path, form)
	return state, err
}

func (c Config) readInputs(ctx context.Context, path, form string) (formState, error) {
	p, err := c.Clients[0].Page(ctx, path)
	if err != nil {
		return nil, err
	}
	if p == nil || p.Path != path {
		return nil, fmt.Errorf("%w: unexpected form read", ErrDiverged)
	}
	return inputsOn(p, form)
}

// StoredInputs checks ordinary edit forms whose submitted fields should
// round-trip exactly. Exclude creates, normalization and computed fields.
func StoredInputs(id string) Property {
	return OnAction(id, Property{Name: "stored inputs/" + id, Check: func(ctx context.Context, e Event) error {
		s := e.Step
		if s.Result != h.Stored || len(s.Values) == 0 || s.Change != "" {
			return ErrSkip
		}
		p, err := e.Client.Page(ctx, e.Before.Path)
		if err != nil {
			return fmt.Errorf("%w: read stored inputs: %w", ErrDiverged, err)
		}
		if p == nil || p.Path != e.Before.Path {
			return ErrDiverged
		}
		got, err := inputsOn(p, s.Subject)
		if err != nil {
			return err
		}
		for _, name := range slices.Sorted(maps.Keys(s.Values)) {
			if v, ok := got[name]; !ok || !reflect.DeepEqual(v, s.Values[name]) {
				return fmt.Errorf("%w: persisted input %q", ErrDifference, name)
			}
		}
		return nil
	}})
}
