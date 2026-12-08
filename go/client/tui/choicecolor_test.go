package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

func choiceColorRenderers(t *testing.T) *Renderers {
	t.Helper()
	m, err := manifest.Parse([]byte(`{"halyardManifest":1,"vocabulary":"c",
		"decorations":{"tint@1":{"doc":"Colours a chosen value.","appliesTo":["halyard.input@1"],
			"props":{"tone":{"type":"string","default":"","doc":"Tone."}}},
		"other@1":{"doc":"Another.","appliesTo":["halyard.input@1"]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	r := NewRenderers()
	r.Vocabulary(m)
	ChoiceColor(r, "c.tint@1", func(p map[string]any, v string) (TagColor, bool) {
		switch v {
		case "open":
			return TagColor{Foreground: "#ffffff", Background: "#2255aa"}, p["tone"] == "x"
		case "done":
			return TagColor{Foreground: "#fff\x1b[2J", Background: "#00aa00"}, true
		}
		return TagColor{}, false
	})
	return r
}

func TestChoiceColorTags(t *testing.T) {
	r := choiceColorRenderers(t)
	if !r.Caps().Has("c.tint@1") {
		t.Fatal("decoration not in caps")
	}
	choices := []choice{{"open", "Open"}, {"done", "Done"}, {"wip", "In progress"}}
	b := &halyard.Block{ID: "s", Type: "halyard.input@1", Decor: []halyard.Decoration{
		{Name: "c.other@1"}, {Name: "c.tint@1", Props: map[string]any{"tone": "x"}}}}
	tags := r.choiceTags(b, choices)
	// Only checked colours count; a colour with an escape sequence is dropped.
	if len(tags) != 1 || tags["open"].Background != "#2255aa" {
		t.Fatalf("tags %v", tags)
	}
	if got := r.choiceTags(&halyard.Block{ID: "s", Type: "halyard.input@1"}, choices); got != nil {
		t.Errorf("tags without the decoration: %v", got)
	}
	// A prop of the wrong type reads as its default; a hook that panics colours nothing.
	wrong := &halyard.Block{ID: "s", Type: "halyard.input@1", Decor: []halyard.Decoration{{Name: "c.tint@1", Props: map[string]any{"tone": 5}}}}
	if got := r.choiceTags(wrong, choices); got != nil {
		t.Errorf("tags with a wrong prop type: %v", got)
	}
	ChoiceColor(r, "c.other@1", func(p map[string]any, _ string) (TagColor, bool) {
		return TagColor{Foreground: p["tone"].(string)}, true
	})
	other := &halyard.Block{ID: "s", Type: "halyard.input@1", Decor: []halyard.Decoration{{Name: "c.other@1"}}}
	if got := r.choiceTags(other, choices); got != nil {
		t.Errorf("tags from a panicking hook: %v", got)
	}
	r.Remove("c.tint@1")
	if r.Caps().Has("c.tint@1") || r.choiceTags(b, choices) != nil {
		t.Error("removed decoration still colours")
	}
}

func TestChoiceColorDraw(t *testing.T) {
	in := input{Name: "s", Label: "Status", Type: "choice", Value: "open",
		Choices: []choice{{"open", "Open"}, {"done", "Done"}},
		Tags:    map[string]TagColor{"open": {Foreground: "#ffffff", Background: "#2255aa"}}}
	out := newForm("Edit", []input{in}, 60, nil).view(60, 20)
	if !strings.Contains(out, "48;2;34;85;170") {
		t.Errorf("chosen value not coloured: %q", out)
	}
	// The label stays in brackets, so a terminal without colour still shows the choice.
	if !strings.Contains(ansi.Strip(out), "[Open]") {
		t.Errorf("no brackets: %q", ansi.Strip(out))
	}
}
