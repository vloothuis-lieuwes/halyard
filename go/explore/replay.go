package explore

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
)

// ErrDiverged identifies an infeasible replay, never a property failure.
var ErrDiverged = errors.New("trace diverged")

func signature(o offer, err error) string {
	var pe *client.ProblemError
	if errors.As(err, &pe) {
		return fmt.Sprintf("%s HTTP %d %s", o.key, pe.Status, pe.Problem.Code)
	}
	return o.key + " " + err.Error()
}

func (s *Step) observe(out *h.Outcome) {
	s.Result, s.Focus, s.Choice, s.To = "navigate", "", "", ""
	if out == nil {
		return
	}
	s.Result, s.Focus, s.To = out.Outcome, out.Focus, out.To
	if out.Choice != nil {
		s.Choice = out.Choice.Value
	}
	for _, pr := range out.Refused {
		s.Result += "/" + pr.Code
	}
}

// Only bind identifiers returned by the server, never positions or user text.
func (r *run) bind(old, now Step) {
	// A qualified choice (type:id) may also appear unqualified in links.
	if typ, id, ok := strings.Cut(old.Choice, ":"); ok && id != "" {
		if t, v, ok := strings.Cut(now.Choice, ":"); ok && typ == t && v != "" && id != v {
			r.bindings[id] = v
		}
	}
	for _, pair := range [][2]string{{old.Focus, now.Focus}, {old.Choice, now.Choice}, {old.To, now.To}} {
		if pair[0] != "" && pair[1] != "" && pair[0] != pair[1] {
			r.bindings[pair[0]] = pair[1]
		}
	}
}

// IDs also occur as qualified choices, path segments and escaped query
// components. Keep separators intact and never replace an ID inside another.
var component = regexp.MustCompile(`%[0-9a-fA-F]{2}|[^%/:?&=#|,]+`)

func (r *run) rebind(id string) string {
	if v, ok := r.bindings[id]; ok {
		return v
	}
	return component.ReplaceAllStringFunc(id, func(part string) string {
		if part[0] != '%' {
			if v, ok := r.bindings[part]; ok {
				return v
			}
		}
		return part
	})
}

func (r *run) resolve(s Step) Step {
	sub := r.rebind
	s.Action = sub(s.Action)
	s.Subject, s.Target, s.From = sub(s.Subject), sub(s.Target), sub(s.From)
	s.Subjects = slices.Clone(s.Subjects)
	for i, id := range s.Subjects {
		s.Subjects[i] = sub(id)
	}

	return s
}

// A text input can legitimately contain a previous ID. Only remap
// references in typed selections.
func (r *run) rebindInputs(res *action.Resolver, s *Step) {
	if len(r.bindings) == 0 || len(s.Values) == 0 {
		return
	}
	inputs, _ := res.Form(s.Subject)
	s.Values = maps.Clone(s.Values)
	for _, f := range inputs {
		name := f.In.Name
		switch f.In.Input {
		case "choice", action.InputRelation:
			if id, ok := s.Values[name].(string); ok {
				s.Values[name] = r.rebind(id)
			}
		case action.InputMultichoice:
			if v, ok := s.Values[name]; ok {
				ids, ok := action.QueryValues(f.In.Input, v)
				if ok {
					for i, id := range ids {
						ids[i] = r.rebind(id)
					}
					s.Values[name] = ids
				}
			}
		}
	}
}

// Shrink deletes chunks and then individual steps. A candidate must reach
// the same failure after a reset. Return a freshly replayed, rebound trace.
func (c Config) Shrink(ctx context.Context, failed Report) (Trace, error) {
	t := failed.Trace
	if failed.Failure == "" || c.Reset == nil {
		return t, errors.New("shrinking requires a failure and fixture reset")
	}
	trial := func(candidate Trace) (Report, bool, error) {
		rep, err := c.Replay(ctx, candidate)
		if ctx.Err() != nil {
			return rep, false, ctx.Err()
		}
		if err != nil && rep.Failure == "" && !errors.Is(err, ErrDiverged) {
			return rep, false, err
		}
		return rep, err != nil && rep.Failure == failed.Failure, nil
	}
	if _, ok, err := trial(t); err != nil {
		return t, err
	} else if !ok {
		return t, errors.New("failure did not reproduce after reset")
	}
	// Include pairs even when halving would jump from three to one.
	// A navigation and its return may only be removable together.
	// Removing a single step can expose another removable round trip.
	for previous := len(t.Steps) + 1; len(t.Steps) < previous; {
		previous = len(t.Steps)
		for width := len(t.Steps) / 2; width > 0; {
			for i := 0; i+width <= len(t.Steps); {
				candidate := Trace{Seed: t.Seed, Steps: slices.Delete(slices.Clone(t.Steps), i, i+width)}
				rep, ok, err := trial(candidate)
				if err != nil {
					return t, err
				}
				if ok {
					t = rep.Trace
					i = 0
				} else {
					i += max(1, width/2)
				}
			}
			if width <= 4 {
				width--
			} else {
				width /= 2
			}
		}
	}
	return simplifyInputs(t, trial)
}
