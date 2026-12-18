package explore

import (
	"context"
	"errors"
	"fmt"
)

// Feedback samples cumulative execution IDs from an isolated instrumented
// fixture. The first call follows initial page loads, then one per interaction.
type Feedback func(context.Context) ([]string, error)

func (r *run) sample(ctx context.Context, step int, hits map[string]int) error {
	if r.Feedback == nil {
		return nil
	}
	ids, err := r.Feedback(ctx)
	if err != nil {
		return fmt.Errorf("feedback at step %d: %w", step, err)
	}
	for _, id := range ids {
		if id == "" {
			return errors.New("empty feedback ID")
		}
		if r.seenCode[id] {
			continue
		}
		r.seenCode[id] = true
		if step > 0 {
			r.report.Coverage.Code[id] = step
			hit(hits, "code/"+id, step)
		}
	}
	return nil
}
