package explore

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"

	h "github.com/vloothuis-lieuwes/halyard/go"
)

// RaceResult keeps replies in actor order regardless of completion order.
// Facts should contain stable business values, excluding timestamps and tokens.
type RaceResult struct {
	Outcomes [2]string
	Problems [2][]string
	Facts    map[string]string
}

// CheckRace tests two prepared writes against both serial orders and a
// simultaneous release. Prepare reads both actors' tokens before either writes
// on every fresh fixture. Use independent clients and a disposable project.
// These are explicit submissions, outside the explorer's offer selection.
// A simultaneous release does not guarantee overlap inside the server.
func (c Config) CheckRace(ctx context.Context, prepare func(context.Context) ([2]h.Submit, error), read func(context.Context) (map[string]string, error)) ([3]RaceResult, error) {
	var runs [3]RaceResult
	if !c.Write || c.Reset == nil || len(c.Clients) != 2 || prepare == nil || read == nil {
		return runs, errors.New("race needs write permission, reset, two clients, submissions and a reader")
	}
	for i := range runs {
		if err := c.Reset(ctx); err != nil {
			return runs, err
		}
		req, err := prepare(ctx)
		if err != nil {
			return runs, err
		}
		var errs [2]error
		submit := func(actor int) {
			out, err := c.Clients[actor].Submit(ctx, &req[actor])
			if err == nil && (out == nil || out.Outcome == "") {
				err = errors.New("empty submit outcome")
			}
			errs[actor] = err
			if err == nil {
				runs[i].Outcomes[actor] = out.Outcome
				for _, p := range out.Refused {
					runs[i].Problems[actor] = append(runs[i].Problems[actor], p.Code)
				}
			}
		}
		if i < 2 {
			submit(i)
			if errs[i] == nil {
				submit(1 - i)
			}
		} else {
			start := make(chan struct{})
			var ready, done sync.WaitGroup
			ready.Add(2)
			for actor := range 2 {
				done.Go(func() { ready.Done(); <-start; submit(actor) })
			}
			ready.Wait()
			close(start)
			done.Wait()
		}
		if err := errors.Join(errs[:]...); err != nil {
			return runs, fmt.Errorf("schedule %d: %w", i, err)
		}
		facts, err := read(ctx)
		if err != nil {
			return runs, err
		}
		if len(facts) == 0 {
			return runs, errors.New("empty race observation")
		}
		runs[i].Facts = maps.Clone(facts)
	}
	for _, control := range runs[:2] {
		if control.Outcomes == runs[2].Outcomes && maps.Equal(control.Facts, runs[2].Facts) {
			return runs, nil
		}
	}
	return runs, fmt.Errorf("%w: concurrent writes matched neither serial order", ErrDifference)
}
