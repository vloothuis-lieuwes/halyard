package halyard

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestInputHostileTypes(t *testing.T) {
	for _, in := range []string{
		`{"name":"p","label":"P","type":"relation","source":5}`,
		`{"name":"p","label":"P","type":"relation","source":["/x"]}`,
		`{"name":"p","label":"P","type":"longtext","format":{"kind":"markdown"}}`,
		`{"name":"p","label":"P","type":"longtext","format":true}`,
	} {
		var i Input
		if err := json.Unmarshal([]byte(in), &i); err == nil {
			t.Errorf("%s decoded", in)
		}
	}
}

func TestRelationPathLineSeparators(t *testing.T) {
	for text, want := range map[string]string{
		"a\u2028b": "/p?q=a%E2%80%A8b",
		"a\u0085b": "/p?q=a%C2%85b",
		"a\u2029b": "/p?q=a%E2%80%A9b",
		"a\nb":     "/p?q=a%0Ab",
	} {
		if got, ok := RelationPath("/p", text); !ok || got != want {
			t.Errorf("%q: %q %v, want %q", text, got, ok, want)
		}
	}
}

func TestInputHintTextWire(t *testing.T) {
	b, _ := json.Marshal(Input{Name: "c", Type: "text", HintText: "Capitals."})
	if !strings.Contains(string(b), `"hintText":"Capitals."`) {
		t.Fatalf("got %s", b)
	}
	b, _ = json.Marshal(Input{Name: "c", Type: "text"})
	if strings.Contains(string(b), "hintText") {
		t.Fatalf("empty hintText written: %s", b)
	}
}
