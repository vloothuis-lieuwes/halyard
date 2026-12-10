package server

import (
	"reflect"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
)

func autosavePage() *halyard.Page {
	in := func(name string, ro bool) halyard.Block {
		return halyard.Block{ID: "in:" + name, Type: "halyard.input@1", Label: name,
			Props: halyard.Props{"name": name, "readonly": ro}}
	}
	return &halyard.Page{Halyard: halyard.Version, Path: "/t/1", Position: "1",
		Blocks: []halyard.Block{in("title", false), in("status", false), in("id", true)},
		Markup: []halyard.Markup{{ID: "f", Kind: "halyard.form@1", Label: "Task", Start: "in:title", End: "in:id",
			V: map[string]string{"title": "t1", "status": "s1"}}},
		Actions: []halyard.Action{{ID: "save", Kind: halyard.KindSubmit, Label: "Save", Commit: action.CommitChange,
			Touches: []string{"title", "status"}, Form: "f", Scope: halyard.Scope{Level: halyard.LevelMarkup, Target: &halyard.Target{ID: "f"}}}},
	}
}

func TestAutosavePreconditions(t *testing.T) {
	p := autosavePage()
	s := &halyard.Submit{Path: "/t/1", Action: "save", Subject: "f",
		Values: map[string]any{"status": "done"}, Preconditions: map[string]string{"status": "s0"}}
	want := []halyard.Problem{stale("f", "/fields/status", "Changed by someone else.")}
	if got := CheckPreconditions(p, s); !reflect.DeepEqual(got, want) {
		t.Fatalf("form tokens: got %+v, want %+v", got, want)
	}
	s.Preconditions = map[string]string{"status": "s1"}
	if got := CheckPreconditions(p, s); got != nil {
		t.Fatalf("matching form token: got %+v", got)
	}
	a, _ := Check(p, s)
	if a == nil {
		t.Fatal("change not resolved")
	}
	if got := RequirePreconditions(p, a, s); got != nil {
		t.Fatalf("a change needs only its own field: got %+v", got)
	}
	s.Preconditions = nil
	if got := RequirePreconditions(p, a, s); !reflect.DeepEqual(got, []halyard.Problem{missing("f", "/fields/status")}) {
		t.Fatalf("missing own field: got %+v", got)
	}
}
