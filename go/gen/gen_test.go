package gen

import (
	"bytes"
	"os"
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
	demoCmd       = "go run ./cmd/halyard gen -go gen/internal/demo/demo_gen.go -package demo -ts ../ts/test/demo.gen.ts -ts-import ../src/index.js gen/testdata/demo.json"
	baselineCmd   = "go run ./cmd/halyard gen -go baseline/baseline_gen.go -package baseline -ts ../ts/src/baseline.gen.ts -ts-import ./manifest.js ../spec/manifests/halyard.json"
	exDemoCmd     = "go run ./cmd/halyard gen -ex ../elixir/test/support/demo.ex -ex-module Halyard.Demo gen/testdata/demo.json"
	exBaselineCmd = "go run ./cmd/halyard gen -ex ../elixir/lib/halyard/baseline.ex -ex-module Halyard.Baseline ../spec/manifests/halyard.json"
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

func TestElixirGolden(t *testing.T) {
	code, err := Elixir(readManifest(t, "testdata/demo.json"), "Halyard.Demo")
	compare(t, "../../elixir/test/support/demo.ex", code, err, exDemoCmd)
	code, err = Elixir(readManifest(t, "../../spec/manifests/halyard.json"), ElixirBaseline)
	compare(t, "../../elixir/lib/halyard/baseline.ex", code, err, exBaselineCmd)
}

func TestElixirBadModule(t *testing.T) {
	m := readManifest(t, "testdata/demo.json")
	for _, mod := range []string{"", "demo", "My App", "My..App", "My.app"} {
		if _, err := Elixir(m, mod); err == nil || !strings.Contains(err.Error(), "module") {
			t.Fatalf("%q: want module error, got %v", mod, err)
		}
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
