package manifest

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Catalog is the set of manifests a server or client uses, the baseline
// first, then the others in code-point order of their vocabulary
// (spec/manifest.md 3).
type Catalog struct {
	manifests []*Manifest
	byVocab   map[string]*Manifest
	owner     map[string]owned
}

type owned struct {
	kind Kind
	m    *Manifest
	t    *Type
}

// NewCatalog builds a catalog of the baseline and ms. It fails when the set
// is not valid (spec/manifest.md 3).
func NewCatalog(ms ...*Manifest) (*Catalog, error) {
	c := &Catalog{owner: map[string]owned{}, byVocab: map[string]*Manifest{}}
	others := slices.Clone(ms)
	for _, m := range others {
		if m == nil {
			return nil, fmt.Errorf("manifest: nil manifest")
		}
		if m.Vocabulary == BaselineVocabulary {
			return nil, fmt.Errorf("manifest: only the baseline is named %s", BaselineVocabulary)
		}
	}
	slices.SortStableFunc(others, func(a, b *Manifest) int { return strings.Compare(a.Vocabulary, b.Vocabulary) })
	for _, m := range append([]*Manifest{Baseline()}, others...) {
		if err := m.Validate(); err != nil {
			return nil, err
		}
		if c.byVocab[m.Vocabulary] != nil {
			return nil, fmt.Errorf("manifest: vocabulary %s given twice", m.Vocabulary)
		}
		c.byVocab[m.Vocabulary] = m
		if err := c.add(m); err != nil {
			return nil, err
		}
	}
	if err := c.checkRequires(); err != nil {
		return nil, err
	}
	if err := c.checkRefs(); err != nil {
		return nil, err
	}
	if err := c.checkTargets(); err != nil {
		return nil, err
	}
	if err := c.checkFallbacks(); err != nil {
		return nil, err
	}
	return c, nil
}

// checkTargets fails when a decoration's appliesTo names a type of the
// catalog that is neither a block type nor a markup kind. Names outside the
// catalog are allowed: another server may define them.
func (c *Catalog) checkTargets() error {
	for _, m := range c.manifests {
		for _, name := range sortedKeys(m.Decorations) {
			for _, a := range m.Decorations[name].AppliesTo {
				if o, ok := c.owner[a]; ok && o.kind != KindBlock && o.kind != KindMarkup {
					return fmt.Errorf("manifest: decoration %s applies to %s %s", name, o.kind, a)
				}
			}
		}
	}
	return nil
}

// checkRequires fails when a required vocabulary is not in the set, or
// requires forms a cycle.
func (c *Catalog) checkRequires() error {
	for _, m := range c.manifests {
		for _, r := range m.Requires {
			if c.byVocab[r] == nil {
				return fmt.Errorf("manifest %s: requires %s, which is not in the set", m.Vocabulary, r)
			}
		}
	}
	state := map[string]int{}
	var visit func(m *Manifest) bool
	visit = func(m *Manifest) bool {
		switch state[m.Vocabulary] {
		case 1:
			return true
		case 2:
			return false
		}
		state[m.Vocabulary] = 1
		for _, r := range m.Requires {
			if visit(c.byVocab[r]) {
				return true
			}
		}
		state[m.Vocabulary] = 2
		return false
	}
	for _, m := range c.manifests {
		if visit(m) {
			return fmt.Errorf("manifest %s: requires forms a cycle", m.Vocabulary)
		}
	}
	return nil
}

// checkRefs fails when a reference to another vocabulary, other than in
// appliesTo, does not resolve to a type or struct of the right kind.
// Fallback targets are checked by checkFallbacks.
func (c *Catalog) checkRefs() error {
	for _, m := range c.manifests {
		check := func(where string, ms map[string]*Member) error {
			for _, name := range sortedKeys(ms) {
				t, err := ParseMemberType(ms[name].Type)
				if err != nil || !t.IsStruct() {
					continue
				}
				if _, _, q, ok := m.structIn(t.Base, c.find); !ok && strings.Contains(t.Base, ".") {
					return fmt.Errorf("manifest %s: %s: %s: struct %s is not in the set", m.Vocabulary, where, name, q)
				}
			}
			return nil
		}
		for _, name := range sortedKeys(m.Structs) {
			if err := check("struct "+name, m.Structs[name].Members); err != nil {
				return err
			}
		}
		for _, k := range Kinds {
			for _, name := range sortedKeys(m.TypesOf(k)) {
				t := m.TypesOf(k)[name]
				if err := check(string(k)+" "+name, t.Props); err != nil {
					return err
				}
				for _, l := range []struct {
					kind  Kind
					names []string
				}{{KindBlock, t.Blocks}, {KindMarkup, t.Markup}, {KindLink, t.Links}} {
					for _, n := range l.names {
						if vocab, _, _ := splitFull(n); vocab == m.Vocabulary {
							continue
						}
						if o, ok := c.owner[n]; !ok || o.kind != l.kind {
							return fmt.Errorf("manifest %s: lens %s: %s is not a %s of the set", m.Vocabulary, name, n, l.kind)
						}
					}
				}
			}
		}
	}
	return nil
}

