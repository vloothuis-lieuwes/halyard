package halyard

import "github.com/vloothuis-lieuwes/halyard/go/manifest"

// Decorated is a decoration a client draws: its canonical name and its
// decoded props, with defaults.
type Decorated struct {
	Name  string         `json:"name"`
	Props map[string]any `json:"props"`
}

// DecorFor returns the decorations a client draws on an item of kind k
// (block or markup) and type typ, outermost first (spec 20.3). It drops a
// decoration outside caps, one that is not a decoration of cat or does not
// apply to the item, and one whose props fail to decode. Nothing takes the
// place of a dropped decoration.
func DecorFor(cat *manifest.Catalog, caps manifest.Caps, k manifest.Kind, typ string, decor []Decoration) []Decorated {
	var out []Decorated
	for _, d := range decor {
		if !caps.Has(d.Name) || !cat.DecorationApplies(d.Name, k, typ) {
			continue
		}
		r, _ := cat.Decode(manifest.KindDecoration, d.Name, map[string]any(d.Props))
		if r.OK {
			out = append(out, Decorated{Name: manifest.Canonical(d.Name), Props: r.Value})
		}
	}
	return out
}

// TrimDecor removes from the blocks and markup of p every decoration that is
// outside caps, is not a decoration of cat, or does not apply to its item.
// A server calls it after it has chosen the types of a page (spec 20.2).
func TrimDecor(p *Page, cat *manifest.Catalog, caps manifest.Caps) {
	keep := func(k manifest.Kind, typ string, ds []Decoration) []Decoration {
		var out []Decoration
		for _, d := range ds {
			if caps.Has(d.Name) && cat.DecorationApplies(d.Name, k, typ) {
				out = append(out, d)
			}
		}
		return out
	}
	for i := range p.Blocks {
		p.Blocks[i].Decor = keep(manifest.KindBlock, p.Blocks[i].Type, p.Blocks[i].Decor)
	}
	for i := range p.Markup {
		p.Markup[i].Decor = keep(manifest.KindMarkup, p.Markup[i].Kind, p.Markup[i].Decor)
	}
}
