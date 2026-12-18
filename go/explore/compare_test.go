package explore

import (
	"context"
	"errors"
	h "github.com/vloothuis-lieuwes/halyard/go"
	"testing"
)

func TestCompareIndependentEdit(t *testing.T) {
	var title, link string
	var resets int
	var loseLink bool
	f := fixture{page: func(path string) *h.Page {
		p := pageAt(path, pageAction("rename", h.KindSubmit, ""), pageAction("link", h.KindSubmit, ""))
		p.Title = title
		p.Blocks = []h.Block{{ID: "link", Label: link, Type: "halyard.entry@1"}}
		return p
	}, submit: func(s *h.Submit) *h.Outcome {
		if s.Action == "link" {
			link = "new"
		} else {
			title = "updated"
			if loseLink {
				link = "old"
			}
		}
		return &h.Outcome{Outcome: h.Stored}
	}}
	c := config(f)
	c.Write = true
	c.Clients = append(c.Clients, f)
	c.Reset = func(context.Context) error { resets++; title = "original"; link = "old"; return nil }
	control := Trace{Steps: []Step{{Action: "link", Result: "stored"}}}
	variant := control.Insert(1, Step{Op: "refresh", Actor: 1}, Step{Action: "rename", Actor: 1})
	facts := func(ctx context.Context, e Event) (map[string]string, error) {
		p, err := e.Client.Page(ctx, "/")
		if err != nil {
			return nil, err
		}
		return map[string]string{"link": p.Blocks[0].Label}, nil
	}
	reports, err := c.Compare(t.Context(), control, variant, facts)
	if err != nil || resets != 2 || title != "updated" || len(reports[0].Trace.Steps) != 1 || len(reports[1].Trace.Steps) != 3 {
		t.Fatal(err, resets, reports)
	}
	loseLink = true
	if _, err = c.Compare(t.Context(), control, variant, facts); !errors.Is(err, ErrDifference) {
		t.Fatal(err)
	}
	c.Write = false
	if _, err = c.Compare(t.Context(), control, variant, facts); !errors.Is(err, ErrDiverged) {
		t.Fatal(err)
	}
	c.Reset = nil
	if _, err = c.Compare(t.Context(), control, variant, facts); err == nil {
		t.Fatal("missing reset")
	}
}

func TestCompareRefresh(t *testing.T) {
	c := config(fixture{page: func(path string) *h.Page { return pageAt(path, pageAction("open", h.KindOpen, "/item")) }})
	c.Reset = func(context.Context) error { return nil }
	trace := Trace{Steps: []Step{{Action: "open"}}}
	variant := trace.Insert(0, Step{Op: "refresh"})
	if trace.Steps[0].Action != "open" {
		t.Fatal("mutated control")
	}
	facts := func(_ context.Context, e Event) (map[string]string, error) {
		return map[string]string{"path": e.After.Path}, nil
	}
	if _, err := c.Compare(t.Context(), trace, variant, facts); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Compare(t.Context(), trace, variant, func(context.Context, Event) (map[string]string, error) { return nil, nil }); err == nil {
		t.Fatal("vacuous comparison")
	}
}
