package explore

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
)

// ErrDifference distinguishes a violated relation from an infeasible replay.
var ErrDifference = errors.New("protected facts differ")

// Facts projects observations into stable, application-defined names and values.
// For durable effects read the relevant page with e.Client instead of relying
// on e.After, which can be a different screen after navigation.
type Facts func(context.Context, Event) (map[string]string, error)

// Insert returns a trace with extra steps before index i (len appends).
// As with Replay the steps and their nested values are treated as immutable.
func (t Trace) Insert(i int, steps ...Step) Trace {
	return Trace{Seed: t.Seed, Steps: slices.Insert(slices.Clone(t.Steps), i, steps...)}
}

// Compare replays two nonempty traces with independent resets, then compares
// the facts captured at each final event. The reports retain the actual steps.
// A missing fact differs from an empty string. Values are omitted from errors.
func (c Config) Compare(ctx context.Context, control, variant Trace, facts Facts) ([2]Report, error) {
	var reports [2]Report
	if c.Reset == nil || facts == nil || len(control.Steps) == 0 || len(variant.Steps) == 0 {
		return reports, errors.New("comparison requires reset, two nonempty traces and a projection")
	}
	var want map[string]string
	for i, t := range []Trace{control, variant} {
		var last Event
		report, err := c.walk(ctx, t, len(t.Steps), &last, nil)
		reports[i] = report
		if err != nil {
			return reports, fmt.Errorf("trace %d: %w", i+1, err)
		}
		got, err := facts(ctx, last)
		if err != nil {
			return reports, fmt.Errorf("trace %d projection: %w", i+1, err)
		}
		if len(got) == 0 {
			return reports, fmt.Errorf("trace %d yielded no facts", i+1)
		}
		if i == 0 {
			want = maps.Clone(got)
			continue
		}
		keys := append(slices.Sorted(maps.Keys(want)), slices.Sorted(maps.Keys(got))...)
		for _, k := range keys {
			x, ok := want[k]
			y, present := got[k]
			if !ok || !present || x != y {
				return reports, fmt.Errorf("%w: %q", ErrDifference, k)
			}
		}
	}
	return reports, nil
}
