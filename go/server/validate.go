package server

import (
	"fmt"
	"slices"

	halyard "github.com/sourcehaven-bv/halyard/go"
	"github.com/sourcehaven-bv/halyard/go/manifest"
)

// CheckPage checks a page against the catalog and the caps
// (spec/manifest.md 4.4). It returns one line per problem, for logs only:
// a type outside the caps and the baseline, a type not in the catalog, an
// undeclared prop, and any decoding problem.
func CheckPage(cat *manifest.Catalog, caps manifest.Caps, p *halyard.Page) []string {
	var out []string
	if err := halyard.Validate(p); err != nil {
		out = append(out, err.Error())
	}
	if p.Lens != "" {
		out = append(out, checkItem(cat, caps, manifest.KindLens, "page", p.Lens, p.Props)...)
	} else if len(p.Props) > 0 {
		out = append(out, "page: props without a lens")
	}
	out = append(out, checkBlocks(cat, caps, p.Blocks)...)
	out = append(out, checkMarkup(cat, caps, p.Markup)...)
	for i := range p.Links {
		l := &p.Links[i]
		out = append(out, checkItem(cat, caps, manifest.KindLink, "link "+l.ID, l.Kind, l.Props)...)
	}
	return out
}

// CheckFrame checks the page or patch of a frame like CheckPage.
func CheckFrame(cat *manifest.Catalog, caps manifest.Caps, f *halyard.Frame) []string {
	switch {
	case f == nil:
		return nil
	case f.Page != nil:
		return CheckPage(cat, caps, f.Page)
	case f.Patch != nil:
		return slices.Concat(checkBlocks(cat, caps, f.Patch.Blocks), checkMarkup(cat, caps, f.Patch.Markup))
	}
	return nil
}

func checkBlocks(cat *manifest.Catalog, caps manifest.Caps, blocks []halyard.Block) []string {
	var out []string
	for i := range blocks {
		b := &blocks[i]
		out = append(out, checkItem(cat, caps, manifest.KindBlock, "block "+b.ID, b.Type, b.Props)...)
	}
	return out
}

func checkMarkup(cat *manifest.Catalog, caps manifest.Caps, markup []halyard.Markup) []string {
	var out []string
	for i := range markup {
		m := &markup[i]
		out = append(out, checkItem(cat, caps, manifest.KindMarkup, "markup "+m.ID, m.Kind, m.Props)...)
	}
	return out
}

func checkItem(cat *manifest.Catalog, caps manifest.Caps, k manifest.Kind, where, name string, props halyard.Props) []string {
	kind, t, ok := cat.Lookup(name)
	switch {
	case !ok || kind != k:
		return []string{fmt.Sprintf("%s: %s %q is not in the catalog", where, k, name)}
	case !caps.Has(name):
		return []string{fmt.Sprintf("%s: %s %q is not in the caps", where, k, name)}
	}
	var out []string
	for key := range props {
		if _, declared := t.Props[key]; !declared {
			out = append(out, fmt.Sprintf("%s: prop %q is not declared by %s", where, key, name))
		}
	}
	slices.Sort(out)
	r, _ := cat.Decode(k, name, map[string]any(props))
	for _, p := range r.Problems {
		out = append(out, fmt.Sprintf("%s: prop %s: %s", where, p.Path, p.Code))
	}
	return out
}
