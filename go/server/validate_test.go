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
	    "edge@1": {"appliesTo": ["markup"]}},
	  "actions": {"permission@1": {"doc": "Asks for a permission.", "props": {"permission": {"type": "string", "role": "core"}}}},
	  "regions": {"pane@1": {"doc": "A pane.", "props": {"label": {"type": "string", "default": ""}}}}}`))
	cat := manifest.MustCatalog(m)
	full, _ := manifest.NewCaps("d.card@1", "d.board@1", "d.glow@1", "d.edge@1", "d.permission@1", "d.pane@1")
	noGlow, _ := manifest.NewCaps("d.card@1")
	decorated := func(ds ...halyard.Decoration) halyard.Block {
		return halyard.Block{ID: "a", Type: "halyard.entry@1", Decor: ds}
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
		{"good", full, page(halyard.Block{ID: "a", Type: "d.card@1", Props: halyard.Props{"owner": "x"}}), ""},
		{"baseline without caps", manifest.Caps{}, page(halyard.Block{ID: "a", Type: "halyard.entry@1"}), ""},
		{"not in caps", manifest.Caps{}, page(halyard.Block{ID: "a", Type: "d.card@1", Props: halyard.Props{"owner": "x"}}), "not in the caps"},
		{"not in catalog", full, page(halyard.Block{ID: "a", Type: "d.nope@1"}), "not in the catalog"},
		{"wrong kind", full, page(halyard.Block{ID: "a", Type: "halyard.related@1"}), "not in the catalog"},
		{"undeclared", full, page(halyard.Block{ID: "a", Type: "d.card@1", Props: halyard.Props{"owner": "x", "y": 1}}), `prop "y" is not declared`},
		{"bad prop", full, page(halyard.Block{ID: "a", Type: "d.card@1"}), "prop /owner: missing"},
		{"props without lens", full, &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{}, Props: halyard.Props{"n": 1}}, "without a lens"},
		{"decoration", full, page(decorated(halyard.Decoration{Name: "d.glow@1", Props: halyard.Props{"tone": "b"}})), ""},
		{"decoration outside caps", noGlow, page(decorated(halyard.Decoration{Name: "d.glow@1"})), `decoration "d.glow@1" is not in the caps`},
		{"decoration not in catalog", full, page(decorated(halyard.Decoration{Name: "d.nope@1"})), `decoration "d.nope@1" is not in the catalog`},
		{"decoration outside appliesTo", full, page(decorated(halyard.Decoration{Name: "d.edge@1"})), `does not apply to block "halyard.entry@1"`},
		{"decoration bad props", full, page(decorated(halyard.Decoration{Name: "d.glow@1", Props: halyard.Props{"tone": "c"}})), "decor 0: prop /tone: value"},
		{"decoration undeclared prop", full, page(decorated(halyard.Decoration{Name: "d.glow@1", Props: halyard.Props{"x": 1}})), `prop "x" is not declared`},
		{"markup decoration", full, &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{{ID: "a", Type: "halyard.entry@1"}},
			Markup: []halyard.Markup{{ID: "s", Kind: "halyard.section@1", Start: "a", End: "a", Decor: []halyard.Decoration{{Name: "d.edge@1"}}}}}, ""},
		{"lens props", full, &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{}, Lens: "d.board@1", Props: halyard.Props{"n": "x"}}, "prop /n: type"},
		{"query form", full, acting(halyard.Action{ID: "s", Kind: halyard.KindOpen, Scope: halyard.Scope{Level: "page"}, To: "/s?view=all", Form: []halyard.Input{{Name: "q", Type: "text"}}}), ""},
		{"query form reuses a key", full, acting(halyard.Action{ID: "s", Kind: halyard.KindOpen, Scope: halyard.Scope{Level: "page"}, To: "/s?q=all", Form: []halyard.Input{{Name: "q", Type: "text"}}}), `input "q" is already a query key`},
		{"query form on a gesture", full, acting(halyard.Action{ID: "s", Kind: halyard.KindOpen, Scope: halyard.Scope{Level: "gesture", Gesture: "drop"}, To: "/s", Form: []halyard.Input{{Name: "q", Type: "text"}}}), "query form on a gesture"},
		{"query form with #", full, acting(halyard.Action{ID: "s", Kind: halyard.KindOpen, Scope: halyard.Scope{Level: "page"}, To: "/s#x", Form: []halyard.Input{{Name: "q", Type: "text"}}}), "with # in to"},
		{"query form without a name", full, acting(halyard.Action{ID: "s", Kind: halyard.KindOpen, Scope: halyard.Scope{Level: "page"}, To: "/s", Form: []halyard.Input{{Type: "text"}}}), "without a name"},
		{"query form duplicate name", full, acting(halyard.Action{ID: "s", Kind: halyard.KindOpen, Scope: halyard.Scope{Level: "page"}, To: "/s", Form: []halyard.Input{{Name: "q", Type: "text"}, {Name: "q", Type: "text"}}}), `input "q" is used twice`},
		{"query form wrong shape", full, acting(halyard.Action{ID: "s", Kind: halyard.KindOpen, Scope: halyard.Scope{Level: "page"}, To: "/s", Form: []halyard.Input{{Name: "on", Type: "boolean", Value: "true"}}}), `wrong shape for "boolean"`},
		{"submit ignores to", full, acting(halyard.Action{ID: "s", Kind: halyard.KindSubmit, Scope: halyard.Scope{Level: "page"}, To: "/s?q=all", Form: []halyard.Input{{Name: "q", Type: "text"}}}), `to does not belong to kind "submit"`},
		{"submit", full, acting(halyard.Action{ID: "s", Kind: halyard.KindSubmit, Scope: halyard.Scope{Level: "page"}, Touches: []string{"x"}}), ""},
		{"submit label on submit", full, acting(halyard.Action{ID: "s", Kind: halyard.KindSubmit, Scope: halyard.Scope{Level: "page"}, SubmitLabel: "Apply"}), ""},
		{"submit label on open", full, acting(halyard.Action{ID: "s", Kind: halyard.KindOpen, To: "/s", Scope: halyard.Scope{Level: "page"}, SubmitLabel: "Search"}), ""},
		{"submit label on dismiss", full, acting(halyard.Action{ID: "s", Kind: halyard.KindDismiss, Scope: halyard.Scope{Level: "page"}, SubmitLabel: "Apply"}), `submitLabel does not belong to kind "dismiss"`},
		{"no kind", full, acting(halyard.Action{ID: "s", Scope: halyard.Scope{Level: "page"}}), "no kind"},
		{"unknown kind", full, acting(halyard.Action{ID: "s", Kind: "teleport", Scope: halyard.Scope{Level: "page"}}), `unknown kind "teleport"`},
		{"open without to", full, acting(halyard.Action{ID: "s", Kind: halyard.KindOpen, Scope: halyard.Scope{Level: "page"}}), "kind open without to"},
		{"touches on open", full, acting(halyard.Action{ID: "s", Kind: halyard.KindOpen, To: "/x", Touches: []string{"a"}, Scope: halyard.Scope{Level: "page"}}), `touches does not belong to kind "open"`},
		{"until on open", full, acting(halyard.Action{ID: "s", Kind: halyard.KindOpen, To: "/x", Until: "/y", Scope: halyard.Scope{Level: "page"}}), `until does not belong`},
		{"dismiss", full, acting(halyard.Action{ID: "s", Kind: halyard.KindDismiss, Until: "/y", To: "/x", Intent: "task", Scope: halyard.Scope{Level: "page"}}), ""},
		{"dismiss on a gesture", full, acting(halyard.Action{ID: "s", Kind: halyard.KindDismiss, Scope: halyard.Scope{Level: "gesture", Gesture: "drop"}}), `a gesture of kind "dismiss"`},
		{"vocabulary kind", full, acting(halyard.Action{ID: "s", Kind: "d.permission@1", Props: halyard.Props{"permission": "camera"}, Scope: halyard.Scope{Level: "page"}}), ""},
		{"vocabulary kind outside caps", noGlow, acting(halyard.Action{ID: "s", Kind: "d.permission@1", Props: halyard.Props{"permission": "camera"}, Scope: halyard.Scope{Level: "page"}}), `action "d.permission@1" is not in the caps`},
		{"vocabulary kind bad props", full, acting(halyard.Action{ID: "s", Kind: "d.permission@1", Scope: halyard.Scope{Level: "page"}}), "prop /permission: missing"},
		{"vocabulary kind not in catalog", full, acting(halyard.Action{ID: "s", Kind: "d.share@1", Scope: halyard.Scope{Level: "page"}}), `action "d.share@1" is not in the catalog`},
		{"vocabulary kind with key", full, acting(halyard.Action{ID: "s", Kind: "d.permission@1", Key: "Enter", Props: halyard.Props{"permission": "camera"}, Scope: halyard.Scope{Level: "page"}}), "key does not apply"},
		{"vocabulary kind with to", full, acting(halyard.Action{ID: "s", Kind: "d.permission@1", To: "/x", Props: halyard.Props{"permission": "camera"}, Scope: halyard.Scope{Level: "page"}}), `to does not belong to kind "d.permission@1"`},
		{"good regions", full, &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{}, Regions: []halyard.Region{{ID: "nav", Type: "d.pane@1", Path: "/_side", Props: halyard.Props{"label": "Nav"}}, {ID: "detail", Type: "d.pane@1"}}}, ""},
		{"region with a bad path", full, &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{}, Regions: []halyard.Region{{ID: "nav", Type: "d.pane@1", Path: "//x"}}}, "a path breaks"},
		{"region with a bad id", full, &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{}, Regions: []halyard.Region{{ID: "Nav", Type: "d.pane@1"}}}, "an id breaks"},
		{"repeated region id", full, &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{}, Regions: []halyard.Region{{ID: "a", Type: "d.pane@1"}, {ID: "a", Type: "d.pane@1"}}}, "an id is repeated"},
		{"region outside caps", noGlow, &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{}, Regions: []halyard.Region{{ID: "a", Type: "d.pane@1"}}}, `region "d.pane@1" is not in the caps`},
		{"region bad prop", full, &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{}, Regions: []halyard.Region{{ID: "a", Type: "d.pane@1", Props: halyard.Props{"label": 3}}}}, "prop /label"},
		{"region on a submit", full, acting(halyard.Action{ID: "s", Kind: halyard.KindSubmit, Region: "r", Scope: halyard.Scope{Level: "page"}}), `region does not belong to kind "submit"`},
		{"many on a page action", full, acting(halyard.Action{ID: "s", Scope: halyard.Scope{Level: "page"}, Kind: halyard.KindSubmit, Many: true}), "not a block-level submit"},
		{"relation", full, acting(halyard.Action{ID: "s", Scope: halyard.Scope{Level: "page"}, Kind: halyard.KindSubmit, Form: []halyard.Input{{Name: "p", Type: "relation", Source: "/people?team=1"}}}), ""},
		{"relation without source", full, acting(halyard.Action{ID: "s", Scope: halyard.Scope{Level: "page"}, Kind: halyard.KindSubmit, Form: []halyard.Input{{Name: "p", Type: "relation"}}}), "a source a client ignores"},
		{"relation source with q", full, acting(halyard.Action{ID: "s", Scope: halyard.Scope{Level: "page"}, Kind: halyard.KindSubmit, Form: []halyard.Input{{Name: "p", Type: "relation", Source: "/people?q=x"}}}), "query key q"},
		{"many on a bulk action", full, acting(halyard.Action{ID: "s", Kind: halyard.KindSubmit, Scope: halyard.Scope{Level: "block"}, Many: true}), ""},
		{"many on an open action", full, acting(halyard.Action{ID: "s", Kind: halyard.KindOpen, To: "/x", Scope: halyard.Scope{Level: "block"}, Many: true}), `many does not belong to kind "open"`},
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
	f := &halyard.Frame{Patch: &halyard.Patch{Blocks: []halyard.Block{{ID: "a", Type: "d.card@1"}}}}
	if got := CheckFrame(cat, manifest.Caps{}, f); len(got) != 1 {
		t.Fatalf("patch: %v", got)
	}
	if got := CheckFrame(cat, manifest.Caps{}, &halyard.Frame{Reload: true}); got != nil {
		t.Fatalf("reload: %v", got)
	}
}

func TestCheckResolvesOnlySubmits(t *testing.T) {
	page := halyard.Scope{Level: halyard.LevelPage}
	p := &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{}, Actions: []halyard.Action{
		{ID: "save", Kind: halyard.KindSubmit, Label: "Save", Scope: page},
		{ID: "go", Kind: halyard.KindOpen, Label: "Go", Scope: page, To: "/go"},
		{ID: "done", Kind: halyard.KindDismiss, Label: "Done", Scope: page},
		{ID: "notify", Kind: "d.permission@1", Label: "Notify", Scope: page},
		{ID: "legacy", Label: "Legacy", Scope: page},
	}}
	if a, prob := Check(p, &halyard.Submit{Path: "/p", Action: "save"}); prob != nil || a.ID != "save" {
		t.Fatalf("save: %v %v", a, prob)
	}
	for _, id := range []string{"go", "done", "notify", "legacy"} {
		if _, prob := Check(p, &halyard.Submit{Path: "/p", Action: id}); prob == nil || prob.Code != halyard.CodeUnknownAction {
			t.Fatalf("%s: want unknown_action, got %v", id, prob)
		}
	}
}
