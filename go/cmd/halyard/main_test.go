package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDiff(t *testing.T) {
	dir := t.TempDir()
	old := write(t, dir, "old.json", `{"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {}, "y@1": {}}}`)
	added := write(t, dir, "added.json", `{"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {}, "y@1": {}, "z@1": {}}}`)
	removed := write(t, dir, "removed.json", `{"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {}}}`)
	cases := []struct {
		name string
		args []string
		code int
		out  string
	}{
		{"ok", []string{"diff", old, added}, 0, "ok block z@1: type added\n"},
		{"breaking", []string{"diff", old, removed}, 1, "breaking block y@1: type removed\n"},
		{"same", []string{"diff", old, old}, 0, ""},
		{"usage", []string{"diff", old}, 2, ""},
		{"missing file", []string{"diff", old, filepath.Join(dir, "nope.json")}, 2, ""},
		{"no command", nil, 2, ""},
		{"unknown command", []string{"nope"}, 2, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if code := run(tc.args, &out, &errOut); code != tc.code || out.String() != tc.out {
				t.Fatalf("code %d, out %q, err %q", code, out.String(), errOut.String())
			}
		})
	}
}

func TestGenCheck(t *testing.T) {
	dir := t.TempDir()
	m := write(t, dir, "m.json", `{"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {"props": {"a": {"type": "string", "role": "core"}}}}}`)
	goFile, tsFile := filepath.Join(dir, "d_gen.go"), filepath.Join(dir, "d.gen.ts")
	var out, errOut bytes.Buffer
	check := []string{"gen", "-go", goFile, "-package", "d", "-ts", tsFile, "-check", m}
	if code := run(check, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "stale") {
		t.Fatalf("check before gen: %d %q", code, errOut.String())
	}
	if code := run([]string{"gen", "-go", goFile, "-package", "d", "-ts", tsFile, m}, &out, &errOut); code != 0 {
		t.Fatalf("gen: %d %q", code, errOut.String())
	}
	if code := run(check, &out, &errOut); code != 0 {
		t.Fatalf("check after gen: %d", code)
	}
	ts, _ := os.ReadFile(tsFile)
	if !strings.Contains(string(ts), `from "@sourcehaven/halyard"`) {
		t.Fatalf("ts import: %s", ts)
	}
	if code := run([]string{"gen", "-go", goFile, m}, &out, &errOut); code != 2 {
		t.Fatalf("gen without package: %d", code)
	}
}

func TestGenTUINeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "r.go")
	m := filepath.Join("..", "..", "gen", "testdata", "demo.json")
	var stdout, stderr bytes.Buffer
	args := []string{"gen", "-tui", out, "-tui-types", "example.com/app/demo", m}
	if code := run(args, &stdout, &stderr); code != 0 {
		t.Fatalf("gen: %d %q", code, stderr.String())
	}
	if err := os.WriteFile(out, []byte("edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	if code := run(args, &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), "exists") {
		t.Fatalf("second gen: %d %q", code, stderr.String())
	}
	if b, _ := os.ReadFile(out); string(b) != "edited" {
		t.Fatal("scaffold overwritten")
	}
	if code := run([]string{"gen", "-tui", out, m}, &stdout, &stderr); code != 2 {
		t.Fatalf("missing -tui-types: %d", code)
	}
}
