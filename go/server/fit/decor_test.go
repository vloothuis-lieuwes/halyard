package fit

import (
	"reflect"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

func TestTrimDecor(t *testing.T) {
	m := manifest.MustParse([]byte(`{"halyardManifest": 1, "vocabulary": "d",
	  "decorations": {"glow@1": {}, "edge@1": {"appliesTo": ["markup"]}}}`))
	cat := manifest.MustCatalog(m)
	caps, _ := manifest.NewCaps("d.glow@1", "d.edge@1")
	all := []halyard.Decoration{{Name: "d.glow@1"}, {Name: "d.edge@1"}, {Name: "d.nope@1"}}
	p := &halyard.Page{
		Blocks: []halyard.Block{{ID: "a", Type: "halyard.entry@1", Decor: all}},
		Markup: []halyard.Markup{{ID: "s", Kind: "halyard.section@1", Decor: all}},
	}
	TrimDecor(p, cat, caps)
	if want := []halyard.Decoration{{Name: "d.glow@1"}}; !reflect.DeepEqual(p.Blocks[0].Decor, want) {
		t.Fatalf("block: %v", p.Blocks[0].Decor)
	}
	if want := []halyard.Decoration{{Name: "d.glow@1"}, {Name: "d.edge@1"}}; !reflect.DeepEqual(p.Markup[0].Decor, want) {
		t.Fatalf("markup: %v", p.Markup[0].Decor)
	}
	glowOnly, _ := manifest.NewCaps("d.glow@1")
	TrimDecor(p, cat, glowOnly)
	TrimDecor(p, cat, manifest.Caps{})
	if p.Blocks[0].Decor != nil || p.Markup[0].Decor != nil {
		t.Fatalf("baseline caps keep %v %v", p.Blocks[0].Decor, p.Markup[0].Decor)
	}
}

func TestTrimDecorPage(t *testing.T) {
	m := manifest.MustParse([]byte(`{"halyardManifest": 1, "vocabulary": "d",
	  "decorations": {"glow@1": {}, "logo@1": {"appliesTo": ["page", "block"]}}}`))
	cat := manifest.MustCatalog(m)
	caps, _ := manifest.NewCaps("d.glow@1", "d.logo@1")
	p := &halyard.Page{Decor: []halyard.Decoration{{Name: "d.glow@1"}, {Name: "d.logo@1"}}}
	TrimDecor(p, cat, caps)
	if want := []halyard.Decoration{{Name: "d.logo@1"}}; !reflect.DeepEqual(p.Decor, want) {
		t.Fatalf("page: %v", p.Decor)
	}
	TrimDecor(p, cat, manifest.Caps{})
	if p.Decor != nil {
		t.Fatalf("baseline caps keep %v", p.Decor)
	}
}
