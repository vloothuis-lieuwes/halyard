package server

import (
	"strings"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/manifest"
)

func TestCheckPage(t *testing.T) {
	m := manifest.MustParse([]byte(`{"halyardManifest": 1, "vocabulary": "d",
	  "blocks": {"card@1": {"props": {"owner": {"type": "string", "role": "core"}}}},
	  "lenses": {"board@1": {"props": {"n": {"type": "integer", "default": 0}}}},
	  "decorations": {"glow@1": {"props": {"tone": {"type": "enum", "values": ["a", "b"], "default": "a"}}},
	    "edge@1": {"appliesTo": ["markup"]}}}`))
	cat := manifest.MustCatalog(m)
	full, _ := manifest.NewCaps("card@1", "board@1", "glow@1", "edge@1")
	noGlow, _ := manifest.NewCaps("card@1")
	decorated := func(ds ...halyard.Decoration) halyard.Block {
		return halyard.Block{ID: "a", Type: "entry@1", Decor: ds}
	}
	page := func(b halyard.Block) *halyard.Page {
		return &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{b}}
	}
	acting := func(a halyard.Action) *halyard.Page {
		return &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{}, Actions: []halyard.Action{a}}
	}
	cases := []struct {
		name string
		caps manifest.Caps
		page *halyard.Page
		want string
	}{
		{"good", full, page(halyard.Block{ID: "a", Type: "card", Props: halyard.Props{"owner": "x"}}), ""},
		{"baseline without caps", manifest.Caps{}, page(halyard.Block{ID: "a", Type: "entry@1"}), ""},
		{"not in caps", manifest.Caps{}, page(halyard.Block{ID: "a", Type: "card@1", Props: halyard.Props{"owner": "x"}}), "not in the caps"},
		{"not in catalog", full, page(halyard.Block{ID: "a", Type: "nope@1"}), "not in the catalog"},
		{"wrong kind", full, page(halyard.Block{ID: "a", Type: "related@1"}), "not in the catalog"},
		{"undeclared", full, page(halyard.Block{ID: "a", Type: "card@1", Props: halyard.Props{"owner": "x", "y": 1}}), `prop "y" is not declared`},
		{"bad prop", full, page(halyard.Block{ID: "a", Type: "card@1"}), "prop /owner: missing"},
		{"props without lens", full, &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{}, Props: halyard.Props{"n": 1}}, "without a lens"},
		{"decoration", full, page(decorated(halyard.Decoration{Name: "glow@1", Props: halyard.Props{"tone": "b"}})), ""},
		{"decoration outside caps", noGlow, page(decorated(halyard.Decoration{Name: "glow@1"})), `decoration "glow@1" is not in the caps`},
		{"decoration not in catalog", full, page(decorated(halyard.Decoration{Name: "nope@1"})), `decoration "nope@1" is not in the catalog`},
		{"decoration outside appliesTo", full, page(decorated(halyard.Decoration{Name: "edge@1"})), `does not apply to block "entry@1"`},
		{"decoration bad props", full, page(decorated(halyard.Decoration{Name: "glow", Props: halyard.Props{"tone": "c"}})), "decor 0: prop /tone: value"},
		{"decoration undeclared prop", full, page(decorated(halyard.Decoration{Name: "glow", Props: halyard.Props{"x": 1}})), `prop "x" is not declared`},
		{"markup decoration", full, &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{{ID: "a", Type: "entry@1"}},
			Markup: []halyard.Markup{{ID: "s", Kind: "section@1", Start: "a", End: "a", Decor: []halyard.Decoration{{Name: "edge@1"}}}}}, ""},
		{"lens props", full, &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{}, Lens: "board@1", Props: halyard.Props{"n": "x"}}, "prop /n: type"},
		{"query form", full, acting(halyard.Action{ID: "s", Scope: halyard.Scope{Level: "page"}, To: "/s?view=all", Form: []halyard.Input{{Name: "q", Type: "text"}}}), ""},
		{"query form reuses a key", full, acting(halyard.Action{ID: "s", Scope: halyard.Scope{Level: "page"}, To: "/s?q=all", Form: []halyard.Input{{Name: "q", Type: "text"}}}), `input "q" is already a query key`},
		{"query form on a gesture", full, acting(halyard.Action{ID: "s", Scope: halyard.Scope{Level: "gesture", Gesture: "drop"}, To: "/s", Form: []halyard.Input{{Name: "q", Type: "text"}}}), "query form on a gesture"},
		{"query form with #", full, acting(halyard.Action{ID: "s", Scope: halyard.Scope{Level: "page"}, To: "/s#x", Form: []halyard.Input{{Name: "q", Type: "text"}}}), "with # in to"},
		{"query form without a name", full, acting(halyard.Action{ID: "s", Scope: halyard.Scope{Level: "page"}, To: "/s", Form: []halyard.Input{{Type: "text"}}}), "without a name"},
		{"query form duplicate name", full, acting(halyard.Action{ID: "s", Scope: halyard.Scope{Level: "page"}, To: "/s", Form: []halyard.Input{{Name: "q", Type: "text"}, {Name: "q", Type: "text"}}}), `input "q" is used twice`},
		{"query form wrong shape", full, acting(halyard.Action{ID: "s", Scope: halyard.Scope{Level: "page"}, To: "/s", Form: []halyard.Input{{Name: "on", Type: "boolean", Value: "true"}}}), `wrong shape for "boolean"`},
		{"bad side", full, &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{}, Side: "//x"}, "side breaks"},
		{"good side", full, &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{}, Side: "/_side"}, ""},
		{"many on a page action", full, acting(halyard.Action{ID: "s", Scope: halyard.Scope{Level: "page"}, Submit: true, Many: true}), "not a block-level submit"},
		{"relation", full, acting(halyard.Action{ID: "s", Scope: halyard.Scope{Level: "page"}, Submit: true, Form: []halyard.Input{{Name: "p", Type: "relation", Source: "/people?team=1"}}}), ""},
		{"relation without source", full, acting(halyard.Action{ID: "s", Scope: halyard.Scope{Level: "page"}, Submit: true, Form: []halyard.Input{{Name: "p", Type: "relation"}}}), "a source a client ignores"},
		{"relation source with q", full, acting(halyard.Action{ID: "s", Scope: halyard.Scope{Level: "page"}, Submit: true, Form: []halyard.Input{{Name: "p", Type: "relation", Source: "/people?q=x"}}}), "query key q"},
		{"submit may reuse a key", full, acting(halyard.Action{ID: "s", Scope: halyard.Scope{Level: "page"}, To: "/s?q=all", Submit: true, Form: []halyard.Input{{Name: "q", Type: "text"}}}), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := strings.Join(CheckPage(cat, tc.caps, tc.page), "\n")
			if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCheckFrame(t *testing.T) {
	cat := manifest.BaselineCatalog()
	f := &halyard.Frame{Patch: &halyard.Patch{Blocks: []halyard.Block{{ID: "a", Type: "card@1"}}}}
	if got := CheckFrame(cat, manifest.Caps{}, f); len(got) != 1 {
		t.Fatalf("patch: %v", got)
	}
	if got := CheckFrame(cat, manifest.Caps{}, &halyard.Frame{Reload: true}); got != nil {
		t.Fatalf("reload: %v", got)
	}
}
