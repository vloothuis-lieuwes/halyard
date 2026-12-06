package halyard

import (
	"fmt"
	"testing"
	"time"
)

// TestSearchResultsWorstCase checks a search page where no block but the
// last gives a result: every block is looked at once, and the output stays
// at one result.
func TestSearchResultsWorstCase(t *testing.T) {
	p := &Page{Halyard: Version, Path: "/search?q=a", Title: "Search", Position: "1"}
	for i := range 20000 {
		p.Blocks = append(p.Blocks, Block{ID: fmt.Sprint("b", i), Type: "halyard.entry@1", Label: "x"})
	}
	p.Actions = []Action{
		{ID: "bad", Kind: KindOpen, Label: "o", Scope: Scope{Level: LevelBlock}, To: "//evil.example/{id}"},
		{ID: "only", Kind: KindOpen, Label: "o", Scope: Scope{Level: LevelBlock, Target: &Target{ID: "b19999"}}, To: "/t/{id}"},
	}
	r, err := NewResolver(p)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	got := r.SearchResults()
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %v", d)
	}
	if len(got) != 1 || got[0].Path != "/t/b19999" {
		t.Fatalf("got %v", got)
	}
}
