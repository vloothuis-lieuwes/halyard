package fit

import (
	"context"
	"errors"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

const codeManifest = `{"halyardManifest": 1, "vocabulary": "fb", "blocks": {
  "card@1": {"props": {"who": {"type": "string", "role": "core"}}},
  "card@2": {"props": {"owner": {"type": "string", "default": "nobody"}},
    "fallback": [{"to": "fb.card@1", "props": {"who": {"from": "/props/owner"}}}, {"to": "halyard.entry@1"}]}
}}`

func fbCatalog(t *testing.T, src string) *manifest.Catalog {
	t.Helper()
	m, err := manifest.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	c, err := manifest.NewCatalog(m)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func onePage(typ string) *halyard.Page {
	return &halyard.Page{Halyard: "2.1", Path: "/p", Position: "1", Blocks: []halyard.Block{{ID: "A", Type: typ, Label: "Alpha"}}}
}

func TestCodeFallbackReplacesStep(t *testing.T) {
	caps, _ := manifest.NewCaps("fb.card@1")
	var seen FallbackItem
	fb := &Fallback{Catalog: fbCatalog(t, codeManifest), Code: []CodeFallback{{From: "fb.card@2", To: "fb.card@1",
		Map: func(_ context.Context, it FallbackItem) (string, halyard.Props, error) {
			seen = it
			return it.Label + "!", halyard.Props{"who": "code"}, nil
		}}}}
	if err := fb.Check(); err != nil {
		t.Fatal(err)
	}
	p, err := fb.Page(t.Context(), caps, onePage("fb.card@2"))
	if err != nil {
		t.Fatal(err)
	}
	b := p.Blocks[0]
	if b.Type != "fb.card@1" || b.Label != "Alpha!" || b.Props["who"] != "code" {
		t.Fatalf("got %+v", b)
	}
	if seen.ID != "A" || seen.Type != "fb.card@2" || seen.Props["owner"] != "nobody" {
		t.Fatalf("item %+v", seen)
	}
}

func TestCodeFallbackFailureFallsThrough(t *testing.T) {
	for name, fn := range map[string]FallbackFunc{
		"error": func(context.Context, FallbackItem) (string, halyard.Props, error) {
			return "", nil, errors.New("secret value")
		},
		"panic": func(context.Context, FallbackItem) (string, halyard.Props, error) { panic("boom") },
		"bad": func(context.Context, FallbackItem) (string, halyard.Props, error) {
			return "x", halyard.Props{"who": 3}, nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			caps, _ := manifest.NewCaps("fb.card@1")
			var probs []FallbackProblem
			fb := &Fallback{Catalog: fbCatalog(t, codeManifest), Code: []CodeFallback{{From: "fb.card@2", To: "fb.card@1", Map: fn}},
				Report: func(p FallbackProblem) { probs = append(probs, p) }}
			p, err := fb.Page(t.Context(), caps, onePage("fb.card@2"))
			if err != nil {
				t.Fatal(err)
			}
			if p.Blocks[0].Type != "halyard.entry@1" || len(probs) != 0 {
				t.Fatalf("got %+v, problems %v", p.Blocks[0], probs)
			}
		})
	}
}

func TestCodeFallbackCanceled(t *testing.T) {
	caps, _ := manifest.NewCaps("fb.card@1")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	called := false
	fb := &Fallback{Catalog: fbCatalog(t, codeManifest), Code: []CodeFallback{{From: "fb.card@2", To: "fb.card@1",
		Map: func(context.Context, FallbackItem) (string, halyard.Props, error) {
			called = true
			return "", halyard.Props{"who": "x"}, nil
		}}}}
	p, _ := fb.Page(ctx, caps, onePage("fb.card@2"))
	if called || p.Blocks[0].Type != "halyard.entry@1" {
		t.Fatalf("called %v, got %+v", called, p.Blocks[0])
	}
}

func TestFallbackCheck(t *testing.T) {
	cat := fbCatalog(t, codeManifest)
	ok := func(context.Context, FallbackItem) (string, halyard.Props, error) { return "", nil, nil }
	for _, c := range []CodeFallback{
		{From: "fb.card@1", To: "halyard.entry@1", Map: ok},
		{From: "fb.card@2", To: "halyard.related@1", Map: ok},
		{From: "card", To: "fb.card@1", Map: ok},
		{From: "fb.card@2", To: "fb.card@1"},
	} {
		if err := (&Fallback{Catalog: cat, Code: []CodeFallback{c}}).Check(); err == nil {
			t.Errorf("%+v: no error", c)
		}
	}
}

func TestFallbackBudget(t *testing.T) {
	// Each entry of fb.w@1 leads to a type whose renderable entry fails, so
	// the server spends its budget of entry applications.
	src := `{"halyardManifest": 1, "vocabulary": "fb", "blocks": {
	  "need@1": {"props": {"x": {"type": "string", "role": "core"}}},
	  "w@1": {"fallback": [{"to": "fb.w@2"}, {"to": "fb.w@3"}, {"to": "fb.w@4"}, {"to": "fb.w@5"}, {"to": "fb.w@6"}]},
	  "w@2": {"fallback": [{"to": "fb.need@1", "props": {"x": {"from": "/no"}}}]},
	  "w@3": {"fallback": [{"to": "fb.need@1", "props": {"x": {"from": "/no"}}}]},
	  "w@4": {"fallback": [{"to": "fb.need@1", "props": {"x": {"from": "/no"}}}]},
	  "w@5": {"fallback": [{"to": "fb.need@1", "props": {"x": {"from": "/no"}}}]},
	  "w@6": {"fallback": [{"to": "fb.need@1", "props": {"x": {"from": "/no"}}}]}}}`
	caps, _ := manifest.NewCaps("fb.need@1")
	var probs []FallbackProblem
	fb := &Fallback{Catalog: fbCatalog(t, src), Report: func(p FallbackProblem) { probs = append(probs, p) }}
	p, err := fb.Page(t.Context(), caps, onePage("fb.w@1"))
	if err != nil {
		t.Fatal(err)
	}
	if p.Blocks[0].Type != "halyard.entry@1" || len(probs) != 1 || probs[0].Reason != ReasonBudget {
		t.Fatalf("got %+v, problems %v", p.Blocks[0], probs)
	}
}

func TestFallbackKeepsInput(t *testing.T) {
	caps, _ := manifest.NewCaps("fb.card@1")
	in := onePage("fb.card@2")
	in.Actions = []halyard.Action{{ID: "a", Scope: halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{Selector: map[string]string{"type": "fb.card@2"}}}}}
	fb := &Fallback{Catalog: fbCatalog(t, codeManifest)}
	out, err := fb.Page(t.Context(), caps, in)
	if err != nil {
		t.Fatal(err)
	}
	if in.Blocks[0].Type != "fb.card@2" || in.Actions[0].Scope.Target.Selector["type"] != "fb.card@2" {
		t.Fatal("input changed")
	}
	if out.Actions[0].Scope.Target.Selector["type"] != "fb.card@1" {
		t.Fatal(out.Actions[0].Scope.Target)
	}
}

