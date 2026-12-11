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
	if vocab, name, ok := strings.Cut(s, "."); ok {
		return namePattern.MatchString(vocab) && namePattern.MatchString(name)
	}
	return namePattern.MatchString(s)
}

// finder returns the manifest of a vocabulary, or nil.
type finder func(vocab string) *Manifest

// Struct returns the struct a struct base names, and its qualified name
// vocabulary.name. A base without a vocabulary, or with the manifest's own,
// names a struct of the manifest; halyard.x names a baseline struct. ok is
// false when there is no such struct, or it is in another vocabulary.
func (m *Manifest) Struct(base string) (s *Struct, qualified string, ok bool) {
	s, _, qualified, ok = m.structIn(base, nil)
	return s, qualified, ok
}

// structIn is Struct that finds other vocabularies with find, and also
// returns the manifest that defines the struct.
func (m *Manifest) structIn(base string, find finder) (s *Struct, owner *Manifest, qualified string, ok bool) {
	vocab, name, cut := strings.Cut(base, ".")
	if !cut {
		vocab, name = m.Vocabulary, base
	}
	switch {
	case vocab == m.Vocabulary:
		owner = m
	case vocab == BaselineVocabulary:
		owner = Baseline()
	case find != nil:
		owner = find(vocab)
	}
	qualified = vocab + "." + name
	if owner == nil {
		return nil, nil, qualified, false
	}
	s, ok = owner.Structs[name]
	return s, owner, qualified, ok
}

// refersTo reports whether the manifest may refer to vocabulary vocab:
// its own, the baseline, or one in requires (spec/manifest.md 2.7).
func (m *Manifest) refersTo(vocab string) bool {
	return vocab == m.Vocabulary || vocab == BaselineVocabulary || slices.Contains(m.Requires, vocab)
}

// MaxDefaultValues is the most JSON values that one default may expand
// to, nested defaults included. A few small nested list defaults can
// otherwise expand to millions of values.
const MaxDefaultValues = 10000

// MaxTotalDefaultValues is the most JSON values that all defaults of a
// manifest together may expand to.
const MaxTotalDefaultValues = 100000

type validator struct {
	m      *Manifest
	errs   []error
	cyclic bool
	sizes  map[string]int
	total  int
}

func (v *validator) fail(where, format string, args ...any) {
	msg := fmt.Sprintf("manifest %s: %s: %s", v.m.Vocabulary, where, fmt.Sprintf(format, args...))
	v.errs = append(v.errs, errors.New(escapeControl(msg)))
}

// Validate checks the rules of spec/manifest.md section 2.
func (m *Manifest) Validate() error {
	v := &validator{m: m, sizes: map[string]int{}}
	v.cyclic = v.cycle() != ""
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
	if v.m.Requires == nil {
		return
	}
	seen := map[string]bool{}
	for _, r := range v.m.Requires {
		switch {
		case !namePattern.MatchString(r):
			v.fail("requires", "bad vocabulary name %q", r)
		case r == BaselineVocabulary:
			v.fail("requires", "halyard is always implied; do not list it")
		case r == v.m.Vocabulary:
			v.fail("requires", "lists the manifest's own vocabulary")
		case seen[r]:
			v.fail("requires", "lists %q twice", r)
		}
		seen[r] = true
	}
}

