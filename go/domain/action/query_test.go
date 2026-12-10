package action

import (
	"errors"
	"strings"
	"testing"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

func TestQueryValuesInvalidUTF8(t *testing.T) {
	for _, v := range []any{"\xff", []any{"ok", "a\xc3"}} {
		typ := "text"
		if _, ok := v.([]any); ok {
			typ = "multichoice"
		}
		if _, ok := QueryValues(typ, v); ok {
			t.Fatalf("%q: want wrong shape", v)
		}
	}
}

// The largest inputs in their worst-case form stay bounded in time and in
// output size.
func TestQueryWorstCase(t *testing.T) {
	p := &halyard.Page{Halyard: halyard.Version, Path: "/s", Position: "1", Blocks: []halyard.Block{
		{ID: "q", Type: "halyard.input@1", Props: halyard.Props{"name": "q"}},
		{ID: "m", Type: "halyard.input@1", Props: halyard.Props{"name": "m", "input": "multichoice"}},
	}, Markup: []halyard.Markup{{ID: "f", Kind: "halyard.form@1", Label: "Search", Start: "q", End: "m"}},
		Actions: []halyard.Action{{ID: "s", Kind: halyard.KindOpen, Form: "f", Scope: halyard.Scope{Level: halyard.LevelMarkup, Target: &halyard.Target{ID: "f"}}, To: "/s"}}}
	r, err := NewResolver(p)
	if err != nil {
		t.Fatal(err)
	}
	many := make([]any, 100000)
	for i := range many {
		many[i] = "é"
	}
	start := time.Now()
	for _, values := range []map[string]any{
		{"q": strings.Repeat("é", 1<<20)},
		{"m": many},
	} {
		if _, err := r.Query(&p.Actions[0], values); !errors.Is(err, ErrTooLong) {
			t.Fatalf("want ErrTooLong, got %v", err)
		}
	}
	for _, path := range []string{"/b?" + strings.Repeat("a&", 1022), "/b?q=" + strings.Repeat("%C3%A9", 340)} {
		if got := ParseQuery(path); len(got) > halyard.MaxPath/2 {
			t.Fatalf("%d pairs", len(got))
		}
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("took %v", d)
	}
}
