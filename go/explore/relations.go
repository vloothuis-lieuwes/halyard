package explore

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"slices"

	h "github.com/vloothuis-lieuwes/halyard/go"
)

// Relation declares an application-specific equivalence for stored actions.
// Other names the next action for swap, the inverse for undo or a substitute
// with the same arguments for equivalent.
type Relation struct {
	Kind   string `json:"kind"`
	Action string `json:"action"`
	Other  string `json:"other,omitempty"`
}

func (r Relation) valid() bool {
	if r.Action == "" {
		return false
	}
	switch r.Kind {
	case "refresh", "repeat":
		return r.Other == ""
	case "swap", "undo", "equivalent":
		return r.Other != "" && r.Other != r.Action
	}
	return false
}

func (r Relation) pairs(t Trace) iter.Seq[Pair] {
	return func(yield func(Pair) bool) {
		for i, s := range t.Steps {
			if s.Result != h.Stored || s.Action != r.Action || s.Lookup != "" {
				continue
			}
			prefix := Trace{Seed: t.Seed, Steps: t.Steps[: i+1 : i+1]}
			p := Pair{Kind: r.Kind, Index: i, Control: prefix}
			switch r.Kind {
			case "refresh":
				p.Variant = prefix.Insert(i, Step{Actor: s.Actor, Op: "refresh"})
			case "repeat":
				p.Variant = prefix.Insert(i+1, s.repeat())
			case "undo":
				// A refresh gives even an empty prefix an observable control.
				p.Control = Trace{Seed: t.Seed, Steps: t.Steps[:i:i]}.Insert(i, Step{Actor: s.Actor, Op: "refresh"})
				p.Variant = prefix.Insert(i+1, Step{Actor: s.Actor, Action: r.Other, Result: h.Stored})
			case "equivalent":
				s.Action = r.Other
				p.Variant = Trace{Seed: t.Seed, Steps: slices.Clone(prefix.Steps)}
				p.Variant.Steps[i] = s
			case "swap":
				if i+1 >= len(t.Steps) {
					continue
				}
				next := t.Steps[i+1]
				if next.Action != r.Other || next.Result != h.Stored {
					continue
				}
				p.Control = prefix.Insert(i+1, next)
				p.Variant = Trace{Seed: t.Seed, Steps: slices.Clone(p.Control.Steps)}
				p.Variant.Steps[i], p.Variant.Steps[i+1] = next, s
			}
			if !yield(p) {
				return
			}
		}
	}
}

// RelationReport keeps the reproducer on failure. Infeasible pairs never
// count as passing, including when every candidate diverges.
type RelationReport struct {
	Passed, Diverged int
	Failure          *Pair
}

// CheckRelations compares matching prefixes against independent resets. It
// stops at the first difference or execution error. Supply stable Facts.
func (c Config) CheckRelations(ctx context.Context, t Trace, rules []Relation, facts Facts) (RelationReport, error) {
	var result RelationReport
	if c.Reset == nil || facts == nil || len(rules) == 0 {
		return result, errors.New("relations require reset, rules and facts")
	}
	for _, rule := range rules {
		if !rule.valid() {
			return result, fmt.Errorf("invalid relation %q for %q", rule.Kind, rule.Action)
		}
	}
	missing := 0
	for _, rule := range rules {
		before := result.Passed
		for p := range rule.pairs(t) {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			_, err := c.Compare(ctx, p.Control, p.Variant, facts)
			if errors.Is(err, ErrDiverged) {
				result.Diverged++
				continue
			}
			if err != nil {
				result.Failure = &p
				return result, fmt.Errorf("%s at step %d: %w", p.Kind, p.Index+1, err)
			}
			result.Passed++
		}
		if before == result.Passed {
			missing++
		}
	}
	if missing > 0 {
		return result, fmt.Errorf("%w: %d rule(s) had no comparable journeys", ErrDiverged, missing)
	}
	return result, nil
}
