package halyard

import (
	"encoding/json"
	"testing"
)

// A lone surrogate escape decodes to U+FFFD and counts as one code point,
// as in JavaScript (spec 3.1).
func TestMarksLoneSurrogate(t *testing.T) {
	var p Page
	js := `{"halyard":"2.0","path":"/p","title":"T","position":"1","blocks":[{"id":"A","type":"halyard.entry@1",
		"props":{"text":"a\ud800b"},"marks":[{"id":"m","start":2,"end":3,"label":"b"},{"id":"n","start":3,"end":4,"label":"past"}]}]}`
	if err := json.Unmarshal([]byte(js), &p); err != nil {
		t.Fatal(err)
	}
	got := Marks(&p.Blocks[0])
	if len(got) != 1 || got[0].ID != "m" {
		t.Fatalf("marks %+v", got)
	}
}
