package gen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"text/template"

	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// LitImport is the module of the web client.
const LitImport = "@sourcehaven/halyard-lit"

type litModel struct {
	Vocabulary, Doc, Alias, Name, TypesImport, LitImport, Register string
	Blocks, Markup, Links                                          []litType
	Skipped                                                        []string
}

type litType struct {
	View, TSName, Name, Doc string
	Props                   []string
}

// jsReserved holds the JavaScript reserved words and the names the scaffold
// itself uses, which the namespace alias must not take.
var jsReserved = map[string]bool{
	"await": true, "break": true, "case": true, "catch": true, "class": true, "const": true, "continue": true,
	"debugger": true, "default": true, "delete": true, "do": true, "else": true, "enum": true, "export": true,
	"extends": true, "false": true, "finally": true, "for": true, "function": true, "if": true, "implements": true,
	"import": true, "in": true, "instanceof": true, "interface": true, "let": true, "new": true, "null": true,
	"package": true, "private": true, "protected": true, "public": true, "return": true, "static": true,
	"super": true, "switch": true, "this": true, "throw": true, "true": true, "try": true, "typeof": true,
	"var": true, "void": true, "while": true, "with": true, "yield": true, "arguments": true, "eval": true,
	"html": true, "r": true, "it": true, "Renderers": true, "BlockItem": true, "MarkupItem": true,
}

// Lit returns a renderer scaffold for the web client: a register function
// that adds the manifest and registers every block type, markup kind and
// link kind of m, each with a view function to edit. typesImport is the
// module that `halyard gen -ts` wrote for m, as the scaffold imports it,
// such as "./tasks.gen.js". litImport is the web client's module. Lenses and
// decorations are not registered.
func Lit(m *manifest.Manifest, typesImport, litImport string) ([]byte, error) {
	for _, s := range []string{typesImport, litImport} {
		if s == "" || strings.ContainsAny(s, "\"'`\\ \t\r\n") {
			return nil, fmt.Errorf("gen: bad module %q", s)
		}
	}
	md, err := buildModel(m)
	if err != nil {
		return nil, err
	}
	voc := exported(m.Vocabulary)
	name := lowerFirst(voc)
	if jsReserved[name] {
		name = "vocab"
	}
	alias := "gen"
	if name == alias {
		alias = "types"
	}
	lm := &litModel{
		Vocabulary: oneLine(m.Vocabulary), Doc: oneLine(m.Doc), Alias: alias, Name: name,
		TypesImport: jsString(typesImport), LitImport: jsString(litImport), Register: "register" + voc,
	}
	for _, r := range md.Types {
		t := litType{View: "view" + voc + r.TSName, TSName: r.TSName, Name: jsString(r.Name), Doc: oneLine(r.Doc)}
		for _, mm := range r.Members {
			t.Props = append(t.Props, oneLine(mm.JSONName+": "+mm.TSType))
		}
		switch manifest.Kind(r.Kind) {
		case manifest.KindBlock:
			lm.Blocks = append(lm.Blocks, t)
		case manifest.KindMarkup:
			lm.Markup = append(lm.Markup, t)
		case manifest.KindLink:
			lm.Links = append(lm.Links, t)
		default:
			lm.Skipped = append(lm.Skipped, oneLine(r.Kind+" "+r.Name))
		}
	}
	var buf bytes.Buffer
	if err := litTemplate.Execute(&buf, lm); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// jsString returns s as a JavaScript string literal. encoding/json escapes
// U+2028 and U+2029, which end a line in JavaScript.
func jsString(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}

var litTemplate = template.Must(template.New("lit").Parse(`// Renderer scaffold written by halyard gen -lit for vocabulary {{.Vocabulary}}.
// It is your code now: edit the views, and delete the registration of a type
// you do not want to draw. A type that is not registered is not claimed, so
// the server sends its baseline fallback instead.
//
// Show server text only through Lit text bindings, as below. Never use
// unsafeHTML or innerHTML, and never put a server value in an href, src,
// style or on* attribute.

import { html } from "lit";
import type { BlockItem{{if .Links}}, LinkItem{{end}}{{if .Markup}}, MarkupItem{{end}}, Renderers, Vocabulary } from {{.LitImport}};
import * as {{.Alias}} from {{.TypesImport}};

/** Vocabulary {{.Vocabulary}}.{{if .Doc}} {{.Doc}}{{end}} Pass it to createApp. */
export const {{.Name}}: Vocabulary = { manifest: {{.Alias}}.manifest, renderers: {{.Register}} };

/** Registers the views of vocabulary {{.Vocabulary}}. */
function {{.Register}}(r: Renderers): void {
{{- range .Blocks}}
  r.block({{.Name}}, {{$.Alias}}.decode{{.TSName}}, {{.View}});
{{- end}}
{{- range .Markup}}
  r.markup({{.Name}}, {{$.Alias}}.decode{{.TSName}}, {{.View}});
{{- end}}
{{- range .Links}}
  r.link({{.Name}}, {{$.Alias}}.decode{{.TSName}}, {{.View}});
{{- end}}
{{- range .Skipped}}
  // Not registered: {{.}}.
{{- end}}
}
{{range .Blocks}}
/** Block {{.Name}}.{{if .Doc}} {{.Doc}}{{end}} */
function {{.View}}(it: BlockItem<{{$.Alias}}.{{.TSName}}>) {
{{- range .Props}}
  // it.props.{{.}}
{{- end}}
  return html` + "`${it.generic()}`" + `;
}
{{end}}
{{- range .Markup}}
/** Markup {{.Name}}.{{if .Doc}} {{.Doc}}{{end}} The layout draws its children. */
function {{.View}}(it: MarkupItem<{{$.Alias}}.{{.TSName}}>) {
{{- range .Props}}
  // it.props.{{.}}
{{- end}}
  return html` + "`${it.name ?? \"\"}`" + `;
}
{{end}}
{{- range .Links}}
/** Link {{.Name}}.{{if .Doc}} {{.Doc}}{{end}} */
function {{.View}}(it: LinkItem<{{$.Alias}}.{{.TSName}}>) {
{{- range .Props}}
  // it.props.{{.}}
{{- end}}
  return html` + "`${it.from} → ${it.to}`" + `;
}
{{end -}}
`))
