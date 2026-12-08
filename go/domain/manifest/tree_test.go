package manifest

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func file(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }

func tree(extra fstest.MapFS) fstest.MapFS {
	t := fstest.MapFS{
		"vocabulary.json":       file(`{"halyardManifest": 1, "vocabulary": "d", "doc": "D."}`),
		"structs/span.json":     file(`{"members": {"start": {"type": "string", "role": "core"}}}`),
		"blocks/card@1.json":    file(`{"doc": "<b>", "props": {"span": {"type": "span"}, "fields": {"type": "list<halyard.field>", "default": []}}}`),
		"links/depends@1.json":  file(`{}`),
		".DS_Store":             file("\x00"),
		"blocks/.gitkeep":       file(""),
		"decorations/.keep":     file(""),
		"markup/lane@1.json":    file(`{"props": {}}`),
		"lenses/board@1.json":   file(`{"blocks": ["d.card@1"]}`),
		"structs/.hidden/x.txt": file("ignored"),
	}
	for k, v := range extra {
		if v == nil {
			delete(t, k)
			continue
		}
		t[k] = v
	}
	return t
}

func TestParseFS(t *testing.T) {
	m, err := ParseFS(tree(nil))
	if err != nil {
		t.Fatal(err)
	}
	if m.Vocabulary != "d" || m.Doc != "D." || m.Structs["span"] == nil || m.Blocks["card@1"] == nil ||
		m.Links["depends@1"] == nil || m.Markup["lane@1"] == nil || m.Lenses["board@1"] == nil || m.Decorations != nil {
		t.Fatalf("manifest: %+v", m)
	}
}

func TestParseFSErrors(t *testing.T) {
	cases := []struct {
		name  string
		extra fstest.MapFS
		want  string
	}{
		{"no vocabulary", fstest.MapFS{"vocabulary.json": nil}, "vocabulary.json is missing"},
		{"unknown file", fstest.MapFS{"README.md": file("")}, "README.md: unknown entry"},
		{"unknown directory", fstest.MapFS{"block/x@1.json": file(`{}`)}, "block: unknown entry"},
		{"kind is a file", fstest.MapFS{"lenses": file(`{}`), "lenses/board@1.json": nil}, "lenses: not a directory"},
		{"nested directory", fstest.MapFS{"blocks/old/x@1.json": file(`{}`)}, "blocks/old: unknown entry"},
		{"not json", fstest.MapFS{"blocks/x@1.json.bak": file(`{}`)}, "blocks/x@1.json.bak: unknown entry"},
		{"bare suffix", fstest.MapFS{"blocks/.json": file(`{}`)}, ""},
		{"symlink", fstest.MapFS{"blocks/x@1.json": {Data: []byte("/etc/passwd"), Mode: fs.ModeSymlink}}, "blocks/x@1.json: unknown entry"},
		{"symlinked vocabulary", fstest.MapFS{"vocabulary.json": {Data: []byte("x"), Mode: fs.ModeSymlink}}, "not a regular file"},
		{"key not canonical", fstest.MapFS{"blocks/Card@1.json": file(`{}`)}, "block Card@1"},
		{"key without version", fstest.MapFS{"blocks/card.json": file(`{}`)}, "block card"},
		{"name in two kinds", fstest.MapFS{"markup/card@1.json": file(`{}`)}, "also used"},
		{"unknown member", fstest.MapFS{"links/depends@1.json": file(`{"$schema": "x"}`)}, "links/depends@1.json: json: unknown field"},
		{"top-level member in vocabulary", fstest.MapFS{"vocabulary.json": file(`{"halyardManifest": 1, "vocabulary": "d", "blocks": {}}`)}, "unknown field"},
		{"trailing value", fstest.MapFS{"links/depends@1.json": file(`{} {"doc": "x"}`)}, "content after the JSON value"},
		{"invalid utf-8", fstest.MapFS{"links/depends@1.json": file("{\"doc\": \"\xff\"}")}, "invalid UTF-8"},
		{"too large", fstest.MapFS{"links/depends@1.json": file(`{"doc": "` + strings.Repeat("a", MaxSourceFile) + `"}`)}, "larger than"},
		{"bad format", fstest.MapFS{"vocabulary.json": file(`{"halyardManifest": 2, "vocabulary": "d"}`)}, "halyardManifest"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "bare suffix" {
				// ".json" starts with a dot, so it is skipped.
				if _, err := ParseFS(tree(tc.extra)); err != nil {
					t.Fatal(err)
				}
				return
			}
			_, err := ParseFS(tree(tc.extra))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err %v, want %q", err, tc.want)
			}
		})
	}
}

func TestParseRejectsTrailingContent(t *testing.T) {
	for _, doc := range []string{
		`{"halyardManifest": 1, "vocabulary": "d"} {}`,
		`{"halyardManifest": 1, "vocabulary": "d"} x`,
		"{\"halyardManifest\": 1, \"vocabulary\": \"d\", \"doc\": \"\xff\"}",
	} {
		if _, err := Parse([]byte(doc)); err == nil {
			t.Errorf("%q: want error", doc)
		}
	}
	if _, err := Parse([]byte("{\"halyardManifest\": 1, \"vocabulary\": \"d\"}\n\n")); err != nil {
		t.Fatal(err)
	}
}

