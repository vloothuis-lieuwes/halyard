package explore

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Regression is a JSON-ready test case. Use the same Config on a clean
// fixture in CI. Credentials and reset commands stay with the caller.
type Regression struct {
	Property string `json:"property"`
	Trace    Trace  `json:"trace"`
}

// Harvest minimizes a reproducible property failure. The last result may
// legitimately change on a fixed build (for example stored to refused).
func (c Config) Harvest(ctx context.Context, failed Report) (Regression, error) {
	name, ok := strings.CutPrefix(failed.Failure, "property/")
	if !ok || name == "" {
		return Regression{}, errors.New("need a property failure")
	}
	c.Model = nil
	t, err := c.Shrink(ctx, failed)
	if err != nil {
		return Regression{}, err
	}
	if len(t.Steps) == 0 {
		return Regression{}, errors.New("empty reproduction")
	}
	t.Steps[len(t.Steps)-1].Result = ""
	test := Regression{Property: name, Trace: t}
	r, err := test.Check(ctx, c)
	if err == nil || r.Failure != failed.Failure || errors.Is(err, ErrDiverged) {
		return Regression{}, errors.New("unstable regression")
	}
	return test, nil
}

// Check rejects missing and skipped checks even when the journey succeeds.
func (test Regression) Check(ctx context.Context, c Config) (Report, error) {
	if c.Reset == nil || test.Property == "" || len(test.Trace.Steps) == 0 {
		return Report{}, errors.New("need reset, property and trace")
	}
	if c.Properties == nil {
		return Report{}, errors.New("missing properties")
	}
	checks := slices.Clone(c.Properties())
	passed := false
	found := false
	for i, p := range checks {
		if p.Name == test.Property && p.Check != nil {
			checks[i].Check = func(ctx context.Context, e Event) error { err := p.Check(ctx, e); passed = err == nil; return err }
			found = true
		}
	}
	if !found {
		return Report{}, fmt.Errorf("missing regression property %q", test.Property)
	}
	c.Properties = func() []Property { return checks }
	r, err := c.Replay(ctx, test.Trace)
	if err == nil && !passed {
		return r, fmt.Errorf("regression property %q skipped", test.Property)
	}
	return r, err
}
