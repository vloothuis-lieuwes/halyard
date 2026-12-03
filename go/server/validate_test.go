package server

import (
	"strings"
	"testing"

	halyard "github.com/sourcehaven-bv/halyard/go"
	"github.com/sourcehaven-bv/halyard/go/manifest"
)

func TestCheckPage(t *testing.T) {
	m := manifest.MustParse([]byte(`{"halyardManifest": 1, "vocabulary": "d",
	  "blocks": {"card@1": {"props": {"owner": {"type": "string", "role": "core"}}}},
	  "lenses": {"board@1": {"props": {"n": {"type": "integer", "default": 0}}}}}`))
	cat := manifest.MustCatalog(m)
	full, _ := manifest.NewCaps("card@1", "board@1")
	page := func(b halyard.Block) *halyard.Page {
		return &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{b}}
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
		{"lens props", full, &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{}, Lens: "board@1", Props: halyard.Props{"n": "x"}}, "prop /n: type"},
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