func TestBundle(t *testing.T) {
	m, err := ParseFS(tree(nil))
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.Bundle()
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, `"type": "list<halyard.field>"`) || !strings.Contains(s, `"doc": "<b>"`) || !strings.HasSuffix(s, "}\n") ||
		strings.Contains(s, `"props": {}`) || !strings.HasPrefix(s, "{\n  \"halyardManifest\": 1,\n  \"vocabulary\": \"d\"") {
		t.Fatalf("bundle:\n%s", s)
	}
	// The bundle is a document that bundles to itself.
	again, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := again.Bundle()
	if err != nil || !bytes.Equal(b, b2) {
		t.Fatalf("not stable: %v\n%s", err, b2)
	}
}

func TestBundleKeepsFallbackTemplates(t *testing.T) {
	m := parseT(t, `{"halyardManifest": 1, "vocabulary": "d", "blocks": {
	  "card@2": {"props": {"title": {"type": "string", "role": "core"}}, "fallback": [{"to": "halyard.entry@1",
	    "props": {"text": {"template": "<{/props/title}>"}}}]}}}`)
	b, err := m.Bundle()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"template": "<{/props/title}>"`) {
		t.Fatalf("bundle:\n%s", b)
	}
}

func TestBaselineTree(t *testing.T) {
	root, err := os.OpenRoot("../../../spec/manifests/halyard")
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	m, err := ParseFS(root.FS())
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.Bundle()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b, BaselineJSON()) {
		t.Fatal("manifest/halyard.json is not the bundle of spec/manifests/halyard: run halyard bundle")
	}
}

func TestParseFSTreeBudget(t *testing.T) {
	half := `{"doc": "` + strings.Repeat("a", MaxSourceFile/2) + `"}`
	_, err := ParseFS(tree(fstest.MapFS{"links/a@1.json": file(half), "links/b@1.json": file(half)}))
	if err == nil || !strings.Contains(err.Error(), "the tree is larger than") {
		t.Fatalf("err %v", err)
	}
}

func TestErrorsEscapeControlCharacters(t *testing.T) {
	for _, bad := range []string{"\x1b[31m", "\u0085", " "} {
		_, err := ParseFS(tree(fstest.MapFS{"blocks/x" + bad + "@1.json": file(`{}`)}))
		if err == nil || strings.Contains(err.Error(), bad) || !strings.Contains(err.Error(), `\u`) {
			t.Errorf("tree %q: %v", bad, err)
		}
		key, _ := json.Marshal("x" + bad + "@1")
		_, err = Parse([]byte(`{"halyardManifest": 1, "vocabulary": "d", "blocks": {` + string(key) + `: {}}}`))
		if err == nil || strings.Contains(err.Error(), bad) || !strings.Contains(err.Error(), `\u`) {
			t.Errorf("document %q: %v", bad, err)
		}
		key, _ = json.Marshal(bad)
		_, err = Parse([]byte(`{"halyardManifest": 1, "vocabulary": "d", ` + string(key) + `: 1}`))
		if err == nil || strings.Contains(err.Error(), bad) {
			t.Errorf("unknown member %q: %v", bad, err)
		}
	}
}

// TestParseFSWorstCase reads the largest tree in its worst form: as many
// files as the budget allows. It limits allocations per file, which do not
// depend on the machine, and wall-clock time when the race detector is off.
func TestParseFSWorstCase(t *testing.T) {
	if testing.Short() {
		t.Skip("large tree")
	}
	fsys := fstest.MapFS{"vocabulary.json": file(`{"halyardManifest": 1, "vocabulary": "d"}`)}
	n := (MaxSourceFile - 100) / 2
	for i := 0; i < n; i++ {
		// Each file is "{}"; ".json" names do not count against the budget.
		fsys["links/l"+strconv.Itoa(i)+"@1.json"] = file(`{}`)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	m, err := ParseFS(fsys)
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.Bundle()
	if err != nil {
		t.Fatal(err)
	}
	d := time.Since(start)
	runtime.ReadMemStats(&after)
	allocs := float64(after.Mallocs-before.Mallocs) / float64(n)
	bytesPer := float64(after.TotalAlloc-before.TotalAlloc) / float64(n)
	t.Logf("%d files: %v, %.1f allocs and %.0f bytes per file, bundle %d bytes", n, d, allocs, bytesPer, len(b))
	// About 17 allocations, 2.6 KB and a 21-byte bundle entry per file today.
	if allocs > 25 {
		t.Errorf("too many allocations: %.1f per file", allocs)
	}
	if len(b) > 32*n {
		t.Errorf("bundle too large: %d bytes", len(b))
	}
	if bytesPer > 4096 {
		t.Errorf("too much memory: %.0f bytes per file", bytesPer)
	}
	// About 2.5s on a laptop without the race detector.
	if !raceEnabled && d > 10*time.Second {
		t.Errorf("too slow: %v", d)
	}
	if _, err := ParseFS(fstest.MapFS{"vocabulary.json": fsys["vocabulary.json"], "links/over@1.json": file(" {}"), "links/l0@1.json": file(strings.Repeat(" ", MaxSourceFile-40) + "{}")}); err == nil {
		t.Fatal("over budget: want error")
	}
}