// ref checks a reference to a full type name outside appliesTo.
func (v *validator) ref(where, what, name string) {
	t, err := ParseTypeName(name)
	switch {
	case err != nil:
		v.fail(where, "%s %q is not a type name vocab.name@major", what, name)
	case !v.m.refersTo(t.Vocab):
		v.fail(where, "%s %q is in vocabulary %s, which is not in requires", what, name, t.Vocab)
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
	if !IsShortName(name) {
		v.fail(where, "a key must be a short type name name@major")
	}
	if other, dup := seen[name]; dup {
		v.fail(where, "name also used by a %s", other)
	}
	seen[name] = k
	v.members(where, t.Props, t.Reserved)
	v.lensLists(k, where, t)
	v.appliesTo(k, where, t)
	v.fallbacks(k, v.m.Full(name), where, t)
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
		case a == TargetBlock || a == TargetMarkup || a == TargetPage:
		case !IsTypeName(a):
			v.fail(where, "appliesTo entry %q is neither block, markup, page nor a full type name", a)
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
		v.ref(where, "listed type", n)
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
		vocab, _, cut := strings.Cut(t.Base, ".")
		switch {
		case cut && !v.m.refersTo(vocab):
			v.fail(where, "struct %q is in vocabulary %s, which is not in requires", t.Base, vocab)
			return
		case cut && vocab != v.m.Vocabulary && vocab != BaselineVocabulary:
			// Another manifest of the set defines it; the catalog checks it.
			v.defaults(where, t, mem, false)
			return
		}
		if _, _, ok := v.m.Struct(t.Base); !ok {
			v.fail(where, "unknown struct %q", t.Base)
			return
		}
	}
	v.defaults(where, t, mem, true)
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

func (v *validator) defaults(where string, t MemberType, mem *Member, check bool) {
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
	case v.cyclic || !check:
		// Decoding a default of a struct that contains itself never ends.
		// The cycle is reported instead.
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
	n := v.size(mem, normalize(raw))
	if n > MaxDefaultValues {
		v.fail(where, "default expands to more than %d values", MaxDefaultValues)
		return
	}
	if v.total += n; v.total > MaxTotalDefaultValues {
		if v.total-n <= MaxTotalDefaultValues {
			v.fail(where, "the defaults expand to more than %d values in total", MaxTotalDefaultValues)
		}
		return
	}
	d := &decoder{m: v.m}
	if _, ok := d.value(mem, normalize(raw), ""); !ok || len(d.problems) > 0 {
		v.fail(where, "default does not match the type")
	}
}

func (v *validator) cycles() {
	if name := v.cycle(); name != "" {
		v.fail("struct "+name, "contains itself")
	}
}

// cycle returns the first struct, in name order, that contains itself, or "".
func (v *validator) cycle() string {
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
			if mem == nil {
				continue
			}
			t, err := ParseMemberType(mem.Type)
			if err != nil || !t.IsStruct() {
				continue
			}
			base := v.localStruct(t.Base)
			if v.m.Structs[base] != nil && visit(base) {
				return true
			}
		}
		state[name] = 2
		return false
	}
	for _, name := range sortedKeys(v.m.Structs) {
		if visit(name) {
			return name
		}
	}
	return ""
}

// localStruct returns the name in m.Structs that a struct base refers to.
func (v *validator) localStruct(base string) string {
	return strings.TrimPrefix(base, v.m.Vocabulary+".")
}

// size returns the number of JSON values that x expands to when it is
// decoded as mem, with nested defaults, capped at MaxDefaultValues+1. The
// manifest must not contain a cycle. The work is proportional to x: the
// defaults of a struct's members are summed once per struct, and counting
// stops at the cap.
func (v *validator) size(mem *Member, x any) int {
	t, err := ParseMemberType(mem.Type)
	if err != nil {
		return 1
	}
	items, ok := x.([]any)
	if !t.List || !ok {
		return v.single(t.Base, x)
	}
	n := 1
	for _, item := range items {
		if n = capped(n + v.single(t.Base, item)); n > MaxDefaultValues {
			break
		}
	}
	return n
}

func (v *validator) single(base string, x any) int {
	obj, ok := x.(map[string]any)
	if !ok || !(MemberType{Base: base}).IsStruct() {
		return 1
	}
	s, qualified, ok := v.m.Struct(base)
	if !ok || s == nil {
		return 1
	}
	n := capped(1 + v.defaultsSize(qualified, s))
	// A given value replaces the member's default, but a bad value falls
	// back to it, so count the larger of the two.
	for name, given := range obj {
		mem := s.Members[name]
		if mem == nil {
			continue
		}
		d := v.memberDefaultSize(qualified, name, mem)
		if n = capped(n + max(v.size(mem, given), d) - d); n > MaxDefaultValues {
			break
		}
	}
	return n
}

// defaultsSize returns the sum of the defaults of a struct's members: what
// an empty object adds.
func (v *validator) defaultsSize(qualified string, s *Struct) int {
	key := "struct " + qualified
	if n, ok := v.sizes[key]; ok {
		return n
	}
	n := 0
	for name, mem := range s.Members {
		if mem != nil {
			n = capped(n + v.memberDefaultSize(qualified, name, mem))
		}
	}
	v.sizes[key] = n
	return n
}

func (v *validator) memberDefaultSize(qualified, name string, mem *Member) int {
	if mem.Core() || mem.Default == nil {
		return 0
	}
	key := "member " + qualified + "/" + name
	if n, ok := v.sizes[key]; ok {
		return n
	}
	var raw any
	n := 1
	if json.Unmarshal(mem.Default, &raw) == nil {
		n = v.size(mem, normalize(raw))
	}
	v.sizes[key] = n
	return n
}

func capped(n int) int { return min(n, MaxDefaultValues+1) }

func (s *Struct) membersOrNil() map[string]*Member {
	if s == nil {
		return nil
	}
	return s.Members
}
