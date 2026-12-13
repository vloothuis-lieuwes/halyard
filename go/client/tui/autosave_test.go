package tui

import (
	"maps"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

// autosavePage has a form with an autosave action and one other button.
func autosavePage() *halyard.Page {
	return &halyard.Page{
		Halyard: halyard.Version, Path: "/task", Title: "Task", Position: "1",
		Blocks: []halyard.Block{{ID: "a", Type: baseline.TypeEntryV1, Label: "Alpha"},
			inputBlock("t", "Title", halyard.Props{"name": "t", "value": "old", "pattern": "[a-zX]+"}),
			inputBlock("n", "Note", halyard.Props{"name": "n", "value": "x"}),
			inputBlock("d", "Done", halyard.Props{"name": "d", "input": "boolean"})},
		Markup: []halyard.Markup{{ID: "f", Kind: "halyard.form@1", Label: "Details", Start: "t", End: "d",
			V: map[string]string{"t": "7a", "n": "3c", "d": "9"}}},
		Actions: []halyard.Action{
			{ID: "save", Label: "Save", Kind: halyard.KindSubmit, Commit: action.CommitChange,
				Touches: []string{"t", "n", "d"}, Form: "f", Scope: formScope("f")},
			{ID: "archive", Label: "Archive", Kind: halyard.KindSubmit, Form: "f", Scope: formScope("f")},
		},
	}
}

type submits struct {
	mu  sync.Mutex
	got []halyard.Submit
}

func (s *submits) add(x *halyard.Submit) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = append(s.got, *x)
}

func (s *submits) all() []halyard.Submit {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]halyard.Submit(nil), s.got...)
}

// newAutosave opens autosavePage with the box at the Title input. answer
// gives the outcome of each submit; nil stores it.
func newAutosave(t *testing.T, answer func(*halyard.Submit) *halyard.Outcome) (*harness, *submits) {
	t.Helper()
	s := &submits{}
	h := newHarness(t, autosavePage(), func(x *halyard.Submit) *halyard.Outcome {
		s.add(x)
		if answer != nil {
			return answer(x)
		}
		return &halyard.Outcome{Outcome: halyard.Stored, Frame: &halyard.Frame{Position: "1", Reload: true}}
	})
	screen := h.until("Alpha")
	if !strings.Contains(screen, "[ Archive ]") || strings.Contains(screen, "[ Save ]") {
		t.Fatalf("want the Archive button and no Save button:\n%s", screen)
	}
	// Alpha has no action and the form header only the form's: the
	// cursor starts on Title.
	h.key("enter")
	h.until("esc undo or close")
	return h, s
}

// settle feeds messages to the model for a while.
func (h *harness) settle() {
	deadline := time.After(300 * time.Millisecond)
	for {
		select {
		case msg := <-h.msgs:
			_, cmd := h.m.Update(msg)
			h.run(cmd)
		case <-deadline:
			return
		}
	}
}

func TestAutosaveLeavingSendsOneValue(t *testing.T) {
	h, s := newAutosave(t, nil)
	fd := h.m.top().fields["t"]
	h.key("X")
	h.key("tab")
	h.feedUntil(func() bool { return len(s.all()) == 1 && fd.pending == 0 })
	h.settle()
	got := s.all()
	if len(got) != 1 {
		t.Fatalf("%d submits, want 1", len(got))
	}
	if got[0].Action != "save" || got[0].Subject != "f" || !maps.Equal(got[0].Values, map[string]any{"t": "oldX"}) ||
		!maps.Equal(got[0].Preconditions, map[string]string{"t": "7a"}) {
		t.Fatalf("submit %+v, want only t and its token", got[0])
	}
	if h.m.form == nil {
		t.Fatal("the box closed")
	}
	if screen := h.m.render(); strings.Contains(screen, "saved") || strings.Contains(screen, "saving") {
		t.Fatalf("a stored change shows a save state:\n%s", screen)
	}
}

