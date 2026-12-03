package manifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Scalar member types.
const (
	TypeString  = "string"
	TypeInteger = "integer"
	TypeNumber  = "number"
	TypeBoolean = "boolean"
	TypeEnum    = "enum"
)

var scalarTypes = []string{TypeString, TypeInteger, TypeNumber, TypeBoolean, TypeEnum}

// MemberType is a parsed member type.
type MemberType struct {
	// List is true for list<Base>.
	List bool
	// Base is a scalar type, enum, or a struct name as written.
	Base string
}

// IsStruct reports whether the base type names a struct.
func (t MemberType) IsStruct() bool { return !slices.Contains(scalarTypes, t.Base) }

// ParseMemberType parses a member type such as list<halyard.field>.
func ParseMemberType(s string) (MemberType, error) {
	inner, list := strings.CutPrefix(s, "list<")
	if list {
		var ok bool
		if inner, ok = strings.CutSuffix(inner, ">"); !ok {
			return MemberType{}, fmt.Errorf("bad type %q", s)
		}
		if strings.HasPrefix(inner, "list<") {
			return MemberType{}, fmt.Errorf("type %q: a list of lists is not allowed", s)
		}
	}
	if !validBase(inner) {
		return MemberType{}, fmt.Errorf("bad type %q", s)
	}
	return MemberType{List: list, Base: inner}, nil
}

func validBase(s string) bool {
	if slices.Contains(scalarTypes, s) {
		return true
	}
	if rest, ok := strings.CutPrefix(s, BaselineVocabulary+"."); ok {
		return namePattern.MatchString(rest)
	}
	return namePattern.MatchString(s)
}

// Struct returns the struct a struct base names, and its qualified name
// vocabulary.name. ok is false when there is no such struct.
func (m *Manifest) Struct(base string) (s *Struct, qualified string, ok bool) {
	src, name := m, base
	if rest, cut := strings.CutPrefix(base, BaselineVocabulary+"."); cut {
		name = rest
		if m.Vocabulary != BaselineVocabulary {
			src = Baseline()
		}
	}
	s, ok = src.Structs[name]
	return s, src.Vocabulary + "." + name, ok
}

type validator struct {
	m    *Manifest
	errs []error
}

func (v *validator) fail(where, format string, args ...any) {
	v.errs = append(v.errs, fmt.Errorf("manifest %s: %s: %s", v.m.Vocabulary, where, fmt.Sprintf(format, args...)))
}

// Validate checks the rules of spec/manifest.md section 2.
func (m *Manifest) Validate() error {
	v := &validator{m: m}
	v.top()
	for _, name := range sortedKeys(m.Structs) {
		v.structDef(name, m.Structs[name])
	}
	seen := map[string]Kind{}
	for _, k := range Kinds {
		for _, name := range sortedKeys(m.TypesOf(k)) {
			v.typeDef(k, name, m.TypesOf(k)[name], seen)
		}
	}
	v.cycles()
	return errors.Join(v.errs...)
}

func (v *validator) top() {
	if v.m.HalyardManifest != FormatVersion {
		v.fail("halyardManifest", "want %d, got %d", FormatVersion, v.m.HalyardManifest)
	}
	if !namePattern.MatchString(v.m.Vocabulary) {
		v.fail("vocabulary", "bad name %q", v.m.Vocabulary)
	}
}

func (v *validator) structDef(name string, s *Struct) {
	where := "struct " + name
	if s == nil {
		v.fail(where, "null")
		return
	}
	if !namePattern.MatchString(name) || slices.Contains(scalarTypes, name) || name == "list" {
		v.fail(where, "bad struct name")
	}
	v.members(where, s.Members, s.Reserved)
}

func (v *validator) typeDef(k Kind, name string, t *Type, seen map[string]Kind) {
	where := string(k) + " " + name
	if t == nil {
		v.fail(where, "null")
		return
	}
	if !isCanonical(name) {
		v.fail(where, "type name must be name@major")
	}
	if other, dup := seen[name]; dup {
		v.fail(where, "name also used by a %s", other)
	}
	seen[name] = k
	v.members(where, t.Props, t.Reserved)
	v.lensLists(k, where, t)
	v.appliesTo(k, where, t)
}

