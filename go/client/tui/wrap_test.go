package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

func TestWrapRowHangsUnderTheLine(t *testing.T) {
	got := wrapRow("Card\n  Login: password with a code from an authenticator app", 30, 10)
	want := []string{
		"Card",
		"  Login: password with a",
		"    code from an authenticator",
		"    app",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	for _, l := range got {
		if w := ansi.StringWidth(l); w > 30 {
			t.Fatalf("line %q is %d wide", l, w)
		}
	}
	if got := wrapRow("a\nb\nc", 10, 2); len(got) != 2 {
		t.Fatalf("max not kept: %q", got)
	}
	// A word wider than the line is cut, not joined with a space.
	got = wrapRow("  "+strings.Repeat("x", 25), 10, 10)
	if s := strings.ReplaceAll(strings.Join(got, ""), " ", ""); s != strings.Repeat("x", 25) {
		t.Fatalf("long word: %q", got)
	}
}

// A long field of an entry in the list wraps under its own label, not at
// the row's left edge.
func TestListFieldWrapsUnderItsLabel(t *testing.T) {
	e := entry("e", "Access point")
	e.Props = halyard.Props{"fields": []any{map[string]any{"label": "Login", "value": strings.Repeat("password and code ", 8)}}}
	h := newHarness(t, testPage("/p", "P", e), nil)
	screen := ansi.Strip(h.until("Login:"))
	lines := strings.Split(screen, "\n")
	body := func(l string) string { // the page pane, right of the sidebar
		l = strings.TrimRight(l, " │")
		if i := strings.LastIndex(l, "│"); i >= 0 {
			return l[i+len("│"):]
		}
		return l
	}
	for i, l := range lines {
		if !strings.Contains(l, "Login:") {
			continue
		}
		l = body(l)
		lead := len(l) - len(strings.TrimLeft(l, " ▌"))
		next := body(lines[i+1])
		if nlead := len(next) - len(strings.TrimLeft(next, " ▌")); nlead != lead+2 || !strings.Contains(next, "password") {
			t.Fatalf("continuation not two cells in:\n%s\n%s", l, next)
		}
		return
	}
	t.Fatal("no Login line")
}
