package manifest

import (
	"fmt"
	"strings"
	"testing"
)

const fbBase = `{"halyardManifest": 1, "vocabulary": "fb", "blocks": {
  "old@1": {"props": {"x": {"type": "string", "role": "core"}, "y": {"type": "string", "default": ""}}},
  "new@1": {"props": {"x": {"type": "string", "default": ""}}, "fallback": [%s]}
}, "markup": {"lane@1": {"props": {}}}}`

func fbManifest(entries string) string { return strings.Replace(fbBase, "%s", entries, 1) }

func TestValidateFallback(t *testing.T) {
	cases := []struct{ name, entries, want string }{
		{"ok", `{"to": "fb.old@1", "props": {"x": {"from": "/props/x"}}}`, ""},
		{"empty", ``, "fallback is empty"},
		{"self", `{"to": "fb.new@1"}`, "names the type itself"},
		{"twice", `{"to": "halyard.entry@1"}, {"to": "halyard.entry@1"}`, "listed twice"},
		{"bad name", `{"to": "Old"}`, "not a type name"},
		{"two members", `{"to": "halyard.entry@1", "props": {"text": {"value": "a", "from": "/x"}}}`, "exactly one"},
		{"no member", `{"to": "halyard.entry@1", "props": {"text": {}}}`, "exactly one"},
		{"else without map", `{"to": "halyard.entry@1", "props": {"text": {"from": "/x", "else": "a"}}}`, "else needs map"},
		{"map without from", `{"to": "halyard.entry@1", "props": {"text": {"value": "a", "map": {}}}}`, "belong to from"},
		{"each without to", `{"to": "halyard.entry@1", "props": {"fields": {"each": "/x"}}}`, "each needs to"},
		{"to without each", `{"to": "halyard.entry@1", "props": {"text": {"value": "a", "to": {"value": 1}}}}`, "to belongs to each"},
		{"nested each", `{"to": "halyard.entry@1", "props": {"fields": {"each": "/a", "to": {"object": {"x": {"each": "/b", "to": {"value": 1}}}}}}}`, "each inside each"},
		{"bad pointer", `{"to": "halyard.entry@1", "props": {"text": {"from": "props/x"}}}`, "bad JSON pointer"},
		{"bad escape", `{"to": "halyard.entry@1", "props": {"text": {"from": "/a~2"}}}`, "bad JSON pointer"},
		{"open template", `{"to": "halyard.entry@1", "props": {"text": {"template": "a {/x"}}}`, "unclosed"},
		{"lone brace", `{"to": "halyard.entry@1", "props": {"text": {"template": "{/x}}"}}}`, "lone }"},
		{"template pointer", `{"to": "halyard.entry@1", "props": {"text": {"template": "{x}"}}}`, "bad JSON pointer"},
		{"escapes", `{"to": "halyard.entry@1", "props": {"text": {"template": "{{a}} {/x}"}}}`, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Parse([]byte(fbManifest(c.entries)))
			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestValidateFallbackOnLens(t *testing.T) {
	_, err := Parse([]byte(`{"halyardManifest": 1, "vocabulary": "fb", "lenses": {"l@1": {"fallback": [{"to": "fb.m@1"}]}}}`))
	if err == nil || !strings.Contains(err.Error(), "only a block type") {
		t.Fatal(err)
	}
}

func TestCatalogFallback(t *testing.T) {
	cases := []struct{ name, entries, want string }{
		{"ok", `{"to": "fb.old@1", "props": {"x": {"from": "/props/x"}}}`, ""},
		{"not in set", `{"to": "fb.gone@1"}`, "not in the set"},
		{"other kind", `{"to": "fb.lane@1"}`, "target is a markup"},
		{"unknown member", `{"to": "fb.old@1", "props": {"x": {"value": "a"}, "z": {"value": 1}}}`, "z is not a member"},
		{"core not given", `{"to": "fb.old@1", "props": {"y": {"value": "a"}}}`, "core member x"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := NewCatalog(MustParse([]byte(fbManifest(c.entries))))
			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestCatalogFallbackCycle(t *testing.T) {
	m := MustParse([]byte(`{"halyardManifest": 1, "vocabulary": "fb", "blocks": {
	  "a@1": {"fallback": [{"to": "fb.b@1"}]}, "b@1": {"fallback": [{"to": "fb.a@1"}]}}}`))
	if _, err := NewCatalog(m); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatal(err)
	}
}

func TestCandidatesBudget(t *testing.T) {
	// A chain of 6 types: only routes of at most MaxRoute steps count.
	m := MustParse([]byte(`{"halyardManifest": 1, "vocabulary": "fb", "blocks": {
	  "c@6": {"fallback": [{"to": "fb.c@5"}]}, "c@5": {"fallback": [{"to": "fb.c@4"}]},
	  "c@4": {"fallback": [{"to": "fb.c@3"}]}, "c@3": {"fallback": [{"to": "fb.c@2"}]},
	  "c@2": {"fallback": [{"to": "halyard.entry@1"}]}}}`))
	cat := MustCatalog(m)
	if got := cat.Candidates("fb.c@5", Caps{}); len(got) != 1 || len(got[0]) != 4 {
		t.Fatalf("c@5: %v", got)
	}
	if got := cat.Candidates("fb.c@6", Caps{}); len(got) != 0 {
		t.Fatalf("c@6: %v", got)
	}
}

func TestTemplateText(t *testing.T) {
	cases := map[float64]string{1e21: "1e+21", 1.5e-7: "1.5e-7", 1e-6: "0.000001", 2: "2", 0.1: "0.1", -3.25: "-3.25"}
	for f, want := range cases {
		if got := TemplateText(f); got != want {
			t.Errorf("%v: got %q, want %q", f, got, want)
		}
	}
	if got := TemplateText(int64(-7)); got != "-7" {
		t.Error(got)
	}
}

func TestResolve(t *testing.T) {
	v := map[string]any{"a": []any{"x", "y"}, "b/c": 1, "d~e": 2, "": 3}
	cases := []struct {
		ptr  string
		want any
		ok   bool
	}{
		{"/a/1", "y", true}, {"/a/01", nil, false}, {"/a/-", nil, false}, {"/a/2", nil, false},
		{"/b~1c", 1, true}, {"/d~0e", 2, true}, {"/", 3, true}, {"/a/0/x", nil, false},
	}
	for _, c := range cases {
		got, ok := Resolve(v, c.ptr)
		if ok != c.ok || ok && got != c.want {
			t.Errorf("%s: got %v %v", c.ptr, got, ok)
		}
	}
}

func TestFallbackJSONRoundTrip(t *testing.T) {
	src := fbManifest(`{"to": "halyard.entry@1", "props": {"fields": {"value": null}, "text": {"from": "/x", "map": {}, "else": "a"}}},
	  {"to": "fb.old@1", "props": {"x": {"value": "a"}, "y": {"object": {}}}}`)
	m := MustParse([]byte(src))
	b, err := m.JSON()
	if err != nil {
		t.Fatal(err)
	}
	again, err := Parse(b)
	if err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	b2, _ := again.JSON()
	if string(b) != string(b2) || !strings.Contains(string(b), `"object":{}`) || !strings.Contains(string(b), `"value":null`) {
		t.Fatalf("%s\n%s", b, b2)
	}
}

func TestValidateFallbackEntryLimit(t *testing.T) {
	var es []string
	for i := 1; i <= MaxFallbackEntries+1; i++ {
		es = append(es, fmt.Sprintf(`{"to": "t@%d"}`, i))
	}
	_, err := Parse([]byte(fbManifest(strings.Join(es, ","))))
	if err == nil || !strings.Contains(err.Error(), "more than 8 entries") {
		t.Fatal(err)
	}
}

// TestCandidatesWorstCase builds the widest set the limits allow: 8 entries
// per type, 4 levels deep, and caps that render only the deepest level.
func TestCandidatesWorstCase(t *testing.T) {
	var sb strings.Builder
	sb.WriteString(`{"halyardManifest": 1, "vocabulary": "fb", "blocks": {`)
	name := func(level, i int) string { return fmt.Sprintf("l%d-%d@1", level, i) }
	entries := func(level int) string {
		var es []string
		for i := 0; i < MaxFallbackEntries; i++ {
			es = append(es, fmt.Sprintf(`{"to": "fb.%s"}`, name(level, i)))
		}
		return strings.Join(es, ",")
	}
	fmt.Fprintf(&sb, `"root@1": {"fallback": [%s]}`, entries(1))
	for level := 1; level <= 3; level++ {
		for i := 0; i < MaxFallbackEntries; i++ {
			fmt.Fprintf(&sb, `, %q: {"fallback": [%s]}`, name(level, i), entries(level+1))
		}
	}
	for i := 0; i < MaxFallbackEntries; i++ {
		fmt.Fprintf(&sb, `, %q: {}`, name(4, i))
	}
	sb.WriteString(`}}`)
	cat := MustCatalog(MustParse([]byte(sb.String())))
	caps, _ := NewCaps("fb." + name(4, 7))
	got := cat.Candidates("fb.root@1", caps)
	if len(got) == 0 || len(got) > MaxApplications || len(got[0]) != 4 {
		t.Fatalf("%d candidates", len(got))
	}
	none, _ := NewCaps()
	if got := cat.Candidates("fb.root@1", none); len(got) != 0 {
		t.Fatalf("%d candidates without caps", len(got))
	}
}
