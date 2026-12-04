package manifest

import (
	"bytes"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"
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
		"lenses/board@1.json":   file(`{"blocks": ["card@1"]}`),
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
	  "card@2": {"props": {"title": {"type": "string", "role": "core"}}, "fallback": [{"to": "entry@1",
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
	root, err := os.OpenRoot("../../spec/manifests/halyard")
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
