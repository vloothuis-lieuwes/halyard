package manifest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func parseT(t *testing.T, s string) *Manifest {
	t.Helper()
	m, err := Parse([]byte(s))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return m
}

func blockManifest(props string) string {
	return `{"halyardManifest": 1, "vocabulary": "demo", "structs": {
	  "span": {"members": {"start": {"type": "string", "role": "core"}}},
	  "pair": {"members": {"a": {"type": "span"}}}
	}, "blocks": {"card@1": {"props": ` + props + `}}}`
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name, props string
		want        string
	}{
		{"core", `{"x": {"type": "string", "role": "core"}}`, ""},
		{"optional", `{"x": {"type": "integer", "default": 3}}`, ""},
		{"struct optional", `{"x": {"type": "span"}}`, ""},
		{"baseline struct", `{"x": {"type": "list<halyard.field>", "default": []}}`, ""},
		{"list enum", `{"x": {"type": "list<enum>", "values": ["a"], "default": ["a"]}}`, ""},
		{"core with default", `{"x": {"type": "string", "role": "core", "default": ""}}`, "core member has no default"},
		{"optional no default", `{"x": {"type": "string"}}`, "needs a default"},
		{"struct default", `{"x": {"type": "span", "default": {}}}`, "default is absent"},
		{"bad default", `{"x": {"type": "integer", "default": 1.5}}`, "does not match"},
		{"enum default", `{"x": {"type": "enum", "values": ["a"], "default": "b"}}`, "does not match"},
		{"enum no values", `{"x": {"type": "enum", "default": "a"}}`, "needs values"},
		{"values on string", `{"x": {"type": "string", "values": ["a"], "default": "a"}}`, "not an enum"},
		{"list of list", `{"x": {"type": "list<list<string>>", "default": []}}`, "list of lists"},
		{"unknown struct", `{"x": {"type": "nope"}}`, "unknown struct"},
		{"bad member name", `{"X": {"type": "string", "role": "core"}}`, "bad member name"},
		{"bad role", `{"x": {"type": "string", "role": "main"}}`, "bad role"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(blockManifest(tc.props)))
			checkErr(t, err, tc.want)
		})
	}
}

func checkErr(t *testing.T, err error, want string) {
	t.Helper()
	switch {
	case want == "" && err != nil:
		t.Fatalf("unexpected error: %v", err)
	case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
		t.Fatalf("want %q, got %v", want, err)
	}
}

func TestValidateCycles(t *testing.T) {
	cases := map[string]string{
		"self through list": `"loop": {"members": {"next": {"type": "list<loop>", "default": []}}}`,
		"two structs":       `"a": {"members": {"b": {"type": "b"}}}, "b": {"members": {"a": {"type": "a"}}}`,
	}
	for name, structs := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(`{"halyardManifest": 1, "vocabulary": "d", "structs": {` + structs + `}}`))
			checkErr(t, err, "contains itself")
		})
	}
	t.Run("baseline prefix in the baseline", func(t *testing.T) {
		_, err := Parse([]byte(`{"halyardManifest": 1, "vocabulary": "halyard", "structs": {"a": {"members": {"x": {"type": "halyard.a", "role": "core"}}}}}`))
		checkErr(t, err, "contains itself")
	})
	for name, doc := range map[string]string{
		"null member": `{"halyardManifest": 1, "vocabulary": "d", "structs": {"a": {"members": {"x": null}}}}`,
		"null struct": `{"halyardManifest": 1, "vocabulary": "d", "structs": {"a": null, "b": {"members": {"x": {"type": "list<a>", "default": [{}]}}}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(doc))
			checkErr(t, err, "null")
		})
	}
	t.Run("list default of itself", func(t *testing.T) {
		_, err := Parse([]byte(`{"halyardManifest": 1, "vocabulary": "d", "structs": {"a": {"members": {"x": {"type": "list<a>", "default": [{}]}}}}}`))
		checkErr(t, err, "contains itself")
	})
}

// chain returns a manifest of n structs, each with a list default of two
// objects of the next struct, with bad as the value of each object's member.
func chain(n int, bad string) []byte {
	var b strings.Builder
	b.WriteString(`{"halyardManifest": 1, "vocabulary": "d", "structs": {`)
	for i := range n {
		if i > 0 {
			b.WriteString(",")
		}
		if i == n-1 {
			fmt.Fprintf(&b, `"s%d": {}`, i)
			continue
		}
		obj := "{}"
		if bad != "" {
			obj = `{"next": ` + bad + `}`
		}
		fmt.Fprintf(&b, `"s%d": {"members": {"next": {"type": "list<s%d>", "default": [%s, %s]}}}`, i, i+1, obj, obj)
	}
	b.WriteString("}}")
	return []byte(b.String())
}

func TestValidateTotalDefaultSize(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"halyardManifest": 1, "vocabulary": "d", "structs": {"t": {"members": {"x": {"type": "list<integer>", "default": [` +
		strings.Repeat("0,", 9000) + `0]}}}, "s": {"members": {`)
	for i := range 12 {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `"m%d": {"type": "list<t>", "default": [{}]}`, i)
	}
	b.WriteString("}}}}")
	_, err := Parse([]byte(b.String()))
	checkErr(t, err, "the defaults expand to more than 100000 values in total")
}

