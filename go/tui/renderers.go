package tui

import (
	"fmt"
	"log/slog"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/manifest"
)

// Item is what a block renderer gets: the block with its text cleaned, its
// typed props, decoded from the cleaned props, and the room it has.
//
// Server text in Item is safe to print. A renderer must not print server
// text it gets any other way.
type Item[P any] struct {
	Block    *halyard.Block
	Props    P
	Width    int
	Selected bool
}

// MarkupItem is what a markup renderer gets. It draws the header only; the
// app draws the children.
type MarkupItem struct {
	Markup *halyard.Markup
	Width  int
	Depth  int
}

// LinkItem is what a link renderer gets: the link and the names of its ends.
type LinkItem struct {
	Link     *halyard.Link
	From, To string
	Width    int
}

type blockView func(b *halyard.Block, width int, selected bool) (string, bool)

// Renderers is the set of types the client draws and how. Caps come from
// here, so the client never claims a type it cannot draw.
type Renderers struct {
	manifests []*manifest.Manifest
	cat       *manifest.Catalog
	blocks    map[string]blockView
	markup    map[string]func(MarkupItem) string
	links     map[string]func(LinkItem) string
	lenses    map[string]lensReg
	regions   map[string]regionReg
	log       *slog.Logger
}

// NewRenderers returns renderers for the baseline.
func NewRenderers() *Renderers {
	r := &Renderers{
		blocks:  map[string]blockView{},
		markup:  map[string]func(MarkupItem) string{},
		links:   map[string]func(LinkItem) string{},
		lenses:  map[string]lensReg{},
		regions: map[string]regionReg{},
		log:     slog.New(slog.DiscardHandler),
	}
	r.cat = manifest.MustCatalog()
	Block(r, baseline.TypeEntryV1, baseline.DecodeEntryV1, viewEntry)
	return r
}

// Vocabulary adds a vocabulary's manifest. Register it before its types. It
// panics when the manifest clashes with one already added, as that is a
// programming error.
func (r *Renderers) Vocabulary(m *manifest.Manifest) {
	ms := append(append([]*manifest.Manifest{}, r.manifests...), m)
	cat, err := manifest.NewCatalog(ms...)
	if err != nil {
		panic(fmt.Sprintf("tui: vocabulary %s: %v", m.Vocabulary, err))
	}
	r.manifests, r.cat = ms, cat
}

func (r *Renderers) mustKnow(k manifest.Kind, name string) string {
	kind, _, ok := r.cat.Lookup(name)
	if !ok || kind != k {
		panic(fmt.Sprintf("tui: %s %s is not in a registered vocabulary", k, name))
	}
	return manifest.Canonical(name)
}

// Block draws blocks of type typ with view. decode is the generated decoder
// of the type. A block whose props fail to decode shows as unsupported.
func Block[P any](r *Renderers, typ string, decode func(map[string]any) (P, []manifest.Problem, bool), view func(Item[P]) string) {
	name := r.mustKnow(manifest.KindBlock, typ)
	r.blocks[name] = func(b *halyard.Block, width int, selected bool) (string, bool) {
		p, _, ok := decode(b.Props)
		if !ok {
			return "", false
		}
		return view(Item[P]{Block: b, Props: p, Width: width, Selected: selected}), true
	}
}

// Markup draws the header of markup of kind kind with view.
func Markup(r *Renderers, kind string, view func(MarkupItem) string) {
	r.markup[r.mustKnow(manifest.KindMarkup, kind)] = view
}

// Link draws links of kind kind with view.
func Link(r *Renderers, kind string, view func(LinkItem) string) {
	r.links[r.mustKnow(manifest.KindLink, kind)] = view
}

// Placement is where a region type draws (spec 10.2).
type Placement string

// Placements of a region type: left of the main screen, or right of it.
const (
	Leading  Placement = "leading"
	Trailing Placement = "trailing"
)

type regionReg struct {
	place Placement
	rule  string
}

