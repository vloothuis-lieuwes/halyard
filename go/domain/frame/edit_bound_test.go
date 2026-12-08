package frame

import (
	"errors"
	"fmt"
	"testing"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// boundPage has n root blocks and an edit of k moves, each moving block i
// after block i-1: every op walks the tree.
func boundPage(n, k int) (*halyard.Page, *halyard.Frame) {
	p := &halyard.Page{Halyard: "2.0", Path: "/b", Title: "B", Position: "p1"}
	for i := range n {
		p.Blocks = append(p.Blocks, halyard.Block{ID: fmt.Sprintf("b%d", i), Type: "halyard.entry@1"})
	}
	e := &halyard.Edit{}
	for i := range k {
		j := i % n
		op := halyard.Op{Op: halyard.OpMove, ID: fmt.Sprintf("b%d", j)}
		if j > 0 {
			op.After = fmt.Sprintf("b%d", j-1)
		}
		e.Ops = append(e.Ops, op)
	}
	return p, &halyard.Frame{Position: "p2", Base: "p1", Edit: e}
}

func TestEditOverOpCapReloads(t *testing.T) {
	p, f := boundPage(10, maxOps(&halyard.Page{Blocks: make([]halyard.Block, 10)})+1)
	if _, err := ApplyFrame(p, f); !errors.Is(err, ErrReload) {
		t.Fatalf("got %v, want reload", err)
	}
}

func TestEditAtOpCapIsBounded(t *testing.T) {
	const n = 5000
	p, f := boundPage(n, n+64)
	start := time.Now()
	if _, err := ApplyFrame(p, f); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("edit of %d ops on %d blocks took %v", n+64, n, d)
	}
}