func TestDecodeReusesDefaults(t *testing.T) {
	doc := `{"halyardManifest": 1, "vocabulary": "d",
		"structs": {"t": {"members": {"x": {"type": "list<integer>", "default": [` + strings.Repeat("0,", 8999) + `0]}}}},
		"blocks": {"b@1": {"props": {"items": {"type": "list<t>", "default": []}}}}}`
	m, err := Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	items := make([]any, 1000)
	for i := range items {
		items[i] = map[string]any{}
	}
	start := time.Now()
	r, _ := m.Decode(KindBlock, "d.b@1", map[string]any{"items": items})
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Fatalf("decode took %v", d)
	}
	got := r.Value["items"].([]any)
	if len(got) != 1000 || len(got[999].(map[string]any)["x"].([]any)) != 9000 {
		t.Fatalf("decode result: %d items", len(got))
	}
}

// TestValidateWideDefault checks that counting a default does not take
// time per member for each object of a wide struct.
func TestValidateWideDefault(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"halyardManifest": 1, "vocabulary": "d", "structs": {"w": {"members": {`)
	for i := range 2000 {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `"m%d": {"type": "integer", "default": 0}`, i)
	}
	b.WriteString(`}}, "s": {"members": {"x": {"type": "list<w>", "default": [` + strings.Repeat("{},", 19999) + `{}]}}}}}`)
	start := time.Now()
	_, err := Parse([]byte(b.String()))
	checkErr(t, err, "default expands to more than 10000 values")
	if d := time.Since(start); d > time.Second {
		t.Fatalf("took %v", d)
	}
}

func TestValidateDefaultSize(t *testing.T) {
	_, err := Parse(chain(12, ""))
	checkErr(t, err, "")
	for _, bad := range []string{"", "0"} {
		start := time.Now()
		_, err = Parse(chain(40, bad))
		checkErr(t, err, "default expands to more than 10000 values")
		if d := time.Since(start); d > time.Second {
			t.Fatalf("bad %q: took %v", bad, d)
		}
	}
}

func TestValidateTypes(t *testing.T) {
	cases := []struct{ name, doc, want string }{
		{"not canonical", `{"halyardManifest": 1, "vocabulary": "d", "blocks": {"card": {}}}`, "name@major"},
		{"same name twice", `{"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {}}, "links": {"x@1": {}}}`, "also used"},
		{"lists on a block", `{"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {"blocks": ["d.y@1"]}}}`, "only a lens"},
		{"reserved member", `{"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {"props": {"a": {"type": "string", "role": "core"}}, "reserved": ["a"]}}}`, "is a member"},
		{"reserved twice", `{"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {"reserved": ["a", "a"]}}}`, "twice"},
		{"bad vocabulary", `{"halyardManifest": 1, "vocabulary": "D"}`, "vocabulary"},
		{"format", `{"halyardManifest": 2, "vocabulary": "d"}`, "halyardManifest"},
		{"decoration", `{"halyardManifest": 1, "vocabulary": "d", "decorations": {"x@1": {"appliesTo": ["block", "d.lane@1"]}}}`, ""},
		{"appliesTo on a block", `{"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {"appliesTo": ["block"]}}}`, "only a decoration"},
		{"empty appliesTo", `{"halyardManifest": 1, "vocabulary": "d", "decorations": {"x@1": {"appliesTo": []}}}`, "is empty"},
		{"bad appliesTo", `{"halyardManifest": 1, "vocabulary": "d", "decorations": {"x@1": {"appliesTo": ["link"]}}}`, "neither"},
		{"appliesTo twice", `{"halyardManifest": 1, "vocabulary": "d", "decorations": {"x@1": {"appliesTo": ["block", "block"]}}}`, "twice"},
		{"type name not lower case", `{"halyardManifest": 1, "vocabulary": "d", "blocks": {"Card@1": {}}}`, "name@major"},
		{"decoration name clash", `{"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {}}, "decorations": {"x@1": {}}}`, "also used"},
		{"action kind", `{"halyardManifest": 1, "vocabulary": "d", "actions": {"share@1": {"props": {"text": {"type": "string", "role": "core"}}}}}`, ""},
		{"action kind name clash", `{"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {}}, "actions": {"x@1": {}}}`, "also used"},
		{"core kind as a name", `{"halyardManifest": 1, "vocabulary": "d", "actions": {"open@1": {}}}`, ""},
		{"full name as a key", `{"halyardManifest": 1, "vocabulary": "d", "blocks": {"d.x@1": {}}}`, "name@major"},
		{"short reference", `{"halyardManifest": 1, "vocabulary": "d", "lenses": {"l@1": {"blocks": ["x@1"]}}}`, "not a type name"},
		{"requires halyard", `{"halyardManifest": 1, "vocabulary": "d", "requires": ["halyard"]}`, "implied"},
		{"requires self", `{"halyardManifest": 1, "vocabulary": "d", "requires": ["d"]}`, "own vocabulary"},
		{"requires twice", `{"halyardManifest": 1, "vocabulary": "d", "requires": ["e", "e"]}`, "twice"},
		{"unrequired reference", `{"halyardManifest": 1, "vocabulary": "d", "lenses": {"l@1": {"blocks": ["e.x@1"]}}}`, "not in requires"},
		{"unrequired struct", `{"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {"props": {"a": {"type": "e.s"}}}}}`, "not in requires"},
		{"appliesTo on an action kind", `{"halyardManifest": 1, "vocabulary": "d", "actions": {"x@1": {"appliesTo": ["block"]}}}`, "only a decoration"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.doc))
			checkErr(t, err, tc.want)
		})
	}
}

