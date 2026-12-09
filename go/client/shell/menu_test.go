package shell

import (
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
)

func TestCurrentEntry(t *testing.T) {
	open := &halyard.Action{Kind: halyard.KindOpen}
	peek := &halyard.Action{Kind: halyard.KindOpen, Region: "peek"}
	es := []action.MenuEntry{
		{Path: "/", Action: open},
		{Path: "/board", Action: open},
		{Path: "/board/x?y=1", Action: open},
		{Path: "/board", Action: open},
		{Path: "/peek/a", Action: peek},
		{Path: "/boards", Action: open},
	}
	for path, want := range map[string]int{
		"/board":        1,
		"/board?q=2":    1,
		"/board/x":      2,
		"/board/x/7":    2,
		"/board/y":      1,
		"/boardroom":    -1,
		"/":             0,
		"/?q=1":         0,
		"/peek/a":       -1,
		"/boards/1?z=1": 5,
	} {
		if got := CurrentEntry(es, path); got != want {
			t.Errorf("%s: got %d, want %d", path, got, want)
		}
	}
	if got := CurrentEntry(es[1:2], "/x"); got != -1 {
		t.Errorf("no match: %d", got)
	}
}
