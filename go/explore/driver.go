package explore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
	"github.com/vloothuis-lieuwes/halyard/go/client/shell"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/frame"
	"github.com/vloothuis-lieuwes/halyard/go/server"
)

func (r *run) validate(p *h.Page, path string) error {
	if p == nil || p.Path != path || p.Position == "" {
		return fmt.Errorf("invalid page identity for %q", path)
	}
	if problems := server.CheckPage(r.Catalog, r.Caps, p); len(problems) > 0 {
		return errors.New(problems[0])
	}
	return nil
}

func (r *run) load(ctx context.Context, a *actor) error {
	path := a.stack[len(a.stack)-1].Path
	if a.screen != nil {
		a.screen.Close()
	}
	a.screen = session.New(a.queue, path, session.Options{})
	if err := a.screen.Load(ctx); err != nil {
		return fmt.Errorf("load %s: %w", path, err)
	}
	return r.validate(a.current(), path)
}

func prepare(res *action.Resolver, o offer, typed map[string]any) (map[string]any, error) {
	s := o.step
	if s.Change != "" {
		v, _, err := res.ChangeSubmit(o.action, s.Subject, s.Change, typed[s.Change], nil)
		return v, err
	}
	if action.IsFormAction(o.action) {
		return res.FormValues(o.action.Form, typed)
	}
	return typed, nil
}

func (r *run) perform(ctx context.Context, a *actor, res *action.Resolver, o offer, s Step) (*h.Outcome, error) {
	p := a.current()
	var nav h.Nav
	var out *h.Outcome
	switch s.Op {
	case "back":
		nav.Dismiss = true
	case "stream":
		return nil, r.stream(ctx, a, p)
	case "refresh":
		return nil, r.load(ctx, a)
	case "menu":
		nav.To = p.Menu
		if nav.To == "" {
			nav.To = r.Menu
		}
	default:
		act := o.action
		// A recorded picker failure must never turn into a submit when fixed.
		if s.Lookup != "" {
			inputs, _ := res.Form(act.Form)
			for _, f := range inputs {
				if f.In.Name == s.Lookup && f.In.Input == action.InputRelation {
					if path, ok := action.RelationPath(f.In.Source, ""); ok {
						_, err := r.lookup(ctx, a, path)
						return nil, err
					}
				}
			}
			return nil, ErrDiverged
		}
		values, err := prepare(res, o, s.Values)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrDiverged, err)
		}
		switch act.Kind {
		case h.KindOpen, h.KindDismiss:
			nav.Intent, nav.Dismiss = act.Intent, act.Kind == h.KindDismiss
			if action.IsQueryForm(act) {
				nav.To, err = res.Query(act, values)
				if err != nil {
					return nil, fmt.Errorf("%w: %v", ErrDiverged, err)
				}
			} else {
				subject := s.Subject
				if act.Scope.Level == h.LevelPage {
					subject = p.Subject
				}
				nav.To, _ = res.Fill(act, subject, s.Target)
				if nav.Dismiss {
					nav.Until, _ = res.FillUntil(act, subject, s.Target)
				}
			}
		case h.KindSubmit:
			out, err = a.screen.Submit(ctx, act, session.Performance{Subject: s.Subject, Subjects: s.Subjects, Field: s.Field, Target: s.Target, Values: values, Stack: a.stack})
			if err != nil {
				return nil, err
			}
			if out == nil || out.Outcome != h.Stored && out.Outcome != h.Refused || (out.Outcome == h.Refused) != (len(out.Refused) > 0) {
				return out, errors.New("inconsistent outcome")
			}
			if err = r.checkFrame(ctx, a, p, out.Frame); err != nil {
				return out, err
			}
			nav = out.Nav()
			if to, ok := action.NeedsInput(out); ok {
				nav = h.Nav{To: to, Intent: h.IntentTask}
			}
			if a.screen.Snapshot().Gone != nil && nav == (h.Nav{}) {
				nav.Dismiss = true
			}
		}
	}
	if nav.To != "" && !h.ValidPath(nav.To) || nav.Dismiss && nav.Until != "" && !h.ValidPath(nav.Until) {
		return out, errors.New("invalid navigation path")
	}
	if nav.To != "" || nav.Dismiss {
		a.stack = shell.Navigate(a.stack, nav, r.Home)
		return out, r.load(ctx, a)
	}
	return out, nil
}

// Request one snapshot at an explicit point in the schedule. Starting
// without a position avoids waiting for an unrelated future mutation.
func (r *run) stream(ctx context.Context, a *actor, p *h.Page) error {
	done := errors.New("received frame")
	var first *h.Frame
	err := a.client.StreamOpened(ctx, p.Path, "", nil, func(f *h.Frame) error { first = f; return done })
	if errors.Is(err, client.ErrStatic) {
		return r.load(ctx, a)
	}
	if err != nil && !errors.Is(err, done) {
		return err
	}
	if first == nil || first.Page == nil {
		return errors.New("stream did not start with a page")
	}
	if err = a.screen.Apply(ctx, first); err != nil {
		return err
	}
	return r.checkFrame(ctx, a, p, first)
}

func (r *run) checkFrame(ctx context.Context, a *actor, before *h.Page, f *h.Frame) error {
	snap := a.screen.Snapshot()
	if f != nil {
		if problems := server.CheckFrame(r.Catalog, r.Caps, f); len(problems) > 0 {
			return errors.New(problems[0])
		}
		if f.Page != nil || !f.Reload && f.Gone == nil && f.Base == before.Position {
			next, err := frame.ApplyFrame(before, f)
			if err != nil {
				return fmt.Errorf("invalid frame: %w", err)
			}
			if next.Position != f.Position {
				return errors.New("frame position disagrees with page")
			}
			if err = r.validate(next, before.Path); err != nil {
				return err
			}
		}
	}
	if snap.Gone != nil {
		return nil
	}
	if snap.Err != nil {
		return snap.Err
	}
	if err := r.validate(snap.Confirmed, before.Path); err != nil {
		return err
	}
	if r.Fresh && f != nil {
		fresh, err := a.client.Page(ctx, before.Path)
		if err != nil {
			return err
		}
		if err = r.validate(fresh, before.Path); err != nil {
			return err
		}
		if fresh.Position == snap.Confirmed.Position {
			r.report.Coverage.FreshComparisons++
			x, _ := json.Marshal(fresh)
			y, _ := json.Marshal(snap.Confirmed)
			if !bytes.Equal(x, y) {
				return errors.New("frame differs from fresh page at same position")
			}
		} else {
			r.report.Coverage.FreshChanged++
		}
	}
	return nil
}