func (v *validator) appliesTo(k Kind, where string, t *Type) {
	if t.AppliesTo == nil {
		return
	}
	if k != KindDecoration {
		v.fail(where, "only a decoration has appliesTo")
		return
	}
	if len(t.AppliesTo) == 0 {
		v.fail(where, "appliesTo is empty; leave it out to apply to everything")
	}
	seen := map[string]bool{}
	for _, a := range t.AppliesTo {
		switch {
		case seen[a]:
			v.fail(where, "appliesTo lists %q twice", a)
		case a == TargetBlock || a == TargetMarkup:
		case !isCanonical(a):
			v.fail(where, "appliesTo entry %q is neither block, markup nor a type name name@major", a)
		}
		seen[a] = true
	}
}

func (v *validator) lensLists(k Kind, where string, t *Type) {
	lists := slices.Concat(t.Blocks, t.Markup, t.Links)
	if k != KindLens && len(lists) > 0 {
		v.fail(where, "only a lens lists types")
	}
	for _, n := range lists {
		if _, err := ParseTypeName(n); err != nil {
			v.fail(where, "bad listed type %q", n)
		}
	}
}

func (v *validator) members(where string, ms map[string]*Member, reserved []string) {
	for _, name := range sortedKeys(ms) {
		v.member(where+": "+name, name, ms[name])
	}
	seen := map[string]bool{}
	for _, r := range reserved {
		switch {
		case !memberPattern.MatchString(r):
			v.fail(where, "bad reserved name %q", r)
		case seen[r]:
			v.fail(where, "reserved name %q twice", r)
		case ms[r] != nil:
			v.fail(where, "reserved name %q is a member", r)
		}
		seen[r] = true
	}
}

func (v *validator) member(where, name string, mem *Member) {
	if mem == nil {
		v.fail(where, "null")
		return
	}
	if !memberPattern.MatchString(name) {
		v.fail(where, "bad member name")
	}
	t, err := ParseMemberType(mem.Type)
	if err != nil {
		v.fail(where, "%v", err)
		return
	}
	if mem.Role != "" && mem.Role != RoleCore {
		v.fail(where, "bad role %q", mem.Role)
	}
	v.values(where, t, mem.Values)
	if t.IsStruct() {
		if _, _, ok := v.m.Struct(t.Base); !ok {
			v.fail(where, "unknown struct %q", t.Base)
			return
		}
	}
	v.defaults(where, t, mem)
}

func (v *validator) values(where string, t MemberType, values []string) {
	if t.Base != TypeEnum {
		if values != nil {
			v.fail(where, "values on a type that is not an enum")
		}
		return
	}
	if len(values) == 0 {
		v.fail(where, "an enum needs values")
	}
	seen := map[string]bool{}
	for _, s := range values {
		if seen[s] {
			v.fail(where, "value %q twice", s)
		}
		seen[s] = true
	}
}

func (v *validator) defaults(where string, t MemberType, mem *Member) {
	has := mem.Default != nil
	switch {
	case mem.Core() && has:
		v.fail(where, "a core member has no default")
	case mem.Core():
	case t.IsStruct() && !t.List && has:
		v.fail(where, "a struct member's default is absent")
	case t.IsStruct() && !t.List:
	case !has:
		v.fail(where, "an optional member needs a default")
	default:
		v.checkDefault(where, mem)
	}
}

func (v *validator) checkDefault(where string, mem *Member) {
	var raw any
	if err := json.Unmarshal(mem.Default, &raw); err != nil {
		v.fail(where, "bad default: %v", err)
		return
	}
	d := &decoder{m: v.m}
	if _, ok := d.value(mem, normalize(raw), ""); !ok || len(d.problems) > 0 {
		v.fail(where, "default does not match the type")
	}
}

func (v *validator) cycles() {
	state := map[string]int{}
	var visit func(name string) bool
	visit = func(name string) bool {
		switch state[name] {
		case 1:
			return true
		case 2:
			return false
		}
		state[name] = 1
		for _, mem := range v.m.Structs[name].membersOrNil() {
			t, err := ParseMemberType(mem.Type)
			if err == nil && t.IsStruct() && v.m.Structs[t.Base] != nil && visit(t.Base) {
				return true
			}
		}
		state[name] = 2
		return false
	}
	for _, name := range sortedKeys(v.m.Structs) {
		if visit(name) {
			v.fail("struct "+name, "contains itself")
			return
		}
	}
}

func (s *Struct) membersOrNil() map[string]*Member {
	if s == nil {
		return nil
	}
	return s.Members
}
