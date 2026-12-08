// Package gen generates Go and TypeScript code from Halyard manifests: typed
// records per type version, Decode with defaults and problems, Encode that
// writes every member, and a registry of type names and decoration names.
package gen

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// Import paths used by generated Go code.
const (
	ManifestImport = "github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	BaselineImport = "github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

type model struct {
	Package     string
	Vocabulary  string
	Manifest    string
	UsesBase    bool
	BaseStructs []string
	TSImport    string
	Names       []nameModel
	Decorations []nameModel
	Structs     []recordModel
	Types       []recordModel
}

type nameModel struct {
	Const string
	Name  string
}

type recordModel struct {
	GoName string
	TSName string
	Kind   string
	Name   string
	// Short is the map key of a type, such as card@1; for a struct, its name.
	Short    string
	Const    string
	Doc      string
	FromFunc string
	Members  []memberModel
	Enums    []enumConst
}

type memberModel struct {
	GoName   string
	JSONName string
	Doc      string
	GoType   string
	From     string
	To       string
	Pointer  bool
	TSType   string
	Optional bool
}

type enumConst struct {
	Name  string
	Value string
}

type builder struct {
	m           *manifest.Manifest
	usesBase    bool
	baseStructs []string
	idents      map[string]string
}

func buildModel(m *manifest.Manifest) (*model, error) {
	b := &builder{m: m, idents: map[string]string{}}
	md := &model{Vocabulary: m.Vocabulary}
	for _, name := range sortedKeys(m.Structs) {
		r, err := b.structRecord(name, m.Structs[name])
		if err != nil {
			return nil, err
		}
		md.Structs = append(md.Structs, r)
	}
	for _, ref := range m.Names() {
		r, err := b.typeRecord(ref)
		if err != nil {
			return nil, err
		}
		md.Types = append(md.Types, r)
		md.Names = append(md.Names, nameModel{Const: r.Const, Name: ref.Name})
		if ref.Kind == manifest.KindDecoration {
			md.Decorations = append(md.Decorations, nameModel{Const: r.Const, Name: ref.Name})
		}
	}
	md.UsesBase = b.usesBase
	slices.Sort(b.baseStructs)
	md.BaseStructs = b.baseStructs
	for _, n := range b.baseStructs {
		if err := b.claim(n, "baseline struct "+n); err != nil {
			return nil, err
		}
	}
	return md, nil
}

func (b *builder) claim(ident, owner string) error {
	if prev, dup := b.idents[ident]; dup {
		return fmt.Errorf("gen: %s and %s both map to %s", prev, owner, ident)
	}
	b.idents[ident] = owner
	return nil
}

func (b *builder) structRecord(name string, s *manifest.Struct) (recordModel, error) {
	goName := exported(name)
	r := recordModel{GoName: goName, TSName: goName, Name: name, Short: name, Doc: oneLine(s.Doc), FromFunc: goName + "FromValue"}
	if err := b.claim(goName, "struct "+name); err != nil {
		return r, err
	}
	return b.fill(r, s.Members)
}

func (b *builder) typeRecord(ref manifest.TypeRef) (recordModel, error) {
	tn, _ := manifest.ParseTypeName(ref.Name)
	goName := exported(tn.Name) + "V" + strconv.Itoa(tn.Major)
	t, _ := b.m.Type(ref.Kind, ref.Name)
	r := recordModel{
		GoName: goName, TSName: goName, Kind: string(ref.Kind), Name: ref.Name, Short: tn.Short(), Const: "Type" + goName,
		Doc: oneLine(t.Doc), FromFunc: lowerFirst(goName) + "FromValue",
	}
	if err := b.claim(goName, string(ref.Kind)+" "+ref.Name); err != nil {
		return r, err
	}
	return b.fill(r, t.Props)
}

func (b *builder) fill(r recordModel, members map[string]*manifest.Member) (recordModel, error) {
	for _, name := range sortedKeys(members) {
		mm, err := b.member(name, members[name])
		if err == nil && mm.GoName == "Encode" {
			err = fmt.Errorf("member name clashes with the Encode method")
		}
		if err != nil {
			return r, fmt.Errorf("gen: %s %s: %w", r.Name, name, err)
		}
		r.Members = append(r.Members, mm)
		enums, err := b.enums(r.GoName, mm.GoName, members[name])
		if err != nil {
			return r, err
		}
		r.Enums = append(r.Enums, enums...)
	}
	return r, nil
}

func (b *builder) enums(prefix, member string, mem *manifest.Member) ([]enumConst, error) {
	var out []enumConst
	for _, v := range mem.Values {
		name := prefix + member + exported(v)
		if err := b.claim(name, prefix+"."+member+" value "+v); err != nil {
			return nil, err
		}
		out = append(out, enumConst{Name: name, Value: strconv.Quote(v)})
	}
	return out, nil
}

func (b *builder) member(name string, mem *manifest.Member) (memberModel, error) {
	t, err := manifest.ParseMemberType(mem.Type)
	if err != nil {
		return memberModel{}, err
	}
	base, err := b.base(t.Base, mem.Values)
	if err != nil {
		return memberModel{}, err
	}
	mm := memberModel{GoName: exported(name), JSONName: name, Doc: oneLine(mem.Doc)}
	switch {
	case t.List:
		mm.GoType, mm.TSType = "[]"+base.goType, tsList(base.tsType)
		mm.From = "manifest.List(%s, " + base.fromFunc + ")"
		mm.To = "manifest.ListValue(%s, " + base.toFunc + ")"
	case t.IsStruct() && !mem.Core():
		mm.GoType, mm.TSType, mm.Pointer, mm.Optional = "*"+base.goType, base.tsType, true, true
		mm.From = "manifest.Optional(%s, " + base.fromFunc + ")"
		mm.To = "%s.Encode()"
	default:
		mm.GoType, mm.TSType = base.goType, base.tsType
		mm.From = base.fromFunc + "(%s)"
		mm.To = base.toExpr
		var def string
		if len(mem.Values) > 0 && !mem.Core() && json.Unmarshal(mem.Default, &def) == nil && def != "" {
			// An unset optional enum encodes as its default, not as "".
			mm.To = "manifest.EnumOr(" + base.toExpr + ", " + strconv.Quote(def) + ")"
		}
	}
	return mm, nil
}

type baseType struct {
	goType, tsType   string
	fromFunc, toFunc string
	toExpr           string
}

var scalars = map[string]baseType{
	manifest.TypeString:  {"string", "string", "manifest.String", "manifest.Self[string]", "%s"},
	manifest.TypeInteger: {"int64", "number", "manifest.Int", "manifest.Self[int64]", "%s"},
	manifest.TypeNumber:  {"float64", "number", "manifest.Float", "manifest.Self[float64]", "%s"},
	manifest.TypeBoolean: {"bool", "boolean", "manifest.Bool", "manifest.Self[bool]", "%s"},
}

func (b *builder) base(base string, values []string) (baseType, error) {
	if s, ok := scalars[base]; ok {
		return s, nil
	}
	if base == manifest.TypeEnum {
		s := scalars[manifest.TypeString]
		s.tsType = tsUnion(values)
		return s, nil
	}
	_, qualified, ok := b.m.Struct(base)
	if !ok {
		return baseType{}, fmt.Errorf("unknown struct %s", base)
	}
	voc, name, _ := strings.Cut(qualified, ".")
	goName := exported(name)
	if voc != b.m.Vocabulary {
		b.usesBase = true
		if !slices.Contains(b.baseStructs, goName) {
			b.baseStructs = append(b.baseStructs, goName)
		}
		return baseType{"baseline." + goName, goName, "baseline." + goName + "FromValue", "baseline." + goName + ".Encode", "%s.Encode()"}, nil
	}
	return baseType{goName, goName, goName + "FromValue", goName + ".Encode", "%s.Encode()"}, nil
}

func tsList(t string) string {
	if strings.Contains(t, "|") {
		return "(" + t + ")[]"
	}
	return t + "[]"
}

func tsUnion(values []string) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = strconv.Quote(v)
	}
	return strings.Join(parts, " | ")
}

func exported(s string) string {
	var sb strings.Builder
	up := true
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			up = true
			continue
		}
		if up {
			r = unicode.ToUpper(r)
			up = false
		}
		sb.WriteRune(r)
	}
	out := sb.String()
	if out == "" || unicode.IsDigit(rune(out[0])) {
		out = "X" + out
	}
	return out
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToLower(r)) + s[size:]
}

// oneLine makes s safe for a one-line comment in Go, TypeScript or Elixir.
// strings.Fields splits on all Unicode white space, which includes U+0085
// and the separators U+2028 and U+2029 that end a line in JavaScript.
func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return strings.ReplaceAll(strings.Join(strings.Fields(s), " "), "*/", "* /")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
