package manifest

import (
	"strings"
	"testing"
)

func diffDoc(structs, props, reserved string) string {
	return `{"halyardManifest": 1, "vocabulary": "d",
	  "structs": {"s": {"members": {` + structs + `}}},
	  "blocks": {"b@1": {"doc": "x", "props": {` + props + `}, "reserved": [` + reserved + `]}},
	  "lenses": {"l@1": {"blocks": ["d.b@1"]}}}`
}

const (
	optA  = `"a": {"type": "string", "default": ""}`
	coreA = `"a": {"type": "string", "role": "core"}`
)

func TestDiff(t *testing.T) {
	cases := []struct {
		name     string
		old, new string
		want     string
	}{
		{"same", diffDoc("", optA, ""), diffDoc("", optA, ""), ""},
		{"doc only", diffDoc("", optA, ""), strings.Replace(diffDoc("", optA, ""), `"doc": "x"`, `"doc": "y"`, 1), ""},
		{"add optional", diffDoc("", "", ""), diffDoc("", optA, ""), "ok block d.b@1 a: optional member added"},
		{"add core", diffDoc("", "", ""), diffDoc("", coreA, ""), "breaking block d.b@1 a: core member added"},
		{"remove core", diffDoc("", coreA, ""), diffDoc("", "", ""), "breaking block d.b@1 a: core member removed"},
		{"remove optional", diffDoc("", optA, ""), diffDoc("", "", ""), "breaking block d.b@1 a: optional member removed without reserving its name"},
		{"remove and reserve", diffDoc("", optA, ""), diffDoc("", "", `"a"`), "ok block d.b@1 a: optional member removed and reserved"},
		{"reuse reserved", diffDoc("", "", `"a"`), diffDoc("", optA, ""), "breaking block d.b@1 a: reserved name reused\nbreaking block d.b@1 a: reserved name removed"},
		{"core to optional", diffDoc("", coreA, ""), diffDoc("", optA, ""), "ok block d.b@1 a: core member became optional"},
		{"optional to core", diffDoc("", optA, ""), diffDoc("", coreA, ""), "breaking block d.b@1 a: optional member became core"},
		{"default", diffDoc("", optA, ""), diffDoc("", `"a": {"type": "string", "default": "x"}`, ""), "breaking block d.b@1 a: default changed"},
		{"type", diffDoc("", optA, ""), diffDoc("", `"a": {"type": "integer", "default": 0}`, ""), "breaking block d.b@1 a: type changed"},
		{"list element", diffDoc("", `"a": {"type": "list<string>", "default": []}`, ""), diffDoc("", `"a": {"type": "list<integer>", "default": []}`, ""), "breaking block d.b@1 a: list element type changed"},
		{"enum add optional", diffDoc("", `"a": {"type": "enum", "values": ["x"], "default": "x"}`, ""), diffDoc("", `"a": {"type": "enum", "values": ["x", "y"], "default": "x"}`, ""), "ok block d.b@1 a: enum value y added"},
		{"enum remove optional", diffDoc("", `"a": {"type": "enum", "values": ["x", "y"], "default": "x"}`, ""), diffDoc("", `"a": {"type": "enum", "values": ["x"], "default": "x"}`, ""), "ok block d.b@1 a: enum value y removed"},
		{"enum add core", diffDoc("", `"a": {"type": "enum", "values": ["x"], "role": "core"}`, ""), diffDoc("", `"a": {"type": "enum", "values": ["x", "y"], "role": "core"}`, ""), "breaking block d.b@1 a: enum value y added"},
		{"enum remove core", diffDoc("", `"a": {"type": "enum", "values": ["x", "y"], "role": "core"}`, ""), diffDoc("", `"a": {"type": "enum", "values": ["x"], "role": "core"}`, ""), "breaking block d.b@1 a: enum value y removed"},
		{"struct member", diffDoc(optA, "", ""), diffDoc(coreA, "", ""), "breaking struct s a: optional member became core"},
		{"lens lists", diffDoc("", "", ""), strings.Replace(diffDoc("", "", ""), `"blocks": ["d.b@1"]`, `"blocks": []`, 1), "ok lens d.l@1: lens types changed"},
		{"remove type", diffDoc("", "", ""), strings.Replace(diffDoc("", "", ""), `"lenses": {"l@1": {"blocks": ["d.b@1"]}}`, `"lenses": {}`, 1), "breaking lens d.l@1: type removed"},
		{"add type", strings.Replace(diffDoc("", "", ""), `"lenses": {"l@1": {"blocks": ["d.b@1"]}}`, `"lenses": {}`, 1), diffDoc("", "", ""), "ok lens d.l@1: type added"},
		{"vocabulary", diffDoc("", "", ""), strings.Replace(strings.Replace(diffDoc("", "", ""), `"vocabulary": "d"`, `"vocabulary": "e"`, 1), `"d.b@1"`, `"e.b@1"`, 1), "breaking manifest: vocabulary name changed\nok lens e.l@1: lens types changed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := Diff(parseT(t, tc.old), parseT(t, tc.new))
			var lines []string
			for _, f := range fs {
				lines = append(lines, f.String())
			}
			if got := strings.Join(lines, "\n"); got != tc.want {
				t.Fatalf("got\n%s\nwant\n%s", got, tc.want)
			}
			if Breaking(fs) != strings.Contains(tc.want, "breaking") {
				t.Fatal("Breaking disagrees")
			}
		})
	}
}

