package explore

import (
	"encoding/json"
	"reflect"
	"testing"

	h "github.com/vloothuis-lieuwes/halyard/go"
)

func TestModelRoutesToUntriedOffer(t *testing.T) {
	a, b := offer{step: Step{Action: "a"}}, offer{step: Step{Action: "b"}}
	m := Model{
		"home": {interaction(a): {"loop": 1}, interaction(b): {"via": 1}},
		"loop": {"repeat": {"home": 1}},
		"via":  {"next": {"end": 1}},
		"end":  {"untried": {}},
	}
	if d := m.distances(); d["home"] != 2 || d["loop"] != 3 {
		t.Fatal(d)
	}
	options := []offer{a, b}
	if got := m.prefer("home", options); len(got) != 1 || got[0].step.Action != "b" {
		t.Fatal(got)
	}
	m["home"][interaction(a)] = map[string]int{}
	if got := m.prefer("home", options); len(got) != 1 || got[0].step.Action != "a" {
		t.Fatal(got)
	}
	if got := m.prefer("home", options[1:]); len(got) != 1 || got[0].step.Action != "b" {
		t.Fatal("disabled offer", got)
	}
}
func TestModelPersistAndReplay(t *testing.T) {
	c := config(fixture{page: func(path string) *h.Page {
		return pageAt(path, pageAction("go", h.KindOpen, "/item"), pageAction("disabled", h.KindSubmit, ""))
	}})
	c.Model = Model{}
	run, err := c.Explore(t.Context(), 42, 1)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(c.Model)
	if err != nil {
		t.Fatal(err)
	}
	var loaded Model
	if err = json.Unmarshal(data, &loaded); err != nil || !reflect.DeepEqual(c.Model, loaded) {
		t.Fatal(err, loaded)
	}
	c.Model = loaded
	next, err := c.Explore(t.Context(), 42, 1)
	if err != nil || next.Trace.Steps[0].Action == run.Trace.Steps[0].Action || next.Trace.Steps[0].Action == "disabled" {
		t.Fatal(err, next)
	}
	replay, err := c.Replay(t.Context(), run.Trace)
	if err != nil || !reflect.DeepEqual(run, replay) {
		t.Fatal(err, replay)
	}
}

func TestDefaultWalkModel(t *testing.T) {
	for _, extend := range []bool{false, true} {
		walk := func(c Config, seed uint64) Trace {
			t.Helper()
			var r Report
			var err error
			if extend {
				r, err = c.Extend(t.Context(), Corpus{"open": {{Action: "open"}}}, seed, 24)
			} else {
				r, err = c.Explore(t.Context(), seed, 24)
			}
			if err != nil {
				t.Fatal(err)
			}
			return r.Trace
		}
		c := campaignApp("clean")
		differs := false
		for seed := range uint64(5) {
			got := walk(c, seed)
			saved := c
			saved.Model = Model{}
			if !reflect.DeepEqual(got, walk(saved, seed)) || len(saved.Model) == 0 {
				t.Fatal("default differs from explicit graph", extend, seed)
			}
			if !reflect.DeepEqual(got, walk(c, seed)) {
				t.Fatal("graph leaked across walks")
			}
			family := c
			family.Guide.FamilyOnly = true
			baseline := walk(family, seed)
			family.Model = Model{}
			if !reflect.DeepEqual(baseline, walk(family, seed)) || len(family.Model) == 0 {
				t.Fatal("graph recording changed family selection")
			}
			differs = differs || !reflect.DeepEqual(got, baseline)
			replay, err := c.Replay(t.Context(), baseline)
			if err != nil || !reflect.DeepEqual(replay.Trace, baseline) {
				t.Fatal("replay changed family trace", err)
			}
		}
		if !differs {
			t.Fatal("no difference between strategies", extend)
		}
	}
}
