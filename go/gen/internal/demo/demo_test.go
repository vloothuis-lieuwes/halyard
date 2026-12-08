package demo

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

func TestDecodeEncode(t *testing.T) {
	var props map[string]any
	in := `{"owner": "ann", "facts": [{"label": "P", "value": "1"}, {"value": "x"}],
	  "tone": "loud", "count": 2.5, "span": {"start": "a"}, "tags": ["a", "c"]}`
	if err := json.Unmarshal([]byte(in), &props); err != nil {
		t.Fatal(err)
	}
	v, problems, ok := DecodeCardV1(props)
	if !ok || len(problems) != 4 {
		t.Fatalf("ok %v, problems %+v", ok, problems)
	}
	want := CardV1{
		Count: -1, Facts: []baseline.Field{{Label: "P", Value: "1"}}, Owner: "ann", Ratio: 0.5,
		Span: &Span{Start: "a"}, Spans: []Span{}, Tags: []string{"a"}, Tone: CardV1ToneNeutral,
	}
	if !reflect.DeepEqual(v, want) {
		t.Fatalf("got %+v", v)
	}
	again, problems, ok := DecodeCardV1(v.Encode())
	if !ok || len(problems) != 0 || !reflect.DeepEqual(again, v) {
		t.Fatalf("round trip: %v %+v %+v", ok, problems, again)
	}
}

func TestMissingCore(t *testing.T) {
	v, problems, ok := DecodeCardV1(nil)
	if ok || len(problems) != 1 || problems[0].Code != "missing" || v.Span != nil {
		t.Fatalf("%v %+v %+v", ok, problems, v)
	}
	if _, ok := v.Encode()["span"]; ok {
		t.Fatal("absent struct encoded")
	}
}

func TestDecoration(t *testing.T) {
	v, problems, ok := DecodeGlowV1(map[string]any{"tone": "loud"})
	if !ok || len(problems) != 1 || v.Tone != GlowV1ToneNeutral {
		t.Fatalf("%v %+v %+v", ok, problems, v)
	}
	if _, _, ok := DecodeEdgeV1(nil); ok {
		t.Fatal("edge without width decoded")
	}
	if !reflect.DeepEqual(Decorations, []string{TypeEdgeV1, TypeGlowV1}) {
		t.Fatalf("decorations: %v", Decorations)
	}
	if e := (EdgeV1{Width: 2}).Encode(); e["width"] != int64(2) {
		t.Fatalf("encode: %v", e)
	}
}

// An unset optional enum encodes as its default, so the encoded props
// decode without problems.
func TestUnsetEnumEncodesDefault(t *testing.T) {
	props := CardV1{Owner: "x"}.Encode()
	if props["tone"] != "neutral" {
		t.Fatalf("tone = %#v, want neutral", props["tone"])
	}
	if _, problems, ok := DecodeCardV1(props); !ok || len(problems) != 0 {
		t.Fatalf("decode = %v %v", ok, problems)
	}
}