func TestParseRejectsUnknownMembers(t *testing.T) {
	if _, err := Parse([]byte(`{"halyardManifest": 1, "vocabulary": "d", "extra": 1}`)); err == nil {
		t.Fatal("want error")
	}
}

func TestBaselineMatchesSpec(t *testing.T) {
	spec, err := os.ReadFile("../../../spec/manifests/halyard.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(spec, BaselineJSON()) {
		t.Fatal("manifest/halyard.json differs from spec/manifests/halyard.json: copy it")
	}
	if err := Baseline().Validate(); err != nil {
		t.Fatal(err)
	}
}

const demo = `{"halyardManifest": 1, "vocabulary": "demo",
  "structs": {"span": {"members": {"start": {"type": "string", "role": "core"}}}},
  "blocks": {"card@1": {"props": {
    "fields": {"type": "list<halyard.field>", "default": []},
    "span": {"type": "span"},
    "n": {"type": "integer", "default": 0}}}},
  "links": {"depends@1": {}}}`

func TestCatalog(t *testing.T) {
	m := parseT(t, demo)
	c, err := NewCatalog(m)
	if err != nil {
		t.Fatal(err)
	}
	types := c.Types()
	if types[0].Name != "halyard.entry@1" || types[len(types)-1].Name != "demo.depends@1" {
		t.Fatalf("order: %+v", types)
	}
	if k, _, ok := c.Lookup("demo.card@1"); !ok || k != KindBlock {
		t.Fatal("lookup card")
	}
	pt, ok := c.PropTypes("demo.card@1")
	if !ok || pt["fields"] != "list<halyard.field>" || pt["span"] != "demo.span" || pt["n"] != "integer" {
		t.Fatalf("prop types: %v", pt)
	}
	if _, ok := c.PropTypes("demo.depends@1"); ok {
		t.Fatal("prop types of a link")
	}
	if _, found := c.Decode(KindLink, "demo.card@1", nil); found {
		t.Fatal("decode with the wrong kind")
	}
	data, _ := c.CatalogJSON()
	if !strings.HasPrefix(string(data), `{"types":[{"kind":"block","name":"halyard.entry@1"}`) {
		t.Fatalf("catalog json: %s", data)
	}
}

