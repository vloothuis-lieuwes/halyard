package fit

import (
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// TrimDecor removes from p, its blocks and its markup every decoration that
// is outside caps, is not a decoration of cat, or does not apply to its item.
// A server calls it after it has chosen the types of a page (spec 20.2).
func TrimDecor(p *halyard.Page, cat *manifest.Catalog, caps manifest.Caps) {
	keep := func(k manifest.Kind, typ string, ds []halyard.Decoration) []halyard.Decoration {
		var out []halyard.Decoration
		for _, d := range ds {
			if caps.Has(d.Name) && cat.DecorationApplies(d.Name, k, typ) {
				out = append(out, d)
			}
		}
		return out
	}
	p.Decor = keep(manifest.KindPage, "", p.Decor)
	for i := range p.Blocks {
		p.Blocks[i].Decor = keep(manifest.KindBlock, p.Blocks[i].Type, p.Blocks[i].Decor)
	}
	for i := range p.Markup {
		p.Markup[i].Decor = keep(manifest.KindMarkup, p.Markup[i].Kind, p.Markup[i].Decor)
	}
}
