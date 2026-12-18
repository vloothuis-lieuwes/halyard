package explore

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

func TestScore(t *testing.T) {
	for _, mode := range []string{"clean", "failed control", "unstable", "unexpected", "diverged", "setup", "survived"} {
		calls := 0
		ds, err := Score(t.Context(), "control", []Mutation{{"bad", "property/saved"}}, func(_ context.Context, b string) (Report, error) {
			calls++
			if b == "control" && mode != "failed control" || mode == "unstable" && calls == 3 || mode == "survived" {
				return Report{}, nil
			}
			if mode == "setup" {
				return Report{}, errors.New("reset")
			}
			if mode == "diverged" {
				return Report{Failure: "property/saved"}, ErrDiverged
			}
			if mode == "unexpected" {
				return Report{Failure: "other"}, ErrDifference
			}
			return Report{Failure: "property/saved"}, ErrDifference
		})
		if mode == "clean" || mode == "survived" {
			if err != nil || len(ds) != 1 || (ds[0].Failure == "") != (mode == "survived") {
				t.Fatal(mode, ds, err)
			}
		} else if err == nil {
			t.Fatal(mode)
		}
	}
}

func TestHarvest(t *testing.T) {
	value := ""
	fixed := false
	f := fixture{page: func(path string) *h.Page {
		p := pageAt(path, pageAction("save", h.KindSubmit, ""))
		p.Actions[0].Form = "edit"
		p.Blocks = []h.Block{{ID: "name", Label: "Name", Type: baseline.TypeInputV1, Props: h.Props{"name": "name", "input": "text", "value": value}}}
		p.Markup = []h.Markup{{ID: "edit", Label: "Edit", Kind: baseline.TypeFormV1, Start: "name", End: "name"}}
		return p
	}, submit: func(s *h.Submit) *h.Outcome {
		if fixed {
			value = s.Values["name"].(string)
		}
		return &h.Outcome{Outcome: h.Stored}
	}}
	c := config(f)
	c.Write = true
	c.Reset = func(context.Context) error { value = "old"; return nil }
	c.Properties = func() []Property { return []Property{StoredInputs("save")} }
	r, err := c.Replay(t.Context(), Trace{Steps: []Step{{Op: "refresh"}, {Action: "save", Subject: "edit", Values: h.SubmitValues{"name": "changed"}}}})
	if !errors.Is(err, ErrDifference) {
		t.Fatal(err)
	}
	reg, err := c.Harvest(t.Context(), r)
	if err != nil || len(reg.Trace.Steps) != 1 {
		t.Fatal(reg, err)
	}
	data, _ := json.Marshal(reg)
	var test Regression
	if err = json.Unmarshal(data, &test); err != nil {
		t.Fatal(err)
	}
	if _, err = test.Check(t.Context(), c); !errors.Is(err, ErrDifference) {
		t.Fatal(err)
	}
	fixed = true
	if _, err = test.Check(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	test.Trace.Steps = append(test.Trace.Steps, Step{Op: "refresh"})
	if _, err = test.Check(t.Context(), c); err == nil || !strings.Contains(err.Error(), "skipped") {
		t.Fatal(err)
	}
}