// Region draws regions of type name at place. rule is the type's
// navigation rule, [halyard.RegionPush] or [halyard.RegionReset]. Only
// registered region types are listed in caps; none is registered by
// default. It panics on an unknown place or rule.
func Region(r *Renderers, name string, place Placement, rule string) {
	if place != Leading && place != Trailing || rule != halyard.RegionPush && rule != halyard.RegionReset {
		panic(fmt.Sprintf("tui: region %s: bad placement or rule", name))
	}
	r.regions[r.mustKnow(manifest.KindRegion, name)] = regionReg{place: place, rule: rule}
}

// Remove stops drawing type name, so it is no longer claimed. The server
// then sends its baseline fallback. Baseline types cannot be removed.
func (r *Renderers) Remove(name string) {
	n := manifest.Canonical(name)
	delete(r.blocks, n)
	delete(r.markup, n)
	delete(r.links, n)
	delete(r.lenses, n)
	delete(r.regions, n)
}

// SetLogger sets where unsupported types are reported. The default
// discards. Reports hold type names only, never pages or values.
func (r *Renderers) SetLogger(l *slog.Logger) { r.log = l }

// Caps returns the registered types, lenses and region types, plus
// [halyard.EditCap] (the session applies edit frames), and the core
// features the app supports: bulk actions and uploads.
func (r *Renderers) Caps() manifest.Caps {
	names := []string{halyard.EditCap, halyard.ManyCap, halyard.UploadCap}
	for n := range r.lenses {
		names = append(names, n)
	}
	for n := range r.regions {
		names = append(names, n)
	}
	for n := range r.blocks {
		names = append(names, n)
	}
	for n := range r.markup {
		names = append(names, n)
	}
	for n := range r.links {
		names = append(names, n)
	}
	c, err := manifest.NewCaps(names...)
	if err != nil {
		panic(fmt.Sprintf("tui: caps: %v", err))
	}
	return c
}

// PropTypes gives the prop types of registered block types, for optimistic
// set.
func (r *Renderers) PropTypes(blockType string) (map[string]string, bool) {
	return r.cat.PropTypes(blockType)
}

// Catalog returns the catalog of registered vocabularies.
func (r *Renderers) Catalog() *manifest.Catalog { return r.cat }

// block draws b. A panic in a renderer is recovered and the block shows as
// unsupported.
func (r *Renderers) block(b *halyard.Block, width int, selected bool) (out string) {
	view, ok := r.blocks[manifest.Canonical(b.Type)]
	if ok {
		func() {
			defer func() {
				if p := recover(); p != nil {
					ok = false
					r.log.Error("renderer panicked", "type", Line(b.Type))
				}
			}()
			out, ok = view(b, width, selected)
		}()
	}
	if !ok {
		r.log.Warn("unsupported block", "type", Line(b.Type))
		return unsupported(Line(b.Type), b.Name(), width)
	}
	return out
}

func (r *Renderers) markupHeader(m *halyard.Markup, width, depth int) string {
	if view, ok := r.markup[manifest.Canonical(m.Kind)]; ok {
		return view(MarkupItem{Markup: m, Width: width, Depth: depth})
	}
	if manifest.SameType(m.Kind, baseline.TypeSectionV1) {
		return Styles.Section.Render(m.Name())
	}
	r.log.Warn("unsupported markup", "kind", Line(m.Kind))
	return unsupported(Line(m.Kind), m.Name(), width)
}

func (r *Renderers) link(l *halyard.Link, from, to string, width int) string {
	if view, ok := r.links[manifest.Canonical(l.Kind)]; ok {
		return view(LinkItem{Link: l, From: from, To: to, Width: width})
	}
	if manifest.SameType(l.Kind, baseline.TypeRelatedV1) {
		return Styles.Dim.Render(l.Name()+": ") + from + " → " + to
	}
	r.log.Warn("unsupported link", "kind", Line(l.Kind))
	return Styles.Dim.Render("! "+Line(l.Kind)+": ") + from + " → " + to
}