func (c *Catalog) find(vocab string) *Manifest { return c.byVocab[vocab] }

// MustCatalog is NewCatalog that panics on error.
func MustCatalog(ms ...*Manifest) *Catalog {
	c, err := NewCatalog(ms...)
	if err != nil {
		panic(err)
	}
	return c
}

func (c *Catalog) add(m *Manifest) error {
	for _, ref := range m.Names() {
		if prev, dup := c.owner[ref.Name]; dup {
			return fmt.Errorf("manifest: type %s is in %s and %s", ref.Name, prev.m.Vocabulary, m.Vocabulary)
		}
		t, _ := m.Type(ref.Kind, ref.Name)
		if t == nil {
			return fmt.Errorf("manifest: no %s %s", ref.Kind, ref.Name)
		}
		c.owner[ref.Name] = owned{kind: ref.Kind, m: m, t: t}
	}
	c.manifests = append(c.manifests, m)
	return nil
}

// Manifests returns the manifests, the baseline first.
func (c *Catalog) Manifests() []*Manifest { return c.manifests }

// Types returns every type in catalog order (core spec 18.1).
func (c *Catalog) Types() []TypeRef {
	out := []TypeRef{}
	for _, m := range c.manifests {
		out = append(out, m.Names()...)
	}
	return out
}

// Lookup returns the type named name and its kind.
func (c *Catalog) Lookup(name string) (Kind, *Type, bool) {
	o, ok := c.owner[name]
	return o.kind, o.t, ok
}

// DecorationApplies reports whether name is a decoration of the catalog
// that applies to an item of kind k (block or markup) and type typ.
func (c *Catalog) DecorationApplies(name string, k Kind, typ string) bool {
	o, ok := c.owner[name]
	return ok && o.kind == KindDecoration && o.t.Applies(k, typ)
}

// Decode decodes props against the type of kind k named name. found is false
// when the catalog has no such type of that kind.
func (c *Catalog) Decode(k Kind, name string, props any) (r Result, found bool) {
	o, ok := c.owner[name]
	if !ok || o.kind != k {
		return Result{}, false
	}
	return o.m.decode(o.t, props, c.find), true
}

// PropTypes returns the member types of a block type's props, with struct
// names qualified by vocabulary, such as list<halyard.field>. ok is false
// when the catalog has no such block type.
func (c *Catalog) PropTypes(blockType string) (map[string]string, bool) {
	o, ok := c.owner[blockType]
	if !ok || o.kind != KindBlock {
		return nil, false
	}
	out := map[string]string{}
	for name, mem := range o.t.Props {
		out[name] = qualify(o.m, mem.Type)
	}
	return out, true
}

// Vocabulary returns the manifest of a vocabulary of the catalog.
func (c *Catalog) Vocabulary(vocab string) (*Manifest, bool) {
	m, ok := c.byVocab[vocab]
	return m, ok
}

func qualify(m *Manifest, typ string) string {
	t, err := ParseMemberType(typ)
	if err != nil || !t.IsStruct() {
		return typ
	}
	_, _, q, _ := m.structIn(t.Base, nil)
	if t.List {
		return "list<" + q + ">"
	}
	return q
}

// CatalogJSON returns the catalog document (core spec 18.1).
func (c *Catalog) CatalogJSON() ([]byte, error) {
	return json.Marshal(struct {
		Types []TypeRef `json:"types"`
	}{c.Types()})
}

// ManifestsJSON returns {"manifests": [...]} with every manifest in canonical
// JSON, the baseline first.
func (c *Catalog) ManifestsJSON() ([]byte, error) {
	return json.Marshal(struct {
		Manifests []*Manifest `json:"manifests"`
	}{c.manifests})
}