func TestCatalogRejects(t *testing.T) {
	dupVocab := parseT(t, `{"halyardManifest": 1, "vocabulary": "demo"}`)
	baseClash := parseT(t, `{"halyardManifest": 1, "vocabulary": "halyard"}`)
	needs := parseT(t, `{"halyardManifest": 1, "vocabulary": "x", "requires": ["y"], "lenses": {"l@1": {"blocks": ["y.b@1"]}}}`)
	y := parseT(t, `{"halyardManifest": 1, "vocabulary": "y", "requires": ["x"]}`)
	yNoB := parseT(t, `{"halyardManifest": 1, "vocabulary": "y"}`)
	cases := map[string][]*Manifest{
		"vocabulary twice": {parseT(t, demo), dupVocab},
		"named halyard":    {baseClash},
		"missing requires": {needs},
		"requires cycle":   {needs, y},
		"unresolved ref":   {needs, yNoB},
		"nil":              {nil},
		"invalid":          {{HalyardManifest: 2, Vocabulary: "x"}},
	}
	for name, ms := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := NewCatalog(ms...); err == nil {
				t.Fatal("want error")
			}
		})
	}
}

func TestCaps(t *testing.T) {
	c, err := ParseCaps("demo.card@1,demo.depends@2,nav@1,later@1")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"demo.card@1": true, "card@1": false, "demo.depends@1": false, "demo.depends@2": true, "nav@1": true, "later@1": false, "halyard.related@1": true} {
		if c.Has(name) != want {
			t.Errorf("Has(%s) = %v", name, !want)
		}
	}
	if c.String() != "demo.card@1,demo.depends@2,nav@1" {
		t.Fatalf("string: %s", c.String())
	}
	bad := []string{"card", "x.Card@1", "a.b@1,,a.c@1", ",", "a.b@0", strings.Repeat("a.b@1,", 256) + "a.b@1", "a.b@" + strings.Repeat("1", 4097)}
	for _, s := range bad {
		if _, err := ParseCaps(s); err != ErrBadCaps {
			t.Errorf("ParseCaps(%.20q): %v", s, err)
		}
	}
	if FormatCaps([]string{"b.b@1", "a.a@1", "b.b@1"}) != "a.a@1,b.b@1" {
		t.Fatal("format caps")
	}
	if strings.Join(BaselineNames(), ",") != "halyard.entry@1,halyard.form@1,halyard.input@1,halyard.related@1,halyard.section@1" {
		t.Fatalf("baseline names: %v", BaselineNames())
	}
}