// A change that waits long shows that it is being saved, until the answer.
func TestAutosaveSlowShowsSaving(t *testing.T) {
	defer func(d time.Duration) { slowSave = d }(slowSave)
	slowSave = 50 * time.Millisecond
	gate := make(chan struct{})
	h, _ := newAutosave(t, func(*halyard.Submit) *halyard.Outcome {
		<-gate
		return &halyard.Outcome{Outcome: halyard.Stored, Frame: &halyard.Frame{Position: "1", Reload: true}}
	})
	fd := h.m.top().fields["t"]
	h.key("X")
	h.key("tab")
	if strings.Contains(h.m.render(), "saving") {
		t.Fatal("saving shows at once")
	}
	h.until("saving")
	close(gate)
	h.feedUntil(func() bool { return fd.pending == 0 })
	if strings.Contains(h.m.render(), "saving") {
		t.Fatal("saving stays after the answer")
	}
}

func TestAutosaveLeavingUnchangedSendsNothing(t *testing.T) {
	h, s := newAutosave(t, nil)
	h.key("tab")
	h.key("tab")
	// Typed and typed back: the value equals the page's.
	h.key("y")
	h.m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	h.key("tab")
	h.settle()
	if got := s.all(); len(got) != 0 {
		t.Fatalf("submits %+v, want none", got)
	}
}

func TestAutosaveEnterThenLeaveSendsOnce(t *testing.T) {
	h, s := newAutosave(t, nil)
	fd := h.m.top().fields["t"]
	h.key("X")
	h.key("enter")
	h.key("tab")
	h.feedUntil(func() bool { return len(s.all()) == 1 && fd.pending == 0 })
	h.m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	h.key("tab")
	h.settle()
	if got := s.all(); len(got) != 1 {
		t.Fatalf("%d submits, want 1", len(got))
	}
}

func TestAutosaveToggleSendsAtOnce(t *testing.T) {
	h, s := newAutosave(t, nil)
	fd := h.m.top().fields["d"]
	h.key("tab")
	h.key("tab")
	h.key("space")
	h.feedUntil(func() bool { return len(s.all()) == 1 && fd.pending == 0 })
	got := s.all()
	if len(got) != 1 || !maps.Equal(got[0].Values, map[string]any{"d": true}) || !maps.Equal(got[0].Preconditions, map[string]string{"d": "9"}) {
		t.Fatalf("submits %+v, want d alone", got)
	}
}

func TestAutosaveEscDropsDraft(t *testing.T) {
	h, s := newAutosave(t, nil)
	fd := h.m.top().fields["t"]
	h.key("X")
	h.key("esc")
	if h.m.form == nil {
		t.Fatal("the first esc closed the box")
	}
	if v := fd.text.Value(); v != "old" {
		t.Fatalf("value %q after esc, want old", v)
	}
	h.key("esc")
	if h.m.form != nil {
		t.Fatal("the second esc left the box open")
	}
	h.settle()
	if got := s.all(); len(got) != 0 {
		t.Fatalf("submits %+v, want none", got)
	}
}

func TestAutosaveRefusalKeepsDraft(t *testing.T) {
	h, _ := newAutosave(t, func(*halyard.Submit) *halyard.Outcome {
		return &halyard.Outcome{Outcome: halyard.Refused,
			Refused: []halyard.Problem{{Code: halyard.CodeInvalid, Path: "/values/t", Detail: "Too plain"}}}
	})
	fd := h.m.top().fields["t"]
	h.key("X")
	h.key("tab")
	h.feedUntil(func() bool { return fd.save == saveFailed })
	if v := fd.text.Value(); v != "oldX" {
		t.Fatalf("draft %q, want oldX", v)
	}
	screen := h.until("Too plain")
	if !strings.Contains(screen, "not saved") {
		t.Fatalf("no failed state:\n%s", screen)
	}
}

func TestAutosaveHintKeepsDraftUnsent(t *testing.T) {
	h, s := newAutosave(t, nil)
	h.key("Y") // breaks the pattern
	h.key("tab")
	h.settle()
	if got := s.all(); len(got) != 0 {
		t.Fatalf("submits %+v, want none", got)
	}
	pv := h.m.top()
	if fd := pv.fields["t"]; fd.err == "" || !fd.unsent {
		t.Fatalf("problem %q unsent %v", fd.err, fd.unsent)
	}
	if !pv.hasUnsaved() || !h.m.form.dirty() {
		t.Fatal("an unsent draft does not count as unsaved")
	}
}
