package explore

import (
	"context"
	"reflect"
	"testing"

	h "github.com/vloothuis-lieuwes/halyard/go"
)

func TestAdaptiveCycle(t *testing.T) {
	c := config(fixture{page: func(path string) *h.Page { return pageAt(path, pageAction("write", h.KindSubmit, "")) }})
	c.Guide.Adaptive = true
	got, err := c.Explore(t.Context(), 42, 1+3*plateau)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"graph": 1 + plateau, "directed": plateau, "family": plateau}
	if !reflect.DeepEqual(got.Coverage.Policies, want) {
		t.Fatal(got.Coverage.Policies)
	}
	for _, s := range got.Trace.Steps {
		if s.Op != "refresh" {
			t.Fatal(s)
		}
	}
	replay, err := c.Replay(t.Context(), got.Trace)
	if err != nil || replay.Coverage.Policies != nil {
		t.Fatal(err, replay.Coverage.Policies)
	}
	samples := 0
	c.Feedback = func(context.Context) ([]string, error) {
		samples++
		if samples >= 3+plateau {
			return []string{"new"}, nil
		}
		return nil, nil
	}
	r, err := c.Explore(t.Context(), 42, 3+plateau)
	if err != nil || r.Coverage.Policies["directed"] != 1 || r.Coverage.Policies["graph"] != 2+plateau {
		t.Fatal(err, r.Coverage.Policies)
	}
	c.Guide.FamilyOnly = true
	if _, err = c.Explore(t.Context(), 42, 1); err == nil {
		t.Fatal("conflicting policies")
	}
}

func TestAdaptiveRareRoute(t *testing.T) {
	common := offer{step: Step{Action: "common"}}
	via := offer{step: Step{Action: "via"}}
	rare := offer{step: Step{Action: "rare"}}
	m := Model{
		"0 home": {interaction(common): {"0 home": 4}, interaction(via): {"0 next": 3}},
		"0 next": {interaction(rare): {"0 home": 1}, interaction(common): {"0 home": 2}},
		"1 home": {interaction(rare): {"1 home": 99}},
	}
	if got := m.rareActions("0 home", []offer{common, via}); len(got) != 1 || got[0].step.Action != "via" {
		t.Fatal(got)
	}
	if got := m.rareActions("0 next", []offer{common, rare}); len(got) != 1 || got[0].step.Action != "rare" {
		t.Fatal(got)
	}
	if got := m.rareActions("0 next", []offer{common}); len(got) != 1 || got[0].step.Action != "common" {
		t.Fatal("used unavailable action")
	}
}
