package explore

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// ErrSkip marks an event outside a property's preconditions.
var ErrSkip = errors.New("property does not apply")

type CheckCounts struct {
	Opportunities int `json:"opportunities"`
	Executions    int `json:"executions"`
	Passed        int `json:"passed"`
}

// Uncovered returns property names that had no applicable events.
func (c Coverage) Uncovered() []string {
	var names []string
	for name, n := range c.Properties {
		if n.Executions == 0 {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// OnAction limits a property to one action. Its name must be unique in the run.
func OnAction(id string, p Property) Property {
	if p.Check == nil {
		return p
	}
	return Property{Name: p.Name, Check: func(ctx context.Context, e Event) error {
		if id == "" || e.Step.Action != id {
			return ErrSkip
		}
		return p.Check(ctx, e)
	}}
}

// ExpectResult checks a normalized result such as stored or refused/stale.
func ExpectResult(action, result string) Property {
	return OnAction(action, Property{Name: action + " expects " + result, Check: func(_ context.Context, e Event) error {
		if e.Step.Result != result {
			return fmt.Errorf("got %q, want %q", e.Step.Result, result)
		}
		return nil
	}})
}
