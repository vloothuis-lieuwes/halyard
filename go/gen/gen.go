package gen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/format"
	"go/token"
	"strconv"
	"strings"
	"text/template"

	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// Go returns the Go code for manifest m in package pkg.
func Go(m *manifest.Manifest, pkg string) ([]byte, error) {
	if !token.IsIdentifier(pkg) {
		return nil, fmt.Errorf("gen: bad package name %q", pkg)
	}
	md, err := buildModel(m)
	if err != nil {
		return nil, err
	}
	md.Package = pkg
	if md.Manifest, err = goManifestLiteral(m); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := goTemplate.Execute(&buf, md); err != nil {
		return nil, err
	}
	out, err := format.Source(buf.Bytes())
	if err != nil {
		return nil, fmt.Errorf("gen: format: %w", err)
	}
	return out, nil
}

// TS returns the TypeScript code for manifest m. importPath is the module
// that exports the halyard runtime, such as "@sourcehaven/halyard".
func TS(m *manifest.Manifest, importPath string) ([]byte, error) {
	md, err := buildModel(m)
	if err != nil {
		return nil, err
	}
	md.TSImport = importPath
	indented, err := indentJSON(m, "  ")
	if err != nil {
		return nil, err
	}
	md.Manifest = indented
	var buf bytes.Buffer
	if err := tsTemplate.Execute(&buf, md); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func goManifestLiteral(m *manifest.Manifest) (string, error) {
	s, err := indentJSON(m, "\t")
	if err != nil {
		return "", err
	}
	if strings.Contains(s, "`") {
		return strconv.Quote(s), nil
	}
	return "`" + s + "`", nil
}

func indentJSON(v any, indent string) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", indent)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

var funcs = template.FuncMap{
	"sub": func(format, arg string) string { return fmt.Sprintf(format, arg) },
	"kindConst": func(kind string) string {
		return "manifest.Kind" + exported(kind)
	},
}

var goTemplate = template.Must(template.New("go").Funcs(funcs).Parse(goSource))

var tsTemplate = template.Must(template.New("ts").Funcs(funcs).Parse(tsSource))
