package explore

import (
	"errors"
	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
	"testing"
)

func TestFormProblems(t *testing.T) {
	p := pageAt("/", pageAction("save", h.KindSubmit, ""))
	p.Actions[0].Form = "form"
	p.Blocks = []h.Block{{ID: "q", Label: "Points", Type: baseline.TypeInputV1, Props: h.Props{"name": "p:points", "input": "text"}}}
	p.Markup = []h.Markup{{ID: "form", Label: "Edit", Kind: baseline.TypeFormV1, Start: "q", End: "q"}}
	e := Event{Before: p, Step: Step{Action: "save"}, Outcome: &h.Outcome{Outcome: h.Refused}}
	check := func(path string) error {
		e.Outcome.Refused = []h.Problem{{Path: path, Code: "stale"}}
		return FormProblems().Check(t.Context(), e)
	}
	for _, path := range []string{"/fields/points", "/fields/p:points", "/values/missing", "/values/p:points/x"} {
		if err := check(path); err == nil || errors.Is(err, ErrSkip) {
			t.Fatal(path, err)
		}
	}
	if err := check("/values/p:points"); err != nil {
		t.Fatal(err)
	}
	if err := check(""); !errors.Is(err, ErrSkip) {
		t.Fatal(err)
	}
	p.Actions[0].Commit = action.CommitChange
	if err := check("/fields/p:points"); err != nil {
		t.Fatal(err)
	}
	p.Blocks[0].Props["name"] = "a~/b"
	if err := check("/values/a~0~1b"); err != nil {
		t.Fatal(err)
	}
	p.Actions[0].Form = ""
	if err := check("/values/unknown"); !errors.Is(err, ErrSkip) {
		t.Fatal(err)
	}
}
