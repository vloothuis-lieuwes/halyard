package page

import (
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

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
func DecorFor(cat *manifest.Catalog, caps manifest.Caps, k manifest.Kind, typ string, decor []halyard.Decoration) []Decorated {
	var out []Decorated
	for _, d := range decor {
		if !caps.Has(d.Name) || !cat.DecorationApplies(d.Name, k, typ) {
			continue
		}
		r, _ := cat.Decode(manifest.KindDecoration, d.Name, map[string]any(d.Props))
		if r.OK {
			out = append(out, Decorated{Name: d.Name, Props: r.Value})
		}
	}
	return out
}
