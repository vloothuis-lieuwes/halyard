package halyard_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/vloothuis-lieuwes/halyard/go"

// TestLayout checks the import direction of spec/design/code-layout.md:
// the protocol imports only the vocabulary packages, domain imports neither
// side, and client and server never import each other outside end-to-end
// tests. It reads the imports of every Go file under go/, whatever its
// build tags, so it covers the TUI module too and needs no dependencies.
// A package's import path is the module path plus its folder, in both
// modules.
func TestLayout(t *testing.T) {
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); path != "." && (n == "testdata" || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		pkg := module
		if dir := filepath.ToSlash(filepath.Dir(path)); dir != "." {
			pkg += "/" + dir
		}
		from := role(pkg)
		endToEnd := strings.HasSuffix(f.Name.Name, "_test")
		for _, spec := range f.Imports {
			imp, _ := strconv.Unquote(spec.Path.Value)
			if !strings.HasPrefix(imp, module) || imp == pkg {
				continue
			}
			to := role(imp)
			// An external test may run a client against a server.
			if endToEnd && (from == "client" && to == "server" || from == "server" && to == "client") {
				continue
			}
			if !allowed(from, to) {
				t.Errorf("%s imports %s", path, imp)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// role returns the layer of a package in this module.
func role(path string) string {
	rel := strings.TrimPrefix(strings.TrimPrefix(path, module), "/")
	switch {
	case rel == "":
		return "protocol"
	case rel == "domain/manifest" || rel == "domain/baseline":
		return "vocabulary"
	case strings.HasPrefix(rel, "domain/"):
		return "domain"
	case rel == "client" || strings.HasPrefix(rel, "client/"):
		return "client"
	case rel == "server" || strings.HasPrefix(rel, "server/"):
		return "server"
	}
	return "tool" // cmd, gen, vectors: may import every layer
}

func allowed(from, to string) bool {
	switch from {
	case "vocabulary":
		return to == "vocabulary"
	case "protocol":
		return to == "vocabulary"
	case "domain":
		return to == "vocabulary" || to == "protocol" || to == "domain"
	case "client", "server":
		return to != "tool" && (to == from || to != "client" && to != "server")
	}
	return true
}
