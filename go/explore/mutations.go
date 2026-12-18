package explore

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Mutation names an isolated test build and the exact check it should break.
type Mutation struct{ Build, Failure string }

// Detection records the first detection and its independent confirmation.
// An empty Failure means the mutant survived.
type Detection struct {
	Build, Failure string
	Steps          int
	Elapsed        time.Duration
}

// Score runs the same strategy on a control and on each test build. The
// runner must restore its fixture on every call. Reject unrelated failures,
// divergence and flaky detections instead of counting them as kills.
func Score(ctx context.Context, control string, variants []Mutation, run func(context.Context, string) (Report, error)) ([]Detection, error) {
	if control == "" || len(variants) == 0 || run == nil {
		return nil, errors.New("need control, mutants and runner")
	}
	seen := map[string]bool{control: true}
	for _, v := range variants {
		if v.Build == "" || seen[v.Build] || v.Failure == "" {
			return nil, errors.New("need unique builds and expected failures")
		}
		seen[v.Build] = true
	}
	check := func(build string) (Report, error) {
		if err := ctx.Err(); err != nil {
			return Report{}, err
		}
		r, err := run(ctx, build)
		if ctx.Err() != nil {
			return r, ctx.Err()
		}
		if err != nil && (r.Failure == "" || errors.Is(err, ErrDiverged) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			return r, fmt.Errorf("%s: %w", build, err)
		}
		if err == nil && r.Failure != "" {
			return r, fmt.Errorf("%s reported a failure without an error", build)
		}
		return r, nil
	}
	if r, err := check(control); err != nil {
		return nil, err
	} else if r.Failure != "" {
		return nil, fmt.Errorf("control failed %s", r.Failure)
	}
	var results []Detection
	for _, v := range variants {
		start := time.Now()
		r, err := check(v.Build)
		if err != nil {
			return nil, err
		}
		d := Detection{v.Build, r.Failure, len(r.Trace.Steps), time.Since(start)}
		if d.Failure != "" {
			if d.Failure != v.Failure {
				return nil, fmt.Errorf("%s: unexpected failure %s", v.Build, d.Failure)
			}
			again, err := check(v.Build)
			if err != nil {
				return nil, err
			}
			if again.Failure != d.Failure {
				return nil, fmt.Errorf("%s: detection did not reproduce", v.Build)
			}
		}
		results = append(results, d)
	}
	return results, nil
}
