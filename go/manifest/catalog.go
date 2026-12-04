package manifest

import (
	"encoding/json"
	"fmt"
)

// Catalog is the set of manifests a server or client uses, the baseline
// first (spec/manifest.md 3).
type Catalog struct {
	manifests []*Manifest
	owner     map[string]owned
}

type owned struct {
	kind Kind
	m    *Manifest
	t    *Type
}

// NewCatalog builds a catalog of the baseline and ms. It fails on an invalid
// manifest, a second manifest of a vocabulary, and a type name used twice.
func NewCatalog(ms ...*Manifest) (*Catalog, error) {
	c := &Catalog{owner: map[string]owned{}}
	vocabularies := map[string]bool{}
	for _, m := range append([]*Manifest{Baseline()}, ms...) {
		if m == nil {
			return nil, fmt.Errorf("manifest: nil manifest")
		}
		if err := m.Validate(); err != nil {
			return nil, err
		}
		if vocabularies[m.Vocabulary] {
			return nil, fmt.Errorf("manifest: vocabulary %s given twice", m.Vocabulary)
		}
		vocabularies[m.Vocabulary] = true
		if err := c.add(m); err != nil {
			return nil, err
		}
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
	o, ok := c.owner[Canonical(name)]
	return o.kind, o.t, ok
}

// DecorationApplies reports whether name is a decoration of the catalog
// that applies to an item of kind k (block or markup) and type typ.
func (c *Catalog) DecorationApplies(name string, k Kind, typ string) bool {
	o, ok := c.owner[Canonical(name)]
	return ok && o.kind == KindDecoration && o.t.Applies(k, typ)
}

// Decode decodes props against the type of kind k named name. found is false
// when the catalog has no such type of that kind.
func (c *Catalog) Decode(k Kind, name string, props any) (r Result, found bool) {
	o, ok := c.owner[Canonical(name)]
	if !ok || o.kind != k {
		return Result{}, false
	}
	return o.m.Decode(k, name, props)
}

// PropTypes returns the member types of a block type's props, with struct
// names qualified by vocabulary, such as list<halyard.field>. ok is false
// when the catalog has no such block type.
func (c *Catalog) PropTypes(blockType string) (map[string]string, bool) {
	o, ok := c.owner[Canonical(blockType)]
	if !ok || o.kind != KindBlock {
		return nil, false
	}
	out := map[string]string{}
	for name, mem := range o.t.Props {
		out[name] = qualify(o.m, mem.Type)
	}
	return out, true
}

func qualify(m *Manifest, typ string) string {
	t, err := ParseMemberType(typ)
	if err != nil || !t.IsStruct() {
		return typ
	}
	_, q, _ := m.Struct(t.Base)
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
