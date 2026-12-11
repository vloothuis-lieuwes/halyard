// Package manifest implements Halyard vocabulary manifests (spec/manifest.md):
// parsing and validation, tolerant decoding of props, catalogs, caps and the
// compatibility check.
package manifest

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
)

// FormatVersion is the manifest format this package reads.
const FormatVersion = 1

// BaselineVocabulary is the name of the baseline vocabulary.
const BaselineVocabulary = "halyard"

// Kind is the kind of a type: block, markup, link, lens, decoration,
// action or region.
type Kind string

// Kinds of types.
const (
	KindBlock  Kind = "block"
	KindMarkup Kind = "markup"
	KindLink   Kind = "link"
	KindLens   Kind = "lens"
	// KindDecoration is a presentation effect on a block, markup or page.
	KindDecoration Kind = "decoration"
	// KindAction is an action kind that runs on the client (core 6.1.3).
	KindAction Kind = "action"
	// KindRegion is a region type (core 10.2).
	KindRegion Kind = "region"
	// KindPage is not a kind of type: it names a page as the item a
	// decoration applies to (core 20.4). It is not in Kinds.
	KindPage Kind = "page"
)

// Kinds lists every kind in catalog order.
var Kinds = []Kind{KindBlock, KindMarkup, KindLink, KindLens, KindDecoration, KindAction, KindRegion}

// Manifest describes one vocabulary.
type Manifest struct {
	HalyardManifest int                `json:"halyardManifest"`
	Vocabulary      string             `json:"vocabulary"`
	Requires        []string           `json:"requires,omitempty"`
	Doc             string             `json:"doc,omitempty"`
	Structs         map[string]*Struct `json:"structs,omitempty"`
	Blocks          map[string]*Type   `json:"blocks,omitempty"`
	Markup          map[string]*Type   `json:"markup,omitempty"`
	Links           map[string]*Type   `json:"links,omitempty"`
	Lenses          map[string]*Type   `json:"lenses,omitempty"`
	Decorations     map[string]*Type   `json:"decorations,omitempty"`
	Actions         map[string]*Type   `json:"actions,omitempty"`
	Regions         map[string]*Type   `json:"regions,omitempty"`
}

// Struct is a named record type.
type Struct struct {
	Doc      string             `json:"doc,omitempty"`
	Members  map[string]*Member `json:"members,omitempty"`
	Reserved []string           `json:"reserved,omitempty"`
}

// Type is a block type, markup kind, link kind, lens, decoration or action
// kind.
type Type struct {
	Doc      string             `json:"doc,omitempty"`
	Props    map[string]*Member `json:"props,omitempty"`
	Reserved []string           `json:"reserved,omitempty"`
	Blocks   []string           `json:"blocks,omitempty"`
	Markup   []string           `json:"markup,omitempty"`
	Links    []string           `json:"links,omitempty"`
	// AppliesTo is for decorations only: the targets, as the categories
	// "block", "markup" and "page" and type names. Nil: every block and
	// markup, no page.
	AppliesTo []string `json:"appliesTo,omitempty"`
	// Fallback is for block types, markup kinds and link kinds only: how
	// the type becomes an older type, most preferred first.
	Fallback []*Fallback `json:"fallback,omitempty"`
}

// Target categories of a decoration's AppliesTo.
const (
	TargetBlock  = "block"
	TargetMarkup = "markup"
	TargetPage   = "page"
)

// Applies reports whether decoration t applies to an item of kind k (block,
// markup or page) and type typ. A page has no type: typ is ignored.
func (t *Type) Applies(k Kind, typ string) bool {
	if k == KindPage {
		return slices.Contains(t.AppliesTo, TargetPage)
	}
	if k != KindBlock && k != KindMarkup {
		return false
	}
	if t.AppliesTo == nil {
		return true
	}
	for _, a := range t.AppliesTo {
		if a == string(k) || a == typ {
			return true
		}
	}
	return false
}

// Member is one prop of a type or one member of a struct.
type Member struct {
	Type    string          `json:"type"`
	Role    string          `json:"role,omitempty"`
	Default json.RawMessage `json:"default,omitempty"`
	Values  []string        `json:"values,omitempty"`
	Doc     string          `json:"doc,omitempty"`
}

// RoleCore marks a required member without a default.
const RoleCore = "core"

// Core reports whether the member is core.
func (m *Member) Core() bool { return m.Role == RoleCore }

// Parse reads and validates a manifest document. Unknown members, invalid
// UTF-8 and content after the document are errors.
func Parse(data []byte) (*Manifest, error) {
	var m Manifest
	if err := decodeStrict(data, &m); err != nil {
		return nil, escapeError(fmt.Errorf("manifest: %w", err))
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// MustParse is Parse that panics on error, for generated code.
func MustParse(data []byte) *Manifest {
	m, err := Parse(data)
	if err != nil {
		panic(err)
	}
	return m
}

// JSON returns the canonical JSON of the manifest: compact, keys sorted.
func (m *Manifest) JSON() ([]byte, error) {
	return json.Marshal(m)
}

// TypesOf returns the types of one kind.
func (m *Manifest) TypesOf(k Kind) map[string]*Type {
	switch k {
	case KindBlock:
		return m.Blocks
	case KindMarkup:
		return m.Markup
	case KindLink:
		return m.Links
	case KindLens:
		return m.Lenses
	case KindDecoration:
		return m.Decorations
	case KindAction:
		return m.Actions
	case KindRegion:
		return m.Regions
	}
	return nil
}

// Type returns the type of kind k with the full type name name.
func (m *Manifest) Type(k Kind, name string) (*Type, bool) {
	vocab, short, ok := splitFull(name)
	if !ok || vocab != m.Vocabulary {
		return nil, false
	}
	t, ok := m.TypesOf(k)[short]
	return t, ok
}

// Full returns the full type name of the map key key.
func (m *Manifest) Full(key string) string { return FullName(m.Vocabulary, key) }

// Names returns the full name of every type of the manifest in catalog
// order: by kind, then by name.
func (m *Manifest) Names() []TypeRef {
	var out []TypeRef
	for _, k := range Kinds {
		keys := sortedKeys(m.TypesOf(k))
		names := make([]string, len(keys))
		for i, n := range keys {
			names[i] = m.Full(n)
		}
		slices.Sort(names)
		for _, n := range names {
			out = append(out, TypeRef{Kind: k, Name: n})
		}
	}
	return out
}

// TypeRef names one type of a catalog.
type TypeRef struct {
	Kind Kind   `json:"kind"`
	Name string `json:"name"`
}

//go:embed halyard.json
var baselineJSON []byte

var (
	baselineOnce sync.Once
	baselineM    *Manifest
)

// Baseline returns the baseline vocabulary (core spec 17). Callers must not
// change it.
func Baseline() *Manifest {
	baselineOnce.Do(func() { baselineM = MustParse(baselineJSON) })
	return baselineM
}

// BaselineJSON returns the baseline manifest file as shipped.
func BaselineJSON() []byte { return slices.Clone(baselineJSON) }

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

var (
	baselineCatOnce sync.Once
	baselineCat     *Catalog
)

// BaselineCatalog returns the catalog of the baseline only.
func BaselineCatalog() *Catalog {
	baselineCatOnce.Do(func() { baselineCat = MustCatalog() })
	return baselineCat
}
