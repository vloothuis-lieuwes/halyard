package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

func TestReadFolder(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"b-dir", "a-dir", ".hidden-dir"} {
		os.Mkdir(filepath.Join(dir, d), 0o700)
	}
	names := []string{"z.txt", "a.txt", ".env",
		"esc\x1b[2Jx", "c1\u009bx", "line sep", "bidi‮x", "new\nline", "bad\xffutf8"}
	unsafe := 0
	for i, n := range names {
		err := os.WriteFile(filepath.Join(dir, n), nil, 0o600)
		switch {
		case err != nil && i < 3:
			t.Fatalf("%q: %v", n, err)
		case err == nil && i >= 3:
			unsafe++ // some file systems refuse some of these names
		}
	}
	os.Symlink(filepath.Join(dir, "a-dir"), filepath.Join(dir, "link-dir"))
	os.Symlink(filepath.Join(dir, "a.txt"), filepath.Join(dir, "link.txt"))
	os.Symlink(filepath.Join(dir, "missing"), filepath.Join(dir, "dangling"))
	got := readFolder(1, dir)
	if got.err != nil {
		t.Fatal(got.err)
	}
	if want := []string{"a-dir", "b-dir", "link-dir"}; !slices.Equal(got.dirs, want) {
		t.Errorf("dirs %q, want %q", got.dirs, want)
	}
	if want := []string{"a.txt", "link.txt", "z.txt"}; !slices.Equal(got.files, want) {
		t.Errorf("files %q, want %q", got.files, want)
	}
	if got.left != unsafe || unsafe < 4 {
		t.Errorf("left out %d names, want %d", got.left, unsafe)
	}
	if got := readFolder(1, filepath.Join(dir, "missing")); got.err == nil {
		t.Error("a missing folder read without error")
	}
}

func TestReadFolderCap(t *testing.T) {
	dir := t.TempDir()
	for i := range browseCap + 1 {
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%05d", i)), nil, 0o600)
	}
	got := readFolder(1, dir)
	if !got.cut || len(got.files) != browseCap {
		t.Fatalf("cut %v with %d files", got.cut, len(got.files))
	}
}

// fileServer has a page /p with a form holding one file input.
func fileServer() *server {
	p := testPage("/p", "P", entry("a", "Alpha"), inputBlock("f", "File", halyard.Props{"name": "f", "input": "file", "required": true}))
	p.Markup = []halyard.Markup{{ID: "form", Kind: "halyard.form@1", Label: "Attach", Start: "f", End: "f"}}
	p.Actions = []halyard.Action{{ID: "attach", Label: "Attach", Kind: halyard.KindSubmit, Form: "form", Scope: formScope("form")}}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	return s
}

func TestBrowseAndAttach(t *testing.T) {
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "docs"), 0o700)
	os.WriteFile(filepath.Join(dir, "docs", "report.txt"), []byte("hello"), 0o600)
	t.Chdir(dir)
	s := fileServer()
	h := newMulti(t, s, nil)
	h.until("File *")
	h.key("enter")
	h.until("ctrl+t")
	// enter in the empty input opens the browser on the current folder.
	h.key("enter")
	h.wait(func() bool { return h.m.menu != nil && len(h.m.menu.items) > 0 })
	h.until("docs/")
	h.key("/")
	for _, r := range "docs" {
		h.key(string(r))
	}
	h.key("enter")
	h.wait(func() bool {
		return h.m.menu != nil && slices.ContainsFunc(h.m.menu.items, func(it menuItem) bool { return it.label == "report.txt" })
	})
	// backspace goes up, and back into the folder.
	h.key("backspace")
	h.until("docs/")
	h.wait(func() bool { return h.m.menu != nil && len(h.m.menu.items) > 0 })
	h.key("/")
	for _, r := range "docs" {
		h.key(string(r))
	}
	h.key("enter")
	h.until("report.txt")
	h.wait(func() bool { return h.m.menu != nil && len(h.m.menu.items) > 1 })
	h.key("/")
	for _, r := range "report" {
		h.key(string(r))
	}
	h.key("enter")
	if h.m.menu != nil || h.m.form == nil {
		t.Fatalf("menu %v form %v after choosing a file", h.m.menu, h.m.form)
	}
	want := filepath.Join(dir, "docs", "report.txt")
	if got := h.m.form.fields[0].text.Value(); !samePath(got, want) {
		t.Fatalf("input %q, want %q", got, want)
	}
	// Nothing is uploaded until the user submits.
	if len(s.uploads) != 0 {
		t.Fatalf("uploaded before submit: %v", s.uploads)
	}
	h.key("enter")
	h.until("Attach: done.")
	if len(s.uploads) != 1 || s.uploads[0] != "hello" {
		t.Fatalf("uploads %v", s.uploads)
	}
}

// samePath compares paths after resolving links, such as /var and
// /private/var on macOS.
func samePath(a, b string) bool {
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	return err1 == nil && err2 == nil && ra == rb
}

// esc closes the browser and leaves the input as it was; a result that
// comes after is dropped.
func TestBrowseCancel(t *testing.T) {
	t.Chdir(t.TempDir())
	h := newMulti(t, fileServer(), nil)
	h.until("File *")
	h.key("enter")
	h.until("ctrl+t")
	h.key("ctrl+t")
	h.wait(func() bool { return h.m.menu != nil })
	h.key("esc")
	if h.m.menu != nil || h.m.browser != nil || h.m.form == nil {
		t.Fatalf("menu %v browser %v form %v", h.m.menu, h.m.browser, h.m.form)
	}
	h.m.browsed(browseMsg{seq: 1, files: []string{"late"}})
	if h.m.menu != nil {
		t.Fatal("a late result opened a menu")
	}
	if v := h.m.form.fields[0].text.Value(); v != "" {
		t.Fatalf("input %q", v)
	}
	// A file chosen after its form closed goes nowhere.
	b := &browser{form: h.m.form, fd: h.m.form.fields[0]}
	h.m.form = nil
	if cmd := h.m.chooseFile(b, "/x"); cmd != nil || strings.Contains(b.fd.text.Value(), "x") {
		t.Fatal("a closed form took the file")
	}
}
