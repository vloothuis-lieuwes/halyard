package halyard

import (
	"encoding/json"
	"testing"

	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

func TestInputHostileTypes(t *testing.T) {
	for _, in := range []string{
		`{"name":"p","input":"relation","source":5}`,
		`{"name":"p","input":"relation","source":["/x"]}`,
		`{"name":"p","input":"longtext","format":{"kind":"markdown"}}`,
		`{"name":"p","input":"longtext","format":true}`,
	} {
		var props map[string]any
		if err := json.Unmarshal([]byte(in), &props); err != nil {
			t.Fatal(err)
		}
		v, problems, _ := baseline.DecodeInputV1(props)
		if len(problems) == 0 || v.Source != "" || v.Format != "" {
			t.Errorf("%s decoded without problems", in)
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
