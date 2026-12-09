package main

import (
	"bytes"
	"fmt"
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
		{"ok", []string{"diff", old, added}, 0, "ok block d.z@1: type added\n"},
		{"breaking", []string{"diff", old, removed}, 1, "breaking block d.y@1: type removed\n"},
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

func writeTree(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "d")
	if err := os.MkdirAll(filepath.Join(dir, "blocks"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "vocabulary.json", `{"halyardManifest": 1, "vocabulary": "d"}`)
	write(t, dir, "blocks/x@1.json", `{"props": {"a": {"type": "list<string>", "default": []}}}`)
	return dir
}

func TestBundle(t *testing.T) {
	tree := writeTree(t)
	out := filepath.Join(t.TempDir(), "d.json")
	var stdout, errOut bytes.Buffer
	if code := run([]string{"bundle", "-check", tree, out}, &stdout, &errOut); code != 1 || !strings.Contains(errOut.String(), "stale") {
		t.Fatalf("check before bundle: %d %q", code, errOut.String())
	}
	if code := run([]string{"bundle", tree, out}, &stdout, &errOut); code != 0 {
		t.Fatalf("bundle: %d %q", code, errOut.String())
	}
	got, err := os.ReadFile(out)
	if err != nil || !strings.Contains(string(got), `"type": "list<string>"`) {
		t.Fatalf("bundle: %v\n%s", err, got)
	}
	if code := run([]string{"bundle", "-check", tree, out}, &stdout, &errOut); code != 0 {
		t.Fatalf("check after bundle: %d %q", code, errOut.String())
	}
	// The bundle is itself a manifest, and diff takes trees and documents.
	if code := run([]string{"diff", out, tree}, &stdout, &errOut); code != 0 || stdout.Len() != 0 {
		t.Fatalf("diff: %d %q %q", code, stdout.String(), errOut.String())
	}
	if code := run([]string{"bundle", tree}, &stdout, &errOut); code != 2 {
		t.Fatalf("usage: %d", code)
	}
}

func TestBundleReplacesLinkAtOut(t *testing.T) {
	tree := writeTree(t)
	dir := t.TempDir()
	target := write(t, dir, "target.txt", "keep")
	out := filepath.Join(dir, "d.json")
	if err := os.Symlink(target, out); err != nil {
		t.Fatal(err)
	}
	var stdout, errOut bytes.Buffer
	if code := run([]string{"bundle", tree, out}, &stdout, &errOut); code != 0 {
		t.Fatalf("bundle: %d %q", code, errOut.String())
	}
	if b, _ := os.ReadFile(target); string(b) != "keep" {
		t.Fatalf("wrote through the link: %q", b)
	}
	if fi, err := os.Lstat(out); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("out: %v %v", fi, err)
	}
}

func TestTreeRefusesLinks(t *testing.T) {
	tree := writeTree(t)
	secret := write(t, t.TempDir(), "secret.json", `{"doc": "secret"}`)
	if err := os.Symlink(secret, filepath.Join(tree, "blocks", "y@1.json")); err != nil {
		t.Fatal(err)
	}
	var stdout, errOut bytes.Buffer
	if code := run([]string{"bundle", tree, filepath.Join(t.TempDir(), "d.json")}, &stdout, &errOut); code != 1 ||
		!strings.Contains(errOut.String(), "unknown entry") || strings.Contains(errOut.String(), "secret") {
		t.Fatalf("bundle: %d %q", code, errOut.String())
	}
}

// TestRootRefusesEscape backs the claim that a tree read through os.Root
// cannot leave the tree, even through a link that ParseFS did not see.
func TestRootRefusesEscape(t *testing.T) {
	tree := writeTree(t)
	secret := write(t, t.TempDir(), "secret.json", `{}`)
	if err := os.Symlink(secret, filepath.Join(tree, "blocks", "y@1.json")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(tree)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if f, err := root.FS().Open("blocks/y@1.json"); err == nil {
		f.Close()
		t.Fatal("root opened a link out of the tree")
	}
}

func TestBundleTooLarge(t *testing.T) {
	tree := writeTree(t)
	// About 0.5 MiB of compact tree; indenting makes the bundle over 1 MiB.
	var props []string
	for c := 'a'; c <= 't'; c++ {
		props = append(props, fmt.Sprintf(`"%c":{"type":"string","default":""}`, c))
	}
	body := `{"props":{` + strings.Join(props, ",") + `}}`
	for i := range 800 {
		write(t, tree, fmt.Sprintf("blocks/b%d@1.json", i), body)
	}
	var stdout, errOut bytes.Buffer
	out := filepath.Join(t.TempDir(), "d.json")
	if code := run([]string{"bundle", tree, out}, &stdout, &errOut); code != 1 || !strings.Contains(errOut.String(), "bundle is larger") {
		t.Fatalf("bundle: %d %q", code, errOut.String())
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("out written: %v", err)
	}
}

func TestDocumentTooLarge(t *testing.T) {
	big := write(t, t.TempDir(), "big.json", `{"halyardManifest": 1, "vocabulary": "d", "doc": "`+strings.Repeat("a", 1<<20)+`"}`)
	var stdout, errOut bytes.Buffer
	if code := run([]string{"diff", big, big}, &stdout, &errOut); code != 2 || !strings.Contains(errOut.String(), "larger than") {
		t.Fatalf("diff: %d %q", code, errOut.String())
	}
}

func TestShow(t *testing.T) {
	dir := t.TempDir()
	good := write(t, dir, "good.json", `{"halyard":"2.1","path":"/p","title":"P","position":"1","blocks":[{"id":"a","type":"t@1","label":"A"}]}`)
	bad := write(t, dir, "bad.json", `{"halyard":"2.1","path":"/p","title":"P","position":"1","blocks":[{"id":"a","type":"t@1"},{"id":"a","type":"t@1"}]}`)
	junk := write(t, dir, "junk.json", `{`)
	cases := []struct {
		name string
		args []string
		code int
		out  string
	}{
		{"ok", []string{"show", good}, 0, "P\n  path      /p\n  position  1\n- A  (a t@1)\n"},
		{"invalid", []string{"show", bad}, 1, "P\n  path      /p\n  position  1\ninvalid page: duplicate_id (a)\n- (a t@1)\n- (a t@1)\n"},
		{"junk", []string{"show", junk}, 2, ""},
		{"too many", []string{"show", good, good}, 2, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errb bytes.Buffer
			if code := run(tc.args, &out, &errb); code != tc.code {
				t.Fatalf("code %d, want %d; stderr %s", code, tc.code, errb.String())
			}
			if out.String() != tc.out {
				t.Fatalf("out %q, want %q", out.String(), tc.out)
			}
		})
	}
}
