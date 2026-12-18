package explore

import (
	"context"
	"errors"
	h "github.com/vloothuis-lieuwes/halyard/go"
	"strings"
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

func TestGeneratedPairs(t *testing.T) {
	trace := Trace{Seed: 7, Steps: []Step{
		{Action: "link", Result: h.Stored},
		{Actor: 1, Action: "rename", Result: h.Stored, Focus: "id"},
		{Actor: 0, Op: "refresh", Result: "navigate"},
		{Actor: 0, Action: "rename", Result: h.Stored},
		{Actor: 1, Action: "rename", Result: "refused/stale"},
	}}
	var kinds []string
	for p := range trace.Pairs() {
		kinds = append(kinds, p.Kind)
		a, b := p.Control.Steps, p.Variant.Steps
		if p.Control.Seed != 7 || p.Variant.Seed != 7 {
			t.Fatal(p)
		}
		switch p.Kind {
		case "refresh":
			if a[p.Index].Actor != 1 || a[p.Index].Op != "refresh" || a[p.Index+1].Result != h.Stored || len(b) != p.Index+1 {
				t.Fatal(p)
			}
		case "swap":
			if b[0].Actor != 1 || b[1].Actor != 0 {
				t.Fatal(p)
			}
		case "repeat":
			if b[p.Index+1].Focus != "" || b[p.Index+1].Result != "" || b[p.Index+1].Action != a[p.Index].Action {
				t.Fatal(p)
			}
		}
	}
	if strings.Join(kinds, ",") != "repeat,refresh,swap,repeat,repeat,refresh" || trace.Steps[4].Result != "refused/stale" {
		t.Fatal(kinds)
	}
}

func TestGeneratedRefreshFindsLostWrite(t *testing.T) {
	var saved string
	f := fixture{page: func(path string) *h.Page {
		p := pageAt(path, pageAction("link", h.KindSubmit, ""), pageAction("rename", h.KindSubmit, ""))
		p.Position = saved
		return p
	}, submit: func(s *h.Submit) *h.Outcome {
		if s.Action == "link" {
			saved = "new"
		} else {
			saved = s.Position
		}
		return &h.Outcome{Outcome: h.Stored}
	}}
	c := config(f)
	c.Clients = append(c.Clients, f)
	c.Write = true
	c.Reset = func(context.Context) error { saved = "old"; return nil }
	trace := Trace{Steps: []Step{{Action: "link", Result: h.Stored}, {Actor: 1, Action: "rename", Result: h.Stored}}}
	for p := range trace.Pairs() {
		if p.Kind != "refresh" {
			continue
		}
		_, err := c.Compare(t.Context(), p.Control, p.Variant, func(context.Context, Event) (map[string]string, error) { return map[string]string{"link": saved}, nil })
		if !errors.Is(err, ErrDifference) {
			t.Fatal(err)
		}
		return
	}
	t.Fatal("missing refresh pair")
}
