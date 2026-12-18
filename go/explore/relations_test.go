package explore

import (
	"context"
	"errors"
	"strconv"
	"testing"

	h "github.com/vloothuis-lieuwes/halyard/go"
)

func TestRelations(t *testing.T) {
	var a, b int
	var defect string
	f := fixture{page: func(path string) *h.Page {
		return pageAt(path, pageAction("enable", h.KindSubmit, ""), pageAction("disable", h.KindSubmit, ""), pageAction("alias", h.KindSubmit, ""), pageAction("other", h.KindSubmit, ""))
	}, submit: func(s *h.Submit) *h.Outcome {
		switch s.Action {
		case "enable":
			if defect == "repeat" {
				a++
			} else {
				a = 1
			}
		case "disable":
			if defect != "undo" {
				a = 0
			}
		case "alias":
			if defect != "equivalent" {
				a = 1
			}
		case "other":
			b = 1
			if defect == "swap" {
				a = 0
			}
		}
		return &h.Outcome{Outcome: h.Stored}
	}}
	c := config(f)
	c.Write = true
	c.Reset = func(context.Context) error { a, b = 0, 0; return nil }
	facts := func(context.Context, Event) (map[string]string, error) {
		return map[string]string{"a": strconv.Itoa(a), "b": strconv.Itoa(b)}, nil
	}
	trace := Trace{Steps: []Step{{Action: "enable", Result: h.Stored}, {Action: "other", Result: h.Stored}}}
	rules := []Relation{{"refresh", "enable", ""}, {"repeat", "enable", ""}, {"undo", "enable", "disable"}, {"equivalent", "enable", "alias"}, {"swap", "enable", "other"}}
	rep, err := c.CheckRelations(t.Context(), trace, rules, facts)
	if err != nil || rep.Passed != 5 {
		t.Fatal(rep, err)
	}
	for _, rule := range rules[1:] {
		defect = rule.Kind
		rep, err := c.CheckRelations(t.Context(), trace, []Relation{rule}, facts)
		if !errors.Is(err, ErrDifference) || rep.Failure == nil || rep.Failure.Kind != defect {
			t.Fatal(rule, rep, err)
		}
	}
	if trace.Steps[0].Action != "enable" || trace.Steps[0].Result != h.Stored {
		t.Fatal(trace)
	}
	c.Write = false
	rep, err = c.CheckRelations(t.Context(), trace, rules, facts)
	if !errors.Is(err, ErrDiverged) || rep.Diverged != 5 || rep.Passed != 0 {
		t.Fatal(rep, err)
	}
}
