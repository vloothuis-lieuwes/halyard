package explore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// Replay uses only recorded server responses. The callback sees the live
// destination session for the duration of one step and may render it.
func (j Journey) Replay(ctx context.Context, check func(Interaction, *session.Session) error) error {
	if j.Version != 1 || check == nil {
		return errors.New("invalid journey or property")
	}
	caps, err := manifest.NewCaps(h.NavCap, h.ManyCap, h.EditCap)
	if err != nil {
		return err
	}
	r := run{Config: Config{Home: j.Home, Menu: j.Menu, Write: true, Confirm: true, Stream: true, Catalog: manifest.BaselineCatalog(), Caps: caps}}
	actors := map[int]Interaction{}
	for i, e := range j.Events {
		if err := ctx.Err(); err != nil {
			return err
		}
		prev, ok := actors[e.Step.Actor]
		if !ok {
			prev.Stack = []h.Screen{{Path: j.Start}}
			prev.After = e.Before
		}
		if e.Before == nil || e.After == nil || e.Step.Actor < 0 || e.Before.Path != prev.Stack[len(prev.Stack)-1].Path || e.Step.From != e.Before.Path || !wireEqual(prev.After, e.Before) {
			return fmt.Errorf("step %d: discontinuous page", i+1)
		}
		if err := r.replayInteraction(ctx, prev.Stack, e, check); err != nil {
			return fmt.Errorf("seed %s step %d: %w", j.Seed, i+1, err)
		}
		actors[e.Step.Actor] = e
	}
	return nil
}

func wireEqual(a, b any) bool {
	x, err := json.Marshal(a)
	if err != nil {
		return false
	}
	y, err := json.Marshal(b)
	return err == nil && string(x) == string(y)
}

type journeyClient struct {
	page   *h.Page
	answer *h.Outcome
	sent   *h.Submit
}

func (c *journeyClient) Page(context.Context, string) (*h.Page, error) { return c.page, nil }
func (c *journeyClient) Submit(_ context.Context, s *h.Submit) (*h.Outcome, error) {
	c.sent = s
	return c.answer, nil
}
func (c *journeyClient) StreamOpened(_ context.Context, _, _ string, _ func(), receive func(*h.Frame) error) error {
	return receive(&h.Frame{Position: c.page.Position, Page: c.page})
}

func (r *run) replayInteraction(ctx context.Context, stack []h.Screen, e Interaction, check func(Interaction, *session.Session) error) error {
	s := e.Step
	cl := &journeyClient{page: e.Before, answer: e.Outcome}
	a := &actor{client: cl, queue: session.NewQueue(cl, session.QueueOptions{}), stack: stack}
	defer a.close()
	if err := r.load(ctx, a); err != nil {
		return err
	}
	res, err := action.NewResolver(a.current())
	if err != nil {
		return err
	}
	move, err := match(r.offers(a.current(), res, s.Actor, len(stack) > 1), s)
	if err != nil {
		return err
	}
	cl.page = e.After
	out, err := r.perform(ctx, a, res, move, s)
	if err != nil {
		return err
	}
	observed := s
	observed.observe(out)
	if !wireEqual(observed, s) {
		return errors.New("observations differ")
	}
	if !wireEqual(cl.sent, e.Submit) || !wireEqual(out, e.Outcome) {
		return errors.New("submit differs")
	}
	if !slices.Equal(a.stack, e.Stack) {
		return errors.New("navigation differs")
	}
	snap := a.screen.Snapshot()
	if snap.Pending != 0 || !wireEqual(snap.Page, e.After) {
		return errors.New("settled page differs")
	}
	e.After, e.Submit, e.Stack = snap.Page, cl.sent, a.stack
	return check(e, a.screen)
}
