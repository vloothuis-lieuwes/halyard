package halyard_test

import (
	"encoding/json"
	"io"
	"os/exec"
	"strings"
	"testing"
)

const module = "github.com/vloothuis-lieuwes/halyard/go"

// TestLayout checks the import direction of spec/design/code-layout.md:
// the protocol imports only the vocabulary packages, domain imports neither
// side, and client and server never import each other outside end-to-end
// tests. It covers the TUI, which is a module of its own, too.
func TestLayout(t *testing.T) {
	for _, dir := range []string{".", "client/tui"} {
		checkLayout(t, dir)
	}
}

func checkLayout(t *testing.T, dir string) {
	cmd := exec.Command("go", "list", "-json", "./...")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(strings.NewReader(string(out)))
	for {
		var p struct {
			ImportPath                         string
			Imports, TestImports, XTestImports []string
		}
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		from := role(p.ImportPath)
		check := func(imports []string, endToEnd bool) {
			for _, imp := range imports {
				if !strings.HasPrefix(imp, module) || imp == p.ImportPath {
					continue
				}
				to := role(imp)
				// An external test may run a client against a server.
				if endToEnd && (from == "client" && to == "server" || from == "server" && to == "client") {
					continue
				}
				if !allowed(from, to) {
					t.Errorf("%s imports %s", p.ImportPath, imp)
				}
			}
		}
		check(append(p.Imports, p.TestImports...), false)
		check(p.XTestImports, true)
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
