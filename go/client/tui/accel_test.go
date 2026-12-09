package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

func accels(items []menuItem) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.accel)
	}
	return out
}

func TestPickAccels(t *testing.T) {
	items := []menuItem{
		{label: "Add task"},              // a
		{label: "Archive"},               // first letter taken: r
		{label: "Join"},                  // j is a menu key: o
		{label: "Keep"},                  // k is a menu key: e
		{label: "Quit early"},            // q is a menu key: e taken, so u
		{label: "Delete", decline: true}, // danger: none
		{label: "Share", key: "s"},       // server key: none, and s is taken
		{label: "Sort", key: "ctrl+s"},   // a key that is not a letter: none
		{label: "Send mail"},             // s taken: m
		{label: "Nested", nested: true},  // nested: none
		{label: "123"},                   // no letter: first free, b
	}
	pickAccels(items)
	want := []string{"a", "r", "o", "e", "u", "", "", "", "m", "", "b"}
	if got := accels(items); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("accels %v, want %v", got, want)
	}
	if items[0].accelAt != 0 || items[1].accelAt != 1 || items[8].accelAt != 5 || items[10].accelAt != -1 {
		t.Fatalf("positions %d %d %d %d", items[0].accelAt, items[1].accelAt, items[8].accelAt, items[10].accelAt)
	}
	// The same items give the same letters again.
	again := append([]menuItem(nil), items...)
	pickAccels(again)
	if strings.Join(accels(again), ",") != strings.Join(want, ",") {
		t.Fatalf("not stable: %v", accels(again))
	}
}

func TestPickAccelsRunsOut(t *testing.T) {
	var items []menuItem
	for range 30 {
		items = append(items, menuItem{label: "x"})
	}
	pickAccels(items)
	seen := map[string]bool{}
	for i, it := range items {
		if i < 23 && it.accel == "" || i >= 23 && it.accel != "" {
			t.Fatalf("item %d accel %q", i, it.accel)
		}
		if it.accel != "" && seen[it.accel] {
			t.Fatalf("%q twice", it.accel)
		}
		seen[it.accel] = true
	}
}

func TestAccelLabel(t *testing.T) {
	plain := lipgloss.NewStyle()
	if s, ok := accelLabel("Add task", 4, 20, plain); !ok || ansi.Strip(s) != "Add task" {
		t.Fatalf("%q %v", s, ok)
	}
	// Cut before the letter: not shown.
	if _, ok := accelLabel("Add a long task", 12, 8, plain); ok {
		t.Fatal("letter shown after the cut")
	}
	// The letter where the ellipsis goes: not shown.
	if _, ok := accelLabel("Abcdefgh", 4, 5, plain); ok {
		t.Fatal("letter shown under the ellipsis")
	}
}

// accelPage has a main page action without a key, a keyed one and a
// danger one.
func accelPage() *halyard.Page {
	page := testPage("/p", "P", entry("e", "Entry"))
	page.Actions = append(page.Actions,
		halyard.Action{ID: "add", Label: "Add task", Weight: "main", Kind: halyard.KindSubmit, Scope: halyard.Scope{Level: halyard.LevelPage}},
		halyard.Action{ID: "exp", Label: "Export", Key: "x", Weight: "main", Kind: halyard.KindSubmit, Scope: halyard.Scope{Level: halyard.LevelPage}},
		halyard.Action{ID: "wipe", Label: "Wipe all", Weight: "danger", Kind: halyard.KindSubmit, Scope: halyard.Scope{Level: halyard.LevelPage}},
	)
	return page
}

func TestAccelRunsPageAction(t *testing.T) {
	var got []string
	h := newHarness(t, accelPage(), func(s *halyard.Submit) *halyard.Outcome {
		got = append(got, s.Action)
		return &halyard.Outcome{Outcome: halyard.Stored}
	})
	h.until("Entry")
	// The toolbar shows the chord.
	if head := plain(h.m.render()); !strings.Contains(head, "p·a Add task") {
		t.Fatalf("toolbar lacks the chord:\n%s", head)
	}
	h.key("p")
	if h.m.menu == nil {
		t.Fatal("no page menu")
	}
	// The danger action has no letter.
	for _, it := range h.m.menu.items {
		if it.decline && it.accel != "" {
			t.Fatalf("danger item %q has accel %q", it.label, it.accel)
		}
	}
	h.key("a")
	if h.m.menu != nil {
		t.Fatal("menu still open")
	}
	h.wait(func() bool { return len(got) == 1 })
	if got[0] != "add" {
		t.Fatalf("ran %v", got)
	}
}

// While the menu filters, letters type into the filter.
func TestAccelOffWhileFiltering(t *testing.T) {
	h := newHarness(t, accelPage(), func(*halyard.Submit) *halyard.Outcome {
		t.Error("an action ran")
		return &halyard.Outcome{Outcome: halyard.Stored}
	})
	h.until("Entry")
	h.key("p")
	h.key("/")
	h.key("a")
	if h.m.menu == nil || h.m.menu.query != "a" {
		t.Fatalf("menu %v", h.m.menu)
	}
	if strings.Contains(h.m.menu.view(60), "\x1b[4") {
		t.Fatal("letters still underlined while filtering")
	}
}

// A confirmation menu has no accelerators.
func TestConfirmMenuHasNoAccels(t *testing.T) {
	m := &model{}
	mn := &menu{title: "Discard changes?", items: []menuItem{{label: "Discard", run: func(*model) tea.Cmd {
		t.Error("discarded")
		return nil
	}}}}
	if done, _ := mn.update(m, tea.KeyPressMsg{Code: 'd', Text: "d"}); done {
		t.Fatal("d closed the menu")
	}
}
