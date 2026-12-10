package session

import (
	"context"
	"maps"
	"slices"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
)

func detail(title, status string) *halyard.Page {
	in := func(name string) halyard.Block {
		return halyard.Block{ID: "in:" + name, Type: "halyard.input@1", Label: name, Props: halyard.Props{"name": name}}
	}
	return &halyard.Page{
		Halyard: halyard.Version, Path: "/t/1", Title: "Task", Position: "1",
		Blocks: []halyard.Block{in("title"), in("status")},
		Markup: []halyard.Markup{{ID: "f", Kind: "halyard.form@1", Label: "Task", Start: "in:title", End: "in:status",
			V: map[string]string{"title": title, "status": status}}},
		Actions: []halyard.Action{{ID: "save", Kind: halyard.KindSubmit, Label: "Save", Commit: action.CommitChange,
			Touches: []string{"title", "status"}, Form: "f", Scope: halyard.Scope{Level: halyard.LevelMarkup, Target: &halyard.Target{ID: "f"}}}},
	}
}

// formFrame is an outcome frame whose form shows tokens title and status.
func formFrame(title, status string) *halyard.Frame {
	return &halyard.Frame{Base: "1", Position: "2", Patch: &halyard.Patch{Markup: []halyard.Markup{detail(title, status).Markup[0]}}}
}

// autosaveRun starts a change of each value in order, the first held until
// its answer is given, and returns what was sent.
func autosaveRun(t *testing.T, first *halyard.Outcome, values ...map[string]any) []halyard.Submit {
	t.Helper()
	release := make(chan struct{})
	f := &fake{pages: []*halyard.Page{detail("t1", "s1")}}
	n := 0
	f.submit = func(*halyard.Submit) (*halyard.Outcome, error) {
		f.mu.Lock()
		n++
		k := n
		f.mu.Unlock()
		if k == 1 {
			<-release
			return first, nil
		}
		return &halyard.Outcome{Outcome: halyard.Stored}, nil
	}
	s := New(NewQueue(f, QueueOptions{}), "/t/1", Options{})
	ctx := context.Background()
	if err := s.Load(ctx); err != nil {
		t.Fatal(err)
	}
	a := &s.Snapshot().Page.Actions[0]
	done := make(chan struct{}, len(values))
	for i, v := range values {
		go func() {
			_, _ = s.Submit(ctx, a, Performance{Subject: "f", Values: v})
			done <- struct{}{}
		}()
		waitFor(t, func() bool { return s.Snapshot().Pending == i+1 })
	}
	close(release)
	for range values {
		<-done
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.sent)
}

func TestAutosaveSendsOnlyItsPrecondition(t *testing.T) {
	sent := autosaveRun(t, &halyard.Outcome{Outcome: halyard.Stored}, map[string]any{"status": "done"})
	if !maps.Equal(sent[0].Preconditions, map[string]string{"status": "s1"}) {
		t.Fatalf("preconditions %v", sent[0].Preconditions)
	}
}

func TestAutosaveRefusalKeepsOtherInputs(t *testing.T) {
	refused := &halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{{Code: halyard.CodeInvalid, Path: "/values/title"}}}
	sent := autosaveRun(t, refused, map[string]any{"title": "b"}, map[string]any{"status": "done"})
	if len(sent) != 2 || !slices.Equal(slices.Collect(maps.Keys(sent[1].Values)), []string{"status"}) {
		t.Fatalf("sent %+v", sent)
	}
}

func TestAutosaveTakesNoTokenFromAnotherInput(t *testing.T) {
	stored := &halyard.Outcome{Outcome: halyard.Stored, Frame: formFrame("t9", "s2")}
	sent := autosaveRun(t, stored, map[string]any{"status": "done"}, map[string]any{"title": "b"})
	if !maps.Equal(sent[1].Preconditions, map[string]string{"title": "t1"}) {
		t.Fatalf("absorbed a token: %v", sent[1].Preconditions)
	}
}

func TestAutosaveTakesTokenFromSameInput(t *testing.T) {
	stored := &halyard.Outcome{Outcome: halyard.Stored, Frame: formFrame("t9", "s2")}
	sent := autosaveRun(t, stored, map[string]any{"status": "done"}, map[string]any{"status": "open"})
	if !maps.Equal(sent[1].Preconditions, map[string]string{"status": "s2"}) {
		t.Fatalf("preconditions %v", sent[1].Preconditions)
	}
}