func TestDiffStructs(t *testing.T) {
	old := parseT(t, `{"halyardManifest": 1, "vocabulary": "d", "structs": {"s": {}}}`)
	now := parseT(t, `{"halyardManifest": 1, "vocabulary": "d", "structs": {"t": {}}}`)
	fs := Diff(old, now)
	if len(fs) != 2 || fs[0].String() != "breaking struct s: struct removed" || fs[1].String() != "ok struct t: struct added" {
		t.Fatalf("%v", fs)
	}
}

func decorDoc(decorations string) string {
	return `{"halyardManifest": 1, "vocabulary": "d",
	  "blocks": {"b@1": {}}, "markup": {"m@1": {}},
	  "decorations": {` + decorations + `}}`
}

func TestDiffActions(t *testing.T) {
	doc := func(actions string) string {
		return `{"halyardManifest": 1, "vocabulary": "d", "actions": {` + actions + `}}`
	}
	cases := []struct{ name, old, new, want string }{
		{"add kind", doc(""), doc(`"x@1": {}`), "ok action d.x@1: type added"},
		{"remove kind", doc(`"x@1": {}, "x@2": {}`), doc(`"x@2": {}`), "breaking action d.x@1: type removed"},
		{"add core prop", doc(`"x@1": {}`), doc(`"x@1": {"props": {"a": {"type": "string", "role": "core"}}}`), "breaking action d.x@1 a: core member added"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var lines []string
			for _, f := range Diff(parseT(t, tc.old), parseT(t, tc.new)) {
				lines = append(lines, f.String())
			}
			if got := strings.Join(lines, "\n"); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDiffDecorations(t *testing.T) {
	cases := []struct {
		name     string
		old, new string
		want     string
	}{
		{"add decoration", decorDoc(""), decorDoc(`"x@1": {}`), "ok decoration d.x@1: type added"},
		{"add version", decorDoc(`"x@1": {}`), decorDoc(`"x@1": {}, "x@2": {}`), "ok decoration d.x@2: type added"},
		{"remove version", decorDoc(`"x@1": {}, "x@2": {}`), decorDoc(`"x@2": {}`), "breaking decoration d.x@1: type removed"},
		{"widen list", decorDoc(`"x@1": {"appliesTo": ["d.b@1"]}`), decorDoc(`"x@1": {"appliesTo": ["d.b@1", "markup"]}`),
			"ok decoration d.x@1: appliesTo widened: markup added"},
		{"widen to category", decorDoc(`"x@1": {"appliesTo": ["d.b@1"]}`), decorDoc(`"x@1": {"appliesTo": ["block"]}`),
			"ok decoration d.x@1: appliesTo widened: block added"},
		{"widen to all", decorDoc(`"x@1": {"appliesTo": ["block"]}`), decorDoc(`"x@1": {}`),
			"ok decoration d.x@1: appliesTo widened to every block and markup"},
		{"narrow list", decorDoc(`"x@1": {"appliesTo": ["block", "markup"]}`), decorDoc(`"x@1": {"appliesTo": ["markup"]}`),
			"breaking decoration d.x@1: appliesTo narrowed: block removed"},
		{"narrow category to type", decorDoc(`"x@1": {"appliesTo": ["markup"]}`), decorDoc(`"x@1": {"appliesTo": ["d.m@1"]}`),
			"breaking decoration d.x@1: appliesTo narrowed: markup removed"},
		{"narrow from all", decorDoc(`"x@1": {}`), decorDoc(`"x@1": {"appliesTo": ["block", "markup"]}`),
			"breaking decoration d.x@1: appliesTo narrowed from every block and markup"},
		{"baseline type covered by category", decorDoc(`"x@1": {"appliesTo": ["halyard.section@1"]}`), decorDoc(`"x@1": {"appliesTo": ["markup"]}`),
			"ok decoration d.x@1: appliesTo widened: markup added"},
		{"props follow member rules", decorDoc(`"x@1": {}`), decorDoc(`"x@1": {"props": {"a": {"type": "string", "role": "core"}}}`),
			"breaking decoration d.x@1 a: core member added"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := Diff(parseT(t, tc.old), parseT(t, tc.new))
			var lines []string
			for _, f := range fs {
				lines = append(lines, f.String())
			}
			if got := strings.Join(lines, "\n"); got != tc.want {
				t.Fatalf("got\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

func TestDiffFallback(t *testing.T) {
	old := MustParse([]byte(`{"halyardManifest": 1, "vocabulary": "d", "blocks": {"a@2": {}}}`))
	cur := MustParse([]byte(`{"halyardManifest": 1, "vocabulary": "d", "blocks": {"a@2": {"fallback": [{"to": "halyard.entry@1"}]}}}`))
	fs := Diff(old, cur)
	if len(fs) != 1 || fs[0].Breaking || fs[0].Rule != "fallback changed" {
		t.Fatalf("%v", fs)
	}
}
