package explore

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
)

// Invariants describes observations from known-good journeys. A rule is
// eligible only when every applicable observation supported it.
type Invariants map[string]map[string]Evidence
type Evidence struct {
	Samples int `json:"samples"`
	Matches int `json:"matches"`
}

func observations(e Event) (string, map[string]bool, error) {
	// Back depends on stack history, which a source shape cannot capture.
	if e.Step.Op == "back" || e.Outcome != nil && e.Outcome.Outcome != h.Stored {
		return "", nil, ErrSkip
	}
	s := e.Step
	key := strings.Join([]string{shape(e.Before), strconv.Quote(s.Op), strconv.Quote(s.Action), strconv.Quote(s.Change), strconv.Quote(s.Field), s.Result}, " ")
	a, b := e.Before, e.After
	checks := map[string]bool{
		"same path":    a.Path == b.Path,
		"same subject": a.Subject == b.Subject,
		"same title":   a.Title == b.Title,
	}
	// Filtering or searching can legitimately return zero, one or many
	// results. Do not infer the result layout or cardinality from a query.
	query := slices.ContainsFunc(a.Actions, func(act h.Action) bool { return act.ID == s.Action && action.IsQueryForm(&act) })
	if !query {
		checks["same block count"] = len(a.Blocks) == len(b.Blocks)
		checks["destination "+shape(b)] = true
	}
	if a.Path == b.Path {
		for _, m := range a.Markup {
			if !action.IsForm(&m) {
				continue
			}
			before, err := inputsOn(a, m.ID)
			if err != nil {
				continue
			}
			after, err := inputsOn(b, m.ID)
			if err != nil {
				continue
			}
			for name, v := range before {
				if _, edited := s.Values[name]; edited {
					continue
				}
				checks["preserve "+strconv.Quote(m.ID)+" "+strconv.Quote(name)] = reflect.DeepEqual(v, after[name])
			}
		}
	}
	return key, checks, nil
}

// Learn intersects candidates across successful events. Only retain a
// training set from runs that completed successfully.
func (m Invariants) Learn() Property {
	return Property{Name: "learn invariants", Check: func(_ context.Context, e Event) error {
		if m == nil {
			return fmt.Errorf("nil invariant training set")
		}
		key, checks, err := observations(e)
		if err != nil {
			return err
		}
		if m[key] == nil {
			m[key] = map[string]Evidence{}
		}
		group := m[key]
		for name, ok := range checks {
			count := group[name]
			count.Samples++
			if ok {
				count.Matches++
			}
			group[name] = count
		}
		return nil
	}}
}

// Check returns a read-only property. Unknown contexts and insufficient
// evidence are skipped, so coverage distinguishes checks from guesses.
func (m Invariants) Check(minSamples int) Property {
	return Property{Name: "learned invariants", Check: func(_ context.Context, e Event) error {
		key, checks, err := observations(e)
		if err != nil {
			return err
		}
		checked := false
		for _, name := range slices.Sorted(maps.Keys(m[key])) {
			count := m[key][name]
			if count.Samples < max(1, minSamples) || count.Samples != count.Matches {
				continue
			}
			ok, applies := checks[name]
			if strings.HasPrefix(name, "destination ") {
				// A destination only holds if observed on every visit.
				_, layout := checks["same block count"]
				applies = layout && count.Samples == m[key]["same path"].Samples
			}
			if !applies {
				continue
			}
			checked = true
			if !ok {
				return fmt.Errorf("%s failed after %d matching examples", name, count.Samples)
			}
		}
		if !checked {
			return ErrSkip
		}
		return nil
	}}
}
