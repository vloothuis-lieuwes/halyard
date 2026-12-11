package server

import (
	"fmt"
	"slices"
	"strings"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

// CheckPage checks a page against the catalog and the caps
// (spec/manifest.md 4.4). It returns one line per problem, for logs only:
// a type outside the caps and the baseline, a type not in the catalog, an
// undeclared prop, and any decoding problem. Decorations are checked the
// same way, and also fail when they do not apply to their item. Actions
// are checked by kind (halyard.KindProblems), and actions of a vocabulary
// kind like any type. A form whose actions a client does not offer, and a
// query form whose input name is already a query key in its `to`, are
// reported too (spec 6.5, 6.5.1), as are
// bad region entries and region props (10.2.1), many on an action that is not a
// bulk action (6.8), a relation input with a bad source (6.5.2), facts a
// client drops, cuts or reports (2.2, 19) and a menu that breaks the path
// rules (10.6).
func CheckPage(cat *manifest.Catalog, caps manifest.Caps, p *halyard.Page) []string {
	var out []string
	if err := page.Validate(p); err != nil {
		out = append(out, err.Error())
	}
	if p.Lens != "" {
		out = append(out, checkItem(cat, caps, manifest.KindLens, "page", p.Lens, p.Props)...)
	} else if len(p.Props) > 0 {
		out = append(out, "page: props without a lens")
	}
	out = append(out, checkBlocks(cat, caps, p.Blocks)...)
	out = append(out, checkMarkup(cat, caps, p.Markup)...)
	out = append(out, checkDecor(cat, caps, manifest.KindPage, "page", "", p.Decor)...)
	for i := range p.Links {
		l := &p.Links[i]
		out = append(out, checkItem(cat, caps, manifest.KindLink, "link "+l.ID, l.Kind, l.Props)...)
	}
	if p.Menu != "" && !halyard.ValidPath(p.Menu) {
		out = append(out, "page: menu breaks the path rules")
	}
	out = append(out, halyard.RegionProblems(p.Regions)...)
	for i := range p.Regions {
		rg := &p.Regions[i]
		out = append(out, checkItem(cat, caps, manifest.KindRegion, "region "+rg.ID, rg.Type, rg.Props)...)
	}
	for i := range p.Actions {
		a := &p.Actions[i]
		out = append(out, action.KindProblems(a)...)
		if halyard.IsVocabularyKind(a.Kind) {
			out = append(out, checkItem(cat, caps, manifest.KindAction, "action "+a.ID, a.Kind, a.Props)...)
		}
		out = append(out, checkMany(a)...)
	}
	out = append(out, checkInputs(p.Blocks)...)
	out = append(out, checkForms(p)...)
	out = append(out, checkFacts(p)...)
	return out
}

// checkFacts reports facts a client drops, cuts or reports, and facts over
// the server budget (spec 17, 19). The budget is the server's: it counts
// every entry as sent, where a client counts the facts it keeps.
func checkFacts(p *halyard.Page) []string {
	_, probs := page.Facts(p)
	out := make([]string, 0, len(probs)+1)
	for _, pr := range probs {
		if pr.Code != page.CodeBudget {
			out = append(out, "facts: "+pr.Path+": "+pr.Code)
		}
	}
	if halyard.CheckFactsBudget(p.Facts) != nil {
		out = append(out, "facts: /facts: "+page.CodeBudget)
	}
	return out
}

// CheckShell checks a shell after the caps fallback against the catalog
// and the caps (spec/manifest.md 4.4): a menu that breaks the path rules
// (10.6), bad region entries and region props (10.2.1). It returns one
// line per problem, for logs only.
func CheckShell(cat *manifest.Catalog, caps manifest.Caps, s *halyard.Shell) []string {
	var out []string
	if s.Menu != "" && !halyard.ValidPath(s.Menu) {
		out = append(out, "shell: menu breaks the path rules")
	}
	out = append(out, halyard.RegionProblems(s.Regions)...)
	for i := range s.Regions {
		rg := &s.Regions[i]
		out = append(out, checkItem(cat, caps, manifest.KindRegion, "region "+rg.ID, rg.Type, rg.Props)...)
	}
	return out
}

// CheckMenu checks a page served as a menu page (spec 10.6): more than 3
// main entries. It returns one line per problem, for logs only.
func CheckMenu(p *halyard.Page) []string {
	r, err := action.NewResolver(p)
	if err != nil {
		return nil
	}
	return r.MenuProblems()
}

// checkMany reports a bulk flag on an action that cannot be a bulk action
// (spec 6.8).
func checkMany(a *halyard.Action) []string {
	if a.Many && !action.IsBulk(a) {
		return []string{"action " + a.ID + ": many on an action that is not a block-level submit"}
	}
	return nil
}

// checkInputs reports a relation input whose source a client ignores
// (spec 6.5.2).
func checkInputs(blocks []halyard.Block) []string {
	var out []string
	for i := range blocks {
		b := &blocks[i]
		if b.Type != baseline.TypeInputV1 {
			continue
		}
		in, _, _ := baseline.DecodeInputV1(b.Props)
		if in.Input == action.InputFile && (in.Value != "" || in.Readonly) {
			out = append(out, "block "+b.ID+": a file input with a value or readonly")
		}
		if in.Input != action.InputRelation {
			continue
		}
		at := "block " + b.ID + ": "
		if _, ok := action.RelationPath(in.Source, ""); !ok {
			out = append(out, at+"a relation input with a source a client ignores")
		}
		for _, kv := range action.ParseQuery(in.Source) {
			if kv[0] == "q" {
				out = append(out, at+"a relation input with a source with the query key q")
			}
		}
	}
	return out
}

// checkForms reports form actions a client does not offer and forms
// whose actions it does not offer (spec 6.5): a form action at a scope
// level other than page or markup, or whose form is not form markup; a
// submit scoped to form markup without form; a form with actions and no
// label, a form that holds or lies in another form, an input without a
// name or a name used twice. For a query form it also reports `#` in to
// and an input name that is already a query key in to (spec 6.5.1).
func checkForms(p *halyard.Page) []string {
	r, err := action.NewResolver(p)
	if err != nil {
		return nil
	}
	var out []string
	for j := range p.Actions {
		a := &p.Actions[j]
		aat := "action " + a.ID + ": "
		form := action.FormOf(a)
		if form == "" {
			if a.Kind == halyard.KindSubmit && a.Scope.Level == halyard.LevelMarkup && a.Scope.Target != nil &&
				a.Scope.Target.ID != "" && action.IsForm(markupByID(p, a.Scope.Target.ID)) {
				out = append(out, aat+"a submit on form "+a.Scope.Target.ID+" without form sends no values")
			}
			continue
		}
		if a.Scope.Level != halyard.LevelPage && a.Scope.Level != halyard.LevelMarkup {
			out = append(out, aat+"a form action at scope level "+a.Scope.Level)
		}
		if !action.IsForm(markupByID(p, form)) {
			out = append(out, aat+"form "+form+" is not form markup")
		}
	}
	for i := range p.Markup {
		m := &p.Markup[i]
		if !action.IsForm(m) {
			continue
		}
		at := "markup " + m.ID + ": "
		acts := 0
		for j := range p.Actions {
			if action.FormOf(&p.Actions[j]) == m.ID {
				acts++
			}
		}
		if acts == 0 {
			continue
		}
		if m.Label == "" {
			out = append(out, at+"a form with actions has no label")
			continue
		}
		for q := m.Parent; q != ""; {
			pm := markupByID(p, q)
			if pm == nil {
				break
			}
			if action.IsForm(pm) {
				out = append(out, at+"a form inside form "+pm.ID)
				break
			}
			q = pm.Parent
		}
		for k := range p.Markup {
			if c := &p.Markup[k]; action.IsForm(c) && c.ID != m.ID && inside(p, c, m.ID) {
				out = append(out, at+"a form holds form "+c.ID)
			}
		}
		seen := map[string]bool{}
		var names []string
		for _, b := range r.FormInputs(m.ID) {
			in, _, ok := baseline.DecodeInputV1(b.Props)
			switch {
			case !ok:
				continue
			case in.Name == "":
				out = append(out, at+"input "+b.ID+" has no name")
			case seen[in.Name]:
				out = append(out, fmt.Sprintf("%sinput name %q is used twice", at, in.Name))
			}
			seen[in.Name] = true
			names = append(names, in.Name)
		}
		for j := range p.Actions {
			a := &p.Actions[j]
			if !action.IsQueryForm(a) || a.Form != m.ID {
				continue
			}
			aat := "action " + a.ID + ": "
			if strings.Contains(a.To, "#") {
				out = append(out, aat+"a query form with # in to")
			}
			for _, kv := range action.ParseQuery(a.To) {
				if slices.Contains(names, kv[0]) {
					out = append(out, fmt.Sprintf("%sinput %q is already a query key in to", aat, kv[0]))
				}
			}
		}
	}
	return out
}

// inside reports whether markup c lies below markup id in the tree.
func inside(p *halyard.Page, c *halyard.Markup, id string) bool {
	for q, n := c.Parent, 0; q != "" && n <= len(p.Markup); n++ {
		if q == id {
			return true
		}
		pm := markupByID(p, q)
		if pm == nil {
			return false
		}
		q = pm.Parent
	}
	return false
}

func markupByID(p *halyard.Page, id string) *halyard.Markup {
	for i := range p.Markup {
		if p.Markup[i].ID == id {
			return &p.Markup[i]
		}
	}
	return nil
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
			if k == manifest.KindPage {
				out = append(out, fmt.Sprintf("%s: decoration %q does not apply to a page", at, d.Name))
			} else {
				out = append(out, fmt.Sprintf("%s: decoration %q does not apply to %s %q", at, d.Name, k, typ))
			}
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
