package manifest

import (
	"strings"
	"testing"
)

func diffDoc(structs, props, reserved string) string {
	return `{"halyardManifest": 1, "vocabulary": "d",
	  "structs": {"s": {"members": {` + structs + `}}},
	  "blocks": {"b@1": {"doc": "x", "props": {` + props + `}, "reserved": [` + reserved + `]}},
	  "lenses": {"l@1": {"blocks": ["b@1"]}}}`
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
		{"add optional", diffDoc("", "", ""), diffDoc("", optA, ""), "ok block b@1 a: optional member added"},
		{"add core", diffDoc("", "", ""), diffDoc("", coreA, ""), "breaking block b@1 a: core member added"},
		{"remove core", diffDoc("", coreA, ""), diffDoc("", "", ""), "breaking block b@1 a: core member removed"},
		{"remove optional", diffDoc("", optA, ""), diffDoc("", "", ""), "breaking block b@1 a: optional member removed without reserving its name"},
		{"remove and reserve", diffDoc("", optA, ""), diffDoc("", "", `"a"`), "ok block b@1 a: optional member removed and reserved"},
		{"reuse reserved", diffDoc("", "", `"a"`), diffDoc("", optA, ""), "breaking block b@1 a: reserved name reused\nbreaking block b@1 a: reserved name removed"},
		{"core to optional", diffDoc("", coreA, ""), diffDoc("", optA, ""), "ok block b@1 a: core member became optional"},
		{"optional to core", diffDoc("", optA, ""), diffDoc("", coreA, ""), "breaking block b@1 a: optional member became core"},
		{"default", diffDoc("", optA, ""), diffDoc("", `"a": {"type": "string", "default": "x"}`, ""), "breaking block b@1 a: default changed"},
		{"type", diffDoc("", optA, ""), diffDoc("", `"a": {"type": "integer", "default": 0}`, ""), "breaking block b@1 a: type changed"},
		{"list element", diffDoc("", `"a": {"type": "list<string>", "default": []}`, ""), diffDoc("", `"a": {"type": "list<integer>", "default": []}`, ""), "breaking block b@1 a: list element type changed"},
		{"enum add optional", diffDoc("", `"a": {"type": "enum", "values": ["x"], "default": "x"}`, ""), diffDoc("", `"a": {"type": "enum", "values": ["x", "y"], "default": "x"}`, ""), "ok block b@1 a: enum value y added"},
		{"enum remove optional", diffDoc("", `"a": {"type": "enum", "values": ["x", "y"], "default": "x"}`, ""), diffDoc("", `"a": {"type": "enum", "values": ["x"], "default": "x"}`, ""), "ok block b@1 a: enum value y removed"},
		{"enum add core", diffDoc("", `"a": {"type": "enum", "values": ["x"], "role": "core"}`, ""), diffDoc("", `"a": {"type": "enum", "values": ["x", "y"], "role": "core"}`, ""), "breaking block b@1 a: enum value y added"},
		{"enum remove core", diffDoc("", `"a": {"type": "enum", "values": ["x", "y"], "role": "core"}`, ""), diffDoc("", `"a": {"type": "enum", "values": ["x"], "role": "core"}`, ""), "breaking block b@1 a: enum value y removed"},
		{"struct member", diffDoc(optA, "", ""), diffDoc(coreA, "", ""), "breaking struct s a: optional member became core"},
		{"lens lists", diffDoc("", "", ""), strings.Replace(diffDoc("", "", ""), `"blocks": ["b@1"]`, `"blocks": []`, 1), "ok lens l@1: lens types changed"},
		{"remove type", diffDoc("", "", ""), strings.Replace(diffDoc("", "", ""), `"lenses": {"l@1": {"blocks": ["b@1"]}}`, `"lenses": {}`, 1), "breaking lens l@1: type removed"},
		{"add type", strings.Replace(diffDoc("", "", ""), `"lenses": {"l@1": {"blocks": ["b@1"]}}`, `"lenses": {}`, 1), diffDoc("", "", ""), "ok lens l@1: type added"},
		{"vocabulary", diffDoc("", "", ""), strings.Replace(diffDoc("", "", ""), `"vocabulary": "d"`, `"vocabulary": "e"`, 1), "breaking manifest: vocabulary name changed"},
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
