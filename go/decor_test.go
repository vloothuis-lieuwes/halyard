package halyard

import (
	"reflect"
	"testing"

	"github.com/vloothuis-lieuwes/halyard/go/manifest"
)

func TestTrimDecor(t *testing.T) {
	m := manifest.MustParse([]byte(`{"halyardManifest": 1, "vocabulary": "d",
	  "decorations": {"glow@1": {}, "edge@1": {"appliesTo": ["markup"]}}}`))
	cat := manifest.MustCatalog(m)
	caps, _ := manifest.NewCaps("glow@1", "edge@1")
	all := []Decoration{{Name: "glow@1"}, {Name: "edge"}, {Name: "nope@1"}}
	p := &Page{
		Blocks: []Block{{ID: "a", Type: "entry@1", Decor: all}},
		Markup: []Markup{{ID: "s", Kind: "section@1", Decor: all}},
	}
	TrimDecor(p, cat, caps)
	if want := []Decoration{{Name: "glow@1"}}; !reflect.DeepEqual(p.Blocks[0].Decor, want) {
		t.Fatalf("block: %v", p.Blocks[0].Decor)
	}
	if want := []Decoration{{Name: "glow@1"}, {Name: "edge"}}; !reflect.DeepEqual(p.Markup[0].Decor, want) {
		t.Fatalf("markup: %v", p.Markup[0].Decor)
	}
	glowOnly, _ := manifest.NewCaps("glow@1")
	TrimDecor(p, cat, glowOnly)
	TrimDecor(p, cat, manifest.Caps{})
	if p.Blocks[0].Decor != nil || p.Markup[0].Decor != nil {
		t.Fatalf("baseline caps keep %v %v", p.Blocks[0].Decor, p.Markup[0].Decor)
	}
}
