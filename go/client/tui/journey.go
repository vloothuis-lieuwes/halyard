package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/journey"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
	"github.com/vloothuis-lieuwes/halyard/go/client/shell"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
)

// ReplayJourney checks recorded actions with the terminal resolver, session
// and navigation stack. The property receives the rendered destination and
// selected row. No terminal, server or credentials are required.
func ReplayJourney(ctx context.Context, j journey.Journey, r *Renderers, width, height int, check func(journey.Interaction, string, string) error) error {
	if j.Version != 1 || width <= 0 || height <= 0 || check == nil {
		return errors.New("invalid journey, dimensions or property")
	}
	if r == nil {
		r = NewRenderers()
	}
	actors := map[int]journey.Interaction{}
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
		if err := replayInteraction(ctx, j.Home, j.Menu, prev.Stack, e, r, width, height, check); err != nil {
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
func (c *journeyClient) StreamOpened(context.Context, string, string, func(), func(*h.Frame) error) error {
	return errors.New("unexpected stream")
}

func replayInteraction(ctx context.Context, home, menu string, stack []h.Screen, e journey.Interaction, r *Renderers, width, height int, check func(journey.Interaction, string, string) error) error {
	p, s := e.Before, e.Step
	cl := &journeyClient{page: p, answer: e.Outcome}
	q := session.NewQueue(cl, session.QueueOptions{})
	defer q.Close()
	m := &model{ctx: ctx, r: r, width: width, height: height, q: q, shell: &h.Shell{Home: home, Menu: menu}}
	load := func(page *h.Page) (*pageView, error) {
		cl.page = page
		pv := &pageView{rs: r.forPage(), opened: time.Now(), sess: session.New(q, page.Path, session.Options{Types: r.PropTypes})}
		m.stack = []*pageView{pv}
		if err := pv.sess.Load(ctx); err != nil {
			pv.sess.Close()
			return nil, err
		}
		m.refresh(pv)
		if pv.raw == nil {
			pv.sess.Close()
			return nil, errors.New("invalid page")
		}
		return pv, nil
	}
	pv, err := load(p)
	if err != nil {
		return err
	}
	defer pv.sess.Close()
	var nav h.Nav
	switch s.Op {
	case "back":
		nav.Dismiss = true
	case "menu":
		nav.To = p.Menu
		if nav.To == "" {
			nav.To = menu
		}
	case "stream", "refresh":
	case "":
		idx := slices.IndexFunc(p.Actions, func(a h.Action) bool { return a.ID == s.Action })
		if idx < 0 {
			return errors.New("missing action")
		}
		a := &p.Actions[idx]
		res := pv.raw
		if len(s.Subjects) > 0 {
			if !slices.Equal(res.ApplicableSubjects(a, s.Subjects, s.Target), s.Subjects) {
				return errors.New("bulk subjects")
			}
		} else if a.Scope.Gesture == h.GestureDrop && !slices.Contains(res.DropTargets(a.ID, s.Subject), s.Target) {
			return errors.New("drop target")
		}
		values := s.Values
		if s.Change != "" {
			values, _, err = res.ChangeSubmit(a, s.Subject, s.Change, values[s.Change], nil)
		} else if action.IsFormAction(a) {
			values, err = res.FormValues(a.Form, values)
		}
		if err != nil {
			return err
		}
		switch a.Kind {
		case h.KindOpen, h.KindDismiss:
			subject := s.Subject
			if a.Scope.Level == h.LevelPage {
				subject = p.Subject
			}
			nav.Intent, nav.Dismiss = a.Intent, a.Kind == h.KindDismiss
			if action.IsQueryForm(a) {
				nav.To, err = res.Query(a, values)
				if err != nil {
					return err
				}
			} else {
				nav.To, _ = res.Fill(a, subject, s.Target)
				if nav.Dismiss {
					nav.Until, _ = res.FillUntil(a, subject, s.Target)
				}
			}
		case h.KindSubmit:
			if e.Outcome == nil {
				return errors.New("missing outcome")
			}
			cl.page = e.After
			out, err := pv.sess.Submit(ctx, a, session.Performance{Subject: s.Subject, Subjects: s.Subjects, Field: s.Field, Target: s.Target, Values: values, Stack: stack})
			if err != nil {
				return err
			}
			m.refresh(pv)
			nav = out.Nav()
			if to, ok := action.NeedsInput(out); ok {
				nav = h.Nav{To: to, Intent: h.IntentTask}
			}
			if pv.snap.Gone != nil && nav == (h.Nav{}) {
				nav.Dismiss = true
			}
		default:
			return errors.New("unsupported action")
		}
	default:
		return errors.New("unknown operation")
	}
	observed := s
	observed.Observe(e.Outcome)
	if s.Focus != observed.Focus || s.To != observed.To || s.Result != observed.Result || s.Choice != observed.Choice {
		return errors.New("observations differ")
	}
	if !wireEqual(cl.sent, e.Submit) || (cl.sent == nil) != (e.Outcome == nil) {
		return errors.New("submit differs")
	}
	next := shell.Navigate(stack, nav, home)
	if len(next) == 0 || !slices.Equal(next, e.Stack) || next[len(next)-1].Path != e.After.Path {
		return errors.New("navigation differs")
	}
	if nav.To != "" || nav.Dismiss || s.Op == "refresh" || s.Op == "stream" {
		pv, err = load(e.After)
		if err != nil {
			return err
		}
		defer pv.sess.Close()
	}
	if pv.snap.Pending != 0 || !wireEqual(pv.snap.Page, e.After) {
		return errors.New("settled page differs")
	}
	e.After, e.Submit, e.Stack = pv.snap.Page, cl.sent, next
	selected := ""
	if row, ok := pv.selected(); ok {
		selected = row.id()
	}
	return check(e, m.renderPage(pv, width, height), selected)
}