func TestFallbackFrame(t *testing.T) {
	caps, _ := manifest.NewCaps("fb.card@1")
	fb := &Fallback{Catalog: fbCatalog(t, codeManifest)}
	patch := &halyard.Frame{Position: "2", Base: "1", Patch: &halyard.Patch{Blocks: []halyard.Block{{ID: "A", Type: "fb.card@2"}}}}
	if got, _ := fb.Frame(t.Context(), caps, patch); got != nil {
		t.Fatal("patch kept")
	}
	edit := &halyard.Frame{Position: "2", Base: "1", Edit: &halyard.Edit{Ops: []halyard.Op{{Op: "insert", Block: &halyard.Block{ID: "B", Type: "fb.card@2"}}}}}
	if got, _ := fb.Frame(t.Context(), caps, edit); got != nil {
		t.Fatal("edit kept")
	}
	ok := &halyard.Frame{Position: "2", Base: "1", Patch: &halyard.Patch{Blocks: []halyard.Block{{ID: "A", Type: "fb.card@1"}}}}
	if got, _ := fb.Frame(t.Context(), caps, ok); got != ok {
		t.Fatal("renderable patch dropped")
	}
	page := &halyard.Frame{Position: "2", Page: onePage("fb.card@2")}
	if got, _ := fb.Frame(t.Context(), caps, page); got.Page.Blocks[0].Type != "fb.card@1" {
		t.Fatal(got.Page.Blocks[0])
	}
}
