package explore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"time"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
)

// Fault affects one ordinary submit on a disposable fixture.
type Fault struct {
	DropRequest bool
	Timeout     bool
	LoseReply   bool
	Duplicate   bool
	Delay       time.Duration
}

type faultClient struct {
	session.Client
	fault    Fault
	injected error
	calls    int
	applied  bool
}

// Submit simulates faults at the session transport boundary. A duplicate
// sends exactly the same request, including the original preconditions.
func (f *faultClient) Submit(ctx context.Context, s *h.Submit) (*h.Outcome, error) {
	f.calls++
	if f.fault.Timeout {
		f.injected = fmt.Errorf("injected timeout: %w", context.DeadlineExceeded)
		return nil, f.injected
	}
	if f.fault.DropRequest {
		f.injected = fmt.Errorf("dropped request: %w", io.ErrUnexpectedEOF)
		return nil, f.injected
	}
	out, err := f.Client.Submit(ctx, s)
	if err != nil || out == nil || out.Outcome != h.Stored {
		return out, err
	}
	f.applied = true
	if f.fault.Duplicate {
		return f.Client.Submit(ctx, s)
	}
	if f.fault.LoseReply {
		f.injected = fmt.Errorf("lost reply: %w", io.ErrUnexpectedEOF)
		return nil, f.injected
	}
	if f.fault.Delay > 0 {
		select {
		case <-time.After(f.fault.Delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return out, nil
}

// CheckRecovery compares durable facts after a normal write and after one
// fault. Read must perform a fresh read (it can reconnect as the same actor).
// For a pre-dispatch failure the expected state is the original fixture.
// Duplicate delivery is opt-in and appropriate only for idempotent writes.
func (c Config) CheckRecovery(ctx context.Context, s Step, f Fault, read func(context.Context, session.Client) (map[string]string, error)) error {
	n := 0
	for _, on := range []bool{f.DropRequest, f.Timeout, f.LoseReply, f.Duplicate, f.Delay > 0} {
		if on {
			n++
		}
	}
	if n != 1 || f.Delay < 0 || c.Reset == nil || !c.Write || read == nil || s.Actor < 0 || s.Actor >= len(c.Clients) || s.Action == "" || s.Op != "" || s.Lookup != "" {
		return errors.New("need one fault, reset, reader and permitted submit")
	}
	cl := c.Clients[s.Actor]
	c.Clients = slices.Clone(c.Clients)
	c.Model = nil
	reset := c.Reset
	c.Reset = nil
	snapshot := func() (map[string]string, error) {
		data, err := read(ctx, cl)
		if err != nil {
			return nil, err
		}
		if len(data) == 0 {
			return nil, errors.New("empty recovery observations")
		}
		return maps.Clone(data), nil
	}
	if err := reset(ctx); err != nil {
		return err
	}
	before, err := snapshot()
	if err != nil {
		return err
	}
	s.Result = h.Stored
	t := Trace{Steps: []Step{s}}
	if _, err = c.Replay(ctx, t); err != nil {
		return fmt.Errorf("control: %w", err)
	}
	want, err := snapshot()
	if err != nil {
		return err
	}
	if maps.Equal(before, want) {
		return fmt.Errorf("%w: control had no visible effect", ErrDiverged)
	}
	if err = reset(ctx); err != nil {
		return err
	}
	initial, err := snapshot()
	if err != nil {
		return err
	}
	if !maps.Equal(before, initial) {
		return fmt.Errorf("%w: reset changed facts", ErrDiverged)
	}
	proxy := &faultClient{Client: cl, fault: f}
	c.Clients[s.Actor] = proxy
	if f.Duplicate {
		t.Steps[0].Result = ""
	}
	_, err = c.Replay(ctx, t)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil && !errors.Is(err, proxy.injected) {
		return fmt.Errorf("variant: %w", err)
	}
	if proxy.calls != 1 || !proxy.applied && proxy.injected == nil {
		return fmt.Errorf("%w: fault not reached", ErrDiverged)
	}
	if f.DropRequest || f.Timeout {
		want = before
	}
	got, err := snapshot()
	if err != nil {
		return err
	}
	if !maps.Equal(want, got) {
		return fmt.Errorf("%w: recovery", ErrDifference)
	}
	return nil
}
