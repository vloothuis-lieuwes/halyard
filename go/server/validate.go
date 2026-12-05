package server

import (
	"fmt"
	"slices"
	"strings"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/manifest"
)

// CheckPage checks a page against the catalog and the caps
// (spec/manifest.md 4.4). It returns one line per problem, for logs only:
// a type outside the caps and the baseline, a type not in the catalog, an
// undeclared prop, and any decoding problem. Decorations are checked the
// same way, and also fail when they do not apply to their item. Actions
// are checked by kind (halyard.KindProblems), and actions of a vocabulary
// kind like any type. A query form on a gesture, or one whose input name is
// already a query key in its `to`, is reported too (spec 6.5.1), as are
// bad region entries and region props (10.2.1), many on an action that is not a
// bulk action (6.8) and a relation input with a bad source (6.5.2).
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
	out = append(out, halyard.RegionProblems(p.Regions)...)
	for i := range p.Regions {
		rg := &p.Regions[i]
		out = append(out, checkItem(cat, caps, manifest.KindRegion, "region "+rg.ID, rg.Type, rg.Props)...)
	}
	for i := range p.Actions {
		a := &p.Actions[i]
		out = append(out, halyard.KindProblems(a)...)
		if halyard.IsVocabularyKind(a.Kind) {
			out = append(out, checkItem(cat, caps, manifest.KindAction, "action "+a.ID, a.Kind, a.Props)...)
		}
		out = append(out, checkQueryForm(a)...)
		out = append(out, checkInputs(a)...)
	}
	return out
}

// checkInputs reports a bulk flag on an action that cannot be a bulk
// action (spec 6.8) and a relation input whose source a client ignores
// (spec 6.5.2).
func checkInputs(a *halyard.Action) []string {
	at := "action " + a.ID + ": "
	var out []string
	if a.Many && !halyard.IsBulk(a) {
		out = append(out, at+"many on an action that is not a block-level submit")
	}
	for _, in := range a.Form {
		if in.Type != halyard.InputRelation {
			continue
		}
		if _, ok := halyard.RelationPath(in.Source, ""); !ok {
			out = append(out, fmt.Sprintf("%sinput %q has a source a client ignores", at, in.Name))
		}
		for _, kv := range halyard.ParseQuery(in.Source) {
			if kv[0] == "q" {
				out = append(out, fmt.Sprintf("%sinput %q has a source with the query key q", at, in.Name))
			}
		}
	}
	return out
}

func checkQueryForm(a *halyard.Action) []string {
	if !halyard.IsQueryForm(a) {
		return nil
	}
	at := "action " + a.ID + ": "
	if a.Scope.Level == halyard.LevelGesture {
		return []string{at + "a query form on a gesture"}
	}
	var out []string
	if strings.Contains(a.To, "#") {
		out = append(out, at+"a query form with # in to")
	}
	seen := map[string]bool{}
	for _, in := range a.Form {
		switch {
		case in.Name == "":
			out = append(out, at+"an input without a name")
		case seen[in.Name]:
			out = append(out, fmt.Sprintf("%sinput %q is used twice", at, in.Name))
		}
		seen[in.Name] = true
		if _, ok := halyard.QueryValues(in.Type, in.Value); !ok {
			out = append(out, fmt.Sprintf("%sinput %q has a value of the wrong shape for %q", at, in.Name, in.Type))
		}
	}
	for _, kv := range halyard.ParseQuery(a.To) {
		for _, in := range a.Form {
			if in.Name == kv[0] {
				out = append(out, fmt.Sprintf("%sinput %q is already a query key in to", at, in.Name))
			}
		}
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
	case f.Edit != nil:
		blocks, markup := slices.Clone(f.Edit.Blocks), slices.Clone(f.Edit.Markup)
		for _, op := range f.Edit.Ops {
			if op.Block != nil {
				blocks = append(blocks, *op.Block)
			}
			if op.Markup != nil {
				markup = append(markup, *op.Markup)
			}
		}
		return slices.Concat(checkBlocks(cat, caps, blocks), checkMarkup(cat, caps, markup))
	}
	return nil
}

func checkBlocks(cat *manifest.Catalog, caps manifest.Caps, blocks []halyard.Block) []string {
	var out []string
	for i := range blocks {
		b := &blocks[i]
		out = append(out, checkItem(cat, caps, manifest.KindBlock, "block "+b.ID, b.Type, b.Props)...)
		out = append(out, checkDecor(cat, caps, manifest.KindBlock, "block "+b.ID, b.Type, b.Decor)...)
	}
	return out
}

func checkMarkup(cat *manifest.Catalog, caps manifest.Caps, markup []halyard.Markup) []string {
	var out []string
	for i := range markup {
		m := &markup[i]
		out = append(out, checkItem(cat, caps, manifest.KindMarkup, "markup "+m.ID, m.Kind, m.Props)...)
		out = append(out, checkDecor(cat, caps, manifest.KindMarkup, "markup "+m.ID, m.Kind, m.Decor)...)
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
	return checkProps(cat, k, where, name, t, props)
}

func checkDecor(cat *manifest.Catalog, caps manifest.Caps, k manifest.Kind, where, typ string, decor []halyard.Decoration) []string {
	var out []string
	for i, d := range decor {
		at := fmt.Sprintf("%s: decor %d", where, i)
		out = append(out, checkItem(cat, caps, manifest.KindDecoration, at, d.Name, d.Props)...)
		if kind, _, ok := cat.Lookup(d.Name); ok && kind == manifest.KindDecoration && !cat.DecorationApplies(d.Name, k, typ) {
			out = append(out, fmt.Sprintf("%s: decoration %q does not apply to %s %q", at, d.Name, k, typ))
		}
	}
	return out
}

func checkProps(cat *manifest.Catalog, k manifest.Kind, where, name string, t *manifest.Type, props halyard.Props) []string {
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