func TestCatalogCrossVocabulary(t *testing.T) {
	ui := parseT(t, `{"halyardManifest": 1, "vocabulary": "ui", "structs": {"span": {"members": {"start": {"type": "string", "role": "core"}}}},
	  "blocks": {"card@1": {}}}`)
	charts := parseT(t, `{"halyardManifest": 1, "vocabulary": "charts", "requires": ["ui"],
	  "blocks": {"bar@1": {"props": {"s": {"type": "ui.span"}, "l": {"type": "list<ui.span>", "default": []}}}},
	  "lenses": {"l@1": {"blocks": ["ui.card@1"]}},
	  "decorations": {"d@1": {"appliesTo": ["other.x@1"]}}}`)
	c, err := NewCatalog(charts, ui)
	if err != nil {
		t.Fatal(err)
	}
	if ms := c.Manifests(); ms[1].Vocabulary != "charts" || ms[2].Vocabulary != "ui" {
		t.Fatal("catalog order")
	}
	r, _ := c.Decode(KindBlock, "charts.bar@1", map[string]any{"s": map[string]any{"start": "a"}, "l": []any{map[string]any{}}})
	if !r.OK || len(r.Problems) != 1 || Object(r.Value["s"])["start"] != "a" {
		t.Fatalf("decode: %+v", r)
	}
}

func TestDecodeGoValues(t *testing.T) {
	m := parseT(t, demo)
	r, _ := m.Decode(KindBlock, "demo.card@1", map[string]any{
		"n":      int32(4),
		"fields": []map[string]any{{"field": "f", "label": "F", "value": "v"}},
		"span":   map[string]string{"start": "x"},
	})
	if !r.OK || len(r.Problems) != 0 || r.Value["n"] != int64(4) {
		t.Fatalf("decode: %+v", r)
	}
	if len(r.Value["fields"].([]any)) != 1 || Object(r.Value["span"])["start"] != "x" {
		t.Fatalf("decode: %+v", r.Value)
	}
}

func TestDecodeIntegerRange(t *testing.T) {
	m := parseT(t, demo)
	for _, v := range []any{float64(1 << 54), 1.5, json.Number("9007199254740993")} {
		r, _ := m.Decode(KindBlock, "demo.card@1", map[string]any{"n": v})
		if len(r.Problems) != 1 || r.Problems[0].Code != "type" || r.Value["n"] != int64(0) {
			t.Errorf("%v: %+v", v, r)
		}
	}
}

func TestDecorationApplies(t *testing.T) {
	m := parseT(t, `{"halyardManifest": 1, "vocabulary": "d", "markup": {"lane@1": {}},
	  "decorations": {"all@1": {}, "lanes@1": {"appliesTo": ["d.lane@1", "block"]}}}`)
	cat := MustCatalog(m)
	cases := []struct {
		name, decor string
		kind        Kind
		typ         string
		want        bool
	}{
		{"absent appliesTo: block", "d.all@1", KindBlock, "halyard.entry@1", true},
		{"absent appliesTo: markup", "d.all@1", KindMarkup, "d.lane@1", true},
		{"never a link", "d.all@1", KindLink, "halyard.related@1", false},
		{"listed type", "d.lanes@1", KindMarkup, "d.lane@1", true},
		{"other markup", "d.lanes@1", KindMarkup, "halyard.section@1", false},
		{"category", "d.lanes@1", KindBlock, "x.anything@3", true},
		{"not a decoration", "d.lane@1", KindMarkup, "d.lane@1", false},
		{"unknown", "d.nope@1", KindBlock, "halyard.entry@1", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := cat.DecorationApplies(tc.decor, tc.kind, tc.typ); got != tc.want {
				t.Fatalf("got %v", got)
			}
		})
	}
	bad := parseT(t, `{"halyardManifest": 1, "vocabulary": "d", "decorations": {"x@1": {"appliesTo": ["halyard.related@1"]}}}`)
	if _, err := NewCatalog(bad); err == nil || !strings.Contains(err.Error(), "applies to link") {
		t.Fatalf("want error, got %v", err)
	}
}
