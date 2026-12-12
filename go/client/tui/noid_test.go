package tui

import (
	"strings"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// TestNoIDOnScreen draws unlabelled blocks of several kinds, an unlabelled
// input and a link between them: no id reaches the screen (spec 3).
func TestNoIDOnScreen(t *testing.T) {
	p := &halyard.Page{Halyard: halyard.Version, Path: "/p", Title: "Page", Position: "1",
		Blocks: []halyard.Block{
			{ID: "zz-entry", Type: "halyard.entry@1", Props: halyard.Props{"text": "Body text"}},
			{ID: "zz-odd", Type: "acme.unknown@1"},
			inputBlock("zz-in", "", halyard.Props{"name": "zz-name"}),
			inputBlock("zz-rel", "Project", halyard.Props{"name": "p", "input": "relation", "source": "/pick", "value": "zz-value"}),
		},
		Markup:  []halyard.Markup{{ID: "f", Kind: "halyard.form@1", Label: "Edit", Start: "zz-in", End: "zz-rel"}},
		Links:   []halyard.Link{{ID: "l", Kind: "halyard.related@1", From: "zz-entry", To: "zz-odd"}},
		Actions: []halyard.Action{{ID: "save", Kind: halyard.KindSubmit, Label: "Save", Form: "f", Scope: formScope("f")}},
	}
	h := newHarness(t, p, func(*halyard.Submit) *halyard.Outcome { return &halyard.Outcome{Outcome: halyard.Stored} })
	screen := plain(h.until("Body text"))
	if strings.Contains(screen, "zz-") {
		t.Errorf("an id is on screen:\n%s", screen)
	}
	if !strings.Contains(screen, "Selected item") {
		t.Errorf("the relation value without a label is not the neutral text:\n%s", screen)
	}
	if !strings.Contains(screen, "Field") {
		t.Errorf("the unlabelled input has no neutral name:\n%s", screen)
	}
}
