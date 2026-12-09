package tui

import (
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// tickLens is a testLens that controls the action tick itself, as a lens
// with checkboxes does.
type tickLens struct{ testLens }

func (*tickLens) Controls(a *halyard.Action, subject string) bool {
	return a.ID == "tick" && subject == "a"
}

// An action the lens controls stays out of the app's menus and the e
// fallback: with the tick left out, e runs the one edit there is.
func TestLensControlledActionsLeftOut(t *testing.T) {
	a := entry("a", "Alpha")
	a.Class = "body"
	p := testPage("/p", "P", a)
	p.Classes = map[string]halyard.Class{"body": {Actions: []string{"tick", "edit"}}}
	p.Lens = "t.strip@1"
	submit := func(id, label string) halyard.Action {
		return halyard.Action{ID: id, Kind: halyard.KindSubmit, Label: label, Touches: []string{"content"},
			Scope: halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{ID: "a"}}}
	}
	p.Actions = []halyard.Action{submit("tick", "Tick"), submit("edit", "Edit text")}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	r := NewRenderers()
	r.Vocabulary(testManifest)
	Lens(r, "t.strip@1", func(*halyard.Page) bool { return true }, func(env LensEnv) LensView {
		return &tickLens{testLens{env: env}}
	})
	h := newMulti(t, s, r)
	h.until("LENS {Alpha}")
	pv := h.m.top()
	sel, _ := pv.selected()
	for _, a := range pv.actionsOf(sel) {
		if a.ID == "tick" {
			t.Fatal("the menu offers the action the lens controls")
		}
	}
	h.key("e")
	if h.m.menu != nil {
		t.Fatalf("e opened a menu: %q", h.m.menu.title)
	}
	h.wait(func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.submits) > 0 })
	s.mu.Lock()
	defer s.mu.Unlock()
	if got := s.submits[0].Action; got != "edit" {
		t.Fatalf("e sent %q, want edit", got)
	}
}
