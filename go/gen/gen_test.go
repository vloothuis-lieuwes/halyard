package gen

import (
	"bytes"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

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

const litCmd = "go run ./cmd/halyard gen -lit gen/testdata/demo_lit.ts.txt -lit-types ./demo.gen.js gen/testdata/demo.json"

func TestGoldenLit(t *testing.T) {
	m := readManifest(t, "testdata/demo.json")
	code, err := Lit(m, "./demo.gen.js", LitImport)
	compare(t, "testdata/demo_lit.ts.txt", code, err, "rm gen/testdata/demo_lit.ts.txt && "+litCmd)
}

func TestLitRefusesBadModules(t *testing.T) {
	m := readManifest(t, "testdata/demo.json")
	for _, mod := range []string{"", "./x\".js", "./x'.js", "./x`.js", "./a b.js", "./x\n.js", `.\x.js`} {
		if _, err := Lit(m, mod, LitImport); err == nil {
			t.Errorf("types module %q accepted", mod)
		}
		if _, err := Lit(m, "./ok.js", mod); err == nil {
			t.Errorf("lit module %q accepted", mod)
		}
	}
}

func TestLitAliasAvoidsReservedWords(t *testing.T) {
	m := readManifest(t, "testdata/demo.json")
	for _, voc := range []string{"class", "html", "it"} {
		m.Vocabulary = voc
		code, err := Lit(m, "./x.js", LitImport)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(code, []byte(`import * as vocab from "./x.js";`)) {
			t.Errorf("vocabulary %s: alias not replaced:\n%s", voc, code)
		}
	}
}

func TestLitEscapesDocs(t *testing.T) {
	m := readManifest(t, "testdata/demo.json")
	m.Doc = "end */ alert(1) /*   next line"
	code, err := Lit(m, "./x.js", LitImport)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(code, []byte("*/ alert")) || bytes.ContainsRune(code, ' ') {
		t.Errorf("doc not escaped:\n%s", code)
	}
}
