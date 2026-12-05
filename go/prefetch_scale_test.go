package halyard

import (
	"fmt"
	"testing"
	"time"
)

// Many blocks and many marked actions: the paths stay within the limit.
func TestPrefetchPathsOfALargePage(t *testing.T) {
	const blocks, actions = 5000, 1000
	p := &Page{Halyard: Version, Path: "/a", Title: "A", Position: "1"}
	for i := range blocks {
		p.Blocks = append(p.Blocks, Block{ID: fmt.Sprintf("b%d", i), Type: "halyard.entry@1", Label: "B"})
	}
	for i := range actions {
		p.Actions = append(p.Actions, Action{ID: fmt.Sprintf("a%d", i), Kind: KindOpen, Label: "A",
			Scope: Scope{Level: LevelBlock}, To: fmt.Sprintf("/%d/{id}", i), Prefetch: PrefetchIntent})
	}
	r, err := NewResolver(p)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	got := r.PrefetchPaths(nil)
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
	if len(got) != maxPrefetchFills {
		t.Errorf("%d paths", len(got))
	}
}
