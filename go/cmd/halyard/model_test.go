package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModelCLI(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "graph.json")
	second := filepath.Join(dir, "extended.json")
	path := fixtureCounter + "/graph"
	args := []string{"explore", "-path", path, "-steps", "12"}
	var out bytes.Buffer
	base := fixtureServer(t, nil)
	if run(append(args, "-write", "-model-out", first, base), &out, &out) != 0 {
		t.Fatal(out.String())
	}
	original, err := os.ReadFile(first)
	if err != nil || !bytes.Contains(original, []byte("bump")) {
		t.Fatal(err, string(original))
	}
	// Loaded transitions are hints. They cannot grant permission to write.
	out.Reset()
	if run(append(args, "-model-in", first, "-model-out", second, base), &out, &out) != 0 || strings.Contains(out.String(), "stored") {
		t.Fatal(out.String())
	}
	extended, err := os.ReadFile(second)
	if err != nil || !bytes.Contains(extended, []byte("bump")) || bytes.Equal(original, extended) {
		t.Fatal(err, string(extended))
	}
	unchanged, err := os.ReadFile(first)
	if err != nil || !bytes.Equal(unchanged, original) {
		t.Fatal("input graph changed", err)
	}
}
