package gen

import (
	"bytes"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vloothuis-lieuwes/halyard/go/manifest"
)

func readManifest(t *testing.T, path string) *manifest.Manifest {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func compare(t *testing.T, path string, code []byte, err error, cmd string) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	have, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(have, code) {
		t.Fatalf("%s is stale. Run in go/:\n%s", path, cmd)
	}
}

const (
	demoCmd     = "go run ./cmd/halyard gen -go gen/internal/demo/demo_gen.go -package demo -ts ../ts/test/demo.gen.ts -ts-import ../src/index.js gen/testdata/demo.json"
	baselineCmd = "go run ./cmd/halyard gen -go baseline/baseline_gen.go -package baseline -ts ../ts/src/baseline.gen.ts -ts-import ./manifest.js ../spec/manifests/halyard.json"
)

func TestGoldenDemo(t *testing.T) {
	m := readManifest(t, "testdata/demo.json")
	code, err := Go(m, "demo")
	compare(t, "internal/demo/demo_gen.go", code, err, demoCmd)
	code, err = TS(m, "../src/index.js")
	compare(t, "../../ts/test/demo.gen.ts", code, err, demoCmd)
}

func TestBaselineNotStale(t *testing.T) {
	m := readManifest(t, "../../spec/manifests/halyard.json")
	code, err := Go(m, "baseline")
	compare(t, "../baseline/baseline_gen.go", code, err, baselineCmd)
	code, err = TS(m, "./manifest.js")
	compare(t, "../../ts/src/baseline.gen.ts", code, err, baselineCmd)
}

const (
	swiftDemoCmd     = "go run ./cmd/halyard gen -swift ../swift/Tests/HalyardTests/DemoVocab.swift -swift-name Demo gen/testdata/demo.json"
	swiftBaselineCmd = "go run ./cmd/halyard gen -swift ../swift/Sources/Halyard/Baseline.swift ../spec/manifests/halyard.json"
)

func TestSwiftGolden(t *testing.T) {
	code, err := Swift(readManifest(t, "testdata/demo.json"), "Demo")
	compare(t, "../../swift/Tests/HalyardTests/DemoVocab.swift", code, err, swiftDemoCmd)
	code, err = Swift(readManifest(t, "../../spec/manifests/halyard.json"), "")
	compare(t, "../../swift/Sources/Halyard/Baseline.swift", code, err, swiftBaselineCmd)
}

func TestSwiftEscapes(t *testing.T) {
	m := readManifest(t, "testdata/demo.json")
	for _, name := range []string{"demo", "My App", "String", "A; import Foundation"} {
		if _, err := Swift(m, name); err == nil {
			t.Fatalf("%q: want an error", name)
		}
	}
	if got := swiftString("a\"\\(x)\n"); got != `"a\"\\(x)\u{a}"` {
		t.Fatalf("swiftString: %s", got)
	}
	odd := `{"halyardManifest": 1, "vocabulary": "x", "blocks": {"c@1": {"doc": "a\u0000b", "props": {
	  "tone": {"type": "enum", "values": ["Élan", "émoji😀"], "default": "Élan"}}}}}`
	m2, err := manifest.Parse([]byte(odd))
	if err != nil {
		t.Fatal(err)
	}
	code, err := Swift(m2, "")
	if err != nil || !utf8.Valid(code) || bytes.ContainsRune(code, 0) || !strings.Contains(code2str(code), "case élan = \"Élan\"") {
		t.Fatalf("non-ASCII enum: %v\n%s", err, code)
	}
	if _, err := Swift(m2, "ToneValue"); err == nil {
		t.Fatal("want a clash between the root and an enum type")
	}
	for _, voc := range []string{"optional", "case-iterable"} {
		clash := strings.Replace(odd, `"vocabulary": "x"`, `"vocabulary": "`+voc+`"`, 1)
		if m3, err := manifest.Parse([]byte(clash)); err != nil {
			t.Fatal(err)
		} else if _, err := Swift(m3, ""); err == nil {
			t.Fatalf("%s: want a reserved-name error", voc)
		}
	}
	for _, s := range []string{"a\u2028b", "a\u0085b", "a\u2029b", "a\u009fb"} {
		if got := swiftString(s); strings.ContainsAny(got, "\u2028\u0085\u2029\u009f") {
			t.Fatalf("swiftString(%q) = %q: line separator not escaped", s, got)
		}
	}
	if got := swiftRaw(`\# """#`); !strings.HasPrefix(got, `##"""`) {
		t.Fatalf("swiftRaw: %s", got)
	}
}

func TestRejectsClashes(t *testing.T) {
	cases := map[string]string{
		"member named Encode": `{"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {"props": {"encode": {"type": "string", "role": "core"}}}}}`,
		"two majors clash":    `{"halyardManifest": 1, "vocabulary": "d", "structs": {"x-v1": {}}, "blocks": {"x@1": {}}}`,
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			m, err := manifest.Parse([]byte(doc))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Go(m, "d"); err == nil {
				t.Fatal("want error")
			}
		})
	}
}

func TestBadPackage(t *testing.T) {
	m := readManifest(t, "testdata/demo.json")
	if _, err := Go(m, "not a package"); err == nil || !strings.Contains(err.Error(), "package") {
		t.Fatalf("want package error, got %v", err)
	}
}

func code2str(b []byte) string { return string(b) }

// TestNames checks the module names that Halyard.Vocabulary in Elixir also
// checks against testdata/names.json.
func TestNames(t *testing.T) {
	data, err := os.ReadFile("testdata/names.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases [][3]string
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		var got string
		if c[0] == "struct" {
			got = exported(c[1])
		} else {
			tn, err := manifest.ParseTypeName(c[1])
			if err != nil {
				t.Fatal(err)
			}
			got = exported(tn.Name) + "V" + strconv.Itoa(tn.Major)
		}
		if got != c[2] {
			t.Errorf("%s %s: got %s, want %s", c[0], c[1], got, c[2])
		}
	}
}
