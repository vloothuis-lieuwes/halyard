package tui

import (
	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
	"slices"
	"strings"
	"testing"
)

func TestDraftPresentationKeepsHiddenDraft(t *testing.T) {
	p := &halyard.Page{Halyard: halyard.Version, Path: "/test", Title: "Test", Position: "1",
		Blocks:  []halyard.Block{inputBlock("a", "Show", halyard.Props{"name": "show", "input": "boolean"}), inputBlock("b", "Note", halyard.Props{"name": "note", "value": "draft"})},
		Markup:  []halyard.Markup{{ID: "form", Kind: baseline.TypeFormV1, Label: "Form", Start: "a", End: "b"}},
		Actions: []halyard.Action{{ID: "save", Label: "Save", Kind: halyard.KindSubmit, Form: "form", Scope: formScope("form"), Props: halyard.Props{"test.show": true}}}}
	h := newHarness(t, p, nil)
	h.m.r.FormPresentation = func(_ halyard.Props, draft map[string]any) map[string]InputState {
		return map[string]InputState{"note": {Hidden: draft["show"] != true, Required: true}}
	}
	h.untilStatic()
	pv := h.m.top()
	f := h.m.pageForm(pv, "form", 0)
	if len(f.fields) != 1 {
		t.Fatalf("expected one field, got %d", len(f.fields))
	}
	for _, count := range []int{2, 1, 2} {
		f.update(h.m, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
		if len(f.fields) != count {
			t.Fatalf("expected %d, got %d", count, len(f.fields))
		}
	}
	if !f.fields[1].dynamicRequired || f.fields[1].text.Value() != "draft" {
		t.Fatal("lost the draft or its requirement")
	}
}

func TestStructuredLongtextEditsDraft(t *testing.T) {
	m := &model{r: NewRenderers(), width: 80}
	m.r.LongtextEditor = func(format, raw string) *FormatEditor {
		if format != "x-test" || raw != "before" {
			t.Fatal(format, raw)
		}
		return &FormatEditor{Fields: []FormatField{{Label: "Input", Props: baseline.InputV1{Input: "text", Name: "first", Value: "after"}}},
			Encode: func(v map[string]any) (string, error) { return v["first"].(string), nil }}
	}
	f := newForm("Edit", []input{{Name: "x", Type: "longtext", Format: "x-test", Value: "before"}}, 80, nil)
	f.update(m, tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	if f.child == nil {
		t.Fatal("no structured editor")
	}
	f.update(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if f.child != nil || f.fields[0].area.Value() != "after" {
		t.Fatal("lost the edit")
	}
}

func TestFormActionPresentationHidesAction(t *testing.T) {
	p := &halyard.Page{Halyard: halyard.Version, Path: "/test", Title: "Test", Position: "1",
		Blocks:  []halyard.Block{inputBlock("a", "Comment on this", halyard.Props{"name": "open", "input": "boolean"}), inputBlock("b", "Comment", halyard.Props{"name": "text", "input": "longtext"})},
		Markup:  []halyard.Markup{{ID: "form", Kind: baseline.TypeFormV1, Label: "Form", Start: "a", End: "b"}},
		Actions: []halyard.Action{{ID: "post", Label: "Post", Kind: halyard.KindSubmit, Weight: "main", Form: "form", Scope: formScope("form"), Props: halyard.Props{"test.open": true}}}}
	h := newHarness(t, p, nil)
	h.m.r.FormActionPresentation = func(_ halyard.Props, draft map[string]any) map[string]bool {
		return map[string]bool{"post": draft["open"] != true}
	}
	h.untilStatic()
	pv := h.m.top()
	post := &pv.snap.Page.Actions[0]
	if !pv.actionHidden(post) || pv.enterAction("form") != nil {
		t.Fatal("post is offered while the toggle is off")
	}
	for i, r := range pv.rows {
		if r.action != nil && r.action.ID == "post" && (pv.isStop(r) || h.m.drawRow(pv, i, 80, 10) != nil) {
			t.Fatal("post row is drawn or focusable")
		}
	}
	if h.m.formAction(pv, post, "form") != nil {
		t.Fatal("a hidden action runs")
	}
	postRow := slices.IndexFunc(pv.rows, func(r row) bool { return r.action != nil && r.action.ID == "post" })
	f := h.m.pageForm(pv, "form", 0)
	f.update(h.m, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if pv.actionHidden(post) || pv.enterAction("form") == nil || !pv.stop(postRow) {
		t.Fatal("post stays hidden after the toggle")
	}
	f.update(h.m, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if !pv.actionHidden(post) || pv.stop(postRow) {
		t.Fatal("post stays a stop after the toggle is off again")
	}
	for _, c := range []struct {
		p    halyard.Problem
		want bool
	}{
		{halyard.Problem{Code: "invalid", Path: "/values/text"}, false},
		{halyard.Problem{Code: "invalid", Path: "/values/text", Subject: "form"}, false},
		{halyard.Problem{Code: "invalid", Path: "/values/text", Subject: "other"}, true},
		{halyard.Problem{Code: "invalid", Path: "/values/else"}, true},
	} {
		pv.snap.Problems = []halyard.Problem{c.p}
		if got := pv.actionHidden(post); got != c.want {
			t.Errorf("refusal %+v: hidden %v, want %v", c.p, got, c.want)
		}
	}
}

func TestFormActionPresentationHidesPageScopedAction(t *testing.T) {
	p := &halyard.Page{Halyard: halyard.Version, Path: "/test", Title: "Test", Position: "1",
		Blocks:  []halyard.Block{inputBlock("a", "Open", halyard.Props{"name": "open", "input": "boolean"})},
		Markup:  []halyard.Markup{{ID: "form", Kind: baseline.TypeFormV1, Label: "Form", Start: "a", End: "a"}},
		Actions: []halyard.Action{{ID: "post", Label: "Post", Kind: halyard.KindSubmit, Weight: "main", Key: "x", Form: "form", Scope: halyard.Scope{Level: halyard.LevelPage}, Props: halyard.Props{"test.open": true}}}}
	h := newHarness(t, p, nil)
	h.m.r.FormActionPresentation = func(_ halyard.Props, draft map[string]any) map[string]bool {
		return map[string]bool{"post": draft["open"] != true}
	}
	h.untilStatic()
	pv := h.m.top()
	if len(pv.pageActions()) != 0 || strings.Contains(pv.tools, "Post") {
		t.Fatalf("hidden page action is offered: %q", pv.tools)
	}
	h.m.pageForm(pv, "form", 0).update(h.m, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if len(pv.pageActions()) != 1 || !strings.Contains(pv.tools, "Post") {
		t.Fatalf("page action stays hidden: %q", pv.tools)
	}
}

func TestFormActionPresentationPanicHidesNothing(t *testing.T) {
	r := NewRenderers()
	r.FormActionPresentation = func(halyard.Props, map[string]any) map[string]bool { panic("bad") }
	if got := r.hiddenFormActions(nil, nil); got != nil {
		t.Fatal(got)
	}
}

func TestHiddenActionShowsAfterLeavingItsForm(t *testing.T) {
	p := &halyard.Page{Halyard: halyard.Version, Path: "/test", Title: "Test", Position: "1",
		Blocks:  []halyard.Block{inputBlock("a", "Open", halyard.Props{"name": "open", "input": "boolean"})},
		Markup:  []halyard.Markup{{ID: "form", Kind: baseline.TypeFormV1, Label: "Form", Start: "a", End: "a"}},
		Actions: []halyard.Action{{ID: "post", Label: "Post", Kind: halyard.KindSubmit, Form: "form", Scope: halyard.Scope{Level: halyard.LevelPage}, Props: halyard.Props{"test.open": true}}}}
	h := newHarness(t, p, nil)
	h.m.r.FormActionPresentation = func(halyard.Props, map[string]any) map[string]bool {
		return map[string]bool{"post": true}
	}
	h.untilStatic()
	pv := h.m.top()
	post := &pv.snap.Page.Actions[0]
	if !pv.actionHidden(post) {
		t.Fatal("post is offered")
	}
	page := *pv.snap.Page
	page.Actions = slices.Clone(page.Actions)
	page.Actions[0].Form = ""
	post = &page.Actions[0]
	res, err := action.NewResolver(&page)
	if err != nil {
		t.Fatal(err)
	}
	pv.snap.Page, pv.page, pv.res, pv.raw = &page, &page, res, res
	h.m.syncFields(pv)
	if pv.actionHidden(post) {
		t.Fatal("post stays hidden outside its form")
	}
}
