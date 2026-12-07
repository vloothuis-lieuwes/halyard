package halyard

import (
	"encoding/json"
	"testing"
)

// A file input sends only what the user picked: never a server value,
// readonly or not (spec 6.5.2).
func TestFormValuesFileIgnoresServerValue(t *testing.T) {
	p := &Page{Halyard: Version, Path: "/u", Position: "1", Blocks: []Block{
		{ID: "f", Type: "halyard.input@1", Props: Props{"name": "f", "input": "file", "value": "/etc/passwd", "readonly": true}},
	}, Markup: []Markup{{ID: "form", Kind: "halyard.form@1", Label: "Up", Start: "f", End: "f"}}}
	r, err := NewResolver(p)
	if err != nil {
		t.Fatal(err)
	}
	v, err := r.FormValues("form", nil)
	if err != nil || v["f"] != "" {
		t.Fatalf("no pick: %v %v", v, err)
	}
	if v, _ := r.FormValues("form", map[string]any{"f": "up1"}); v["f"] != "up1" {
		t.Fatalf("pick: %v", v)
	}
}

func TestNeedsInput(t *testing.T) {
	ask := &Outcome{Outcome: Refused, To: "/t/1/why", Refused: []Problem{{Code: CodeNeedsInput}}}
	if to, ok := NeedsInput(ask); !ok || to != "/t/1/why" {
		t.Fatal("needs_input not read")
	}
	for _, o := range []*Outcome{
		{Outcome: Refused, To: "//evil", Refused: []Problem{{Code: CodeNeedsInput}}},
		{Outcome: Refused, Refused: []Problem{{Code: CodeNeedsInput}}},
		{Outcome: Refused, To: "/x", Refused: []Problem{{Code: CodeNeedsInput}, {Code: CodeInvalid}}},
		{Outcome: Stored, To: "/x", Refused: []Problem{{Code: CodeNeedsInput}}},
	} {
		if _, ok := NeedsInput(o); ok {
			t.Errorf("%+v read as needs_input", o)
		}
	}
}

func TestCreated(t *testing.T) {
	b, err := json.Marshal(Created("P-9", "Jan"))
	if err != nil || string(b) != `{"outcome":"stored","choice":{"value":"P-9","label":"Jan"},"dismiss":true}` {
		t.Fatalf("%s %v", b, err)
	}
}

func TestAppInputType(t *testing.T) {
	for _, s := range []string{"acme.color", "halyard-components.datetime", "a1.b-2"} {
		if !AppInputType(s) {
			t.Errorf("%q: want app type", s)
		}
	}
	for _, s := range []string{"", "text", "date", "halyard.color", "a.b.c", "Acme.color", "acme.", ".color", "1a.b", "acme.color@1"} {
		if AppInputType(s) {
			t.Errorf("%q: want no app type", s)
		}
	}
}
