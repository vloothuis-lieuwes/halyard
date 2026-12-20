package explore

import (
	"encoding/json"
	"errors"
	h "github.com/vloothuis-lieuwes/halyard/go"
	"strings"
	"testing"
)

func TestLearnCheck(t *testing.T) {
	m := Invariants{}
	e := Event{Step: Step{Op: "refresh", Result: "navigate"}, Before: pageAt("/private"), After: pageAt("/private")}
	for i := range 3 {
		if i == 2 {
			e.After.Title = "secret"
		}
		if err := m.Learn().Check(t.Context(), e); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := json.Marshal(m)
	if strings.Contains(string(data), "secret") || strings.Contains(string(data), "private") {
		t.Fatal(string(data))
	}
	if err := m.Check(4).Check(t.Context(), e); !errors.Is(err, ErrSkip) {
		t.Fatal(err)
	}
	if err := m.Check(3).Check(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	e.After.Path = "/lost"
	if err := m.Check(3).Check(t.Context(), e); err == nil || !strings.Contains(err.Error(), "same path") {
		t.Fatal(err)
	}
	e.After = pageAt("/private", pageAction("new", h.KindOpen, "/"))
	if err := m.Check(3).Check(t.Context(), e); err == nil || !strings.Contains(err.Error(), "destination") {
		t.Fatal(err)
	}
	if err := m.Learn().Check(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	if err := m.Check(3).Check(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	e.Step.Op = "back"
	if err := m.Learn().Check(t.Context(), e); !errors.Is(err, ErrSkip) {
		t.Fatal(err)
	}
	e.Step.Op = "refresh"
	e.Outcome = &h.Outcome{Outcome: h.Refused}
	if err := m.Check(3).Check(t.Context(), e); !errors.Is(err, ErrSkip) {
		t.Fatal(err)
	}
}

func TestQueryLayoutChanges(t *testing.T) {
	query := pageAction("filter", h.KindOpen, "/results")
	query.Form = "search"
	e := Event{Step: Step{Action: "filter", Result: "navigate"}, Before: pageAt("/", query), After: pageAt("/results")}
	rules := Invariants{}
	if err := rules.Learn().Check(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	e.After.Blocks = []h.Block{{ID: "one", Type: "halyard.entry@1"}}
	if err := rules.Check(1).Check(t.Context(), e); err != nil {
		t.Fatal(err)
	}
}
