package fit

import (
	"context"
	"errors"
	"fmt"
	"strings"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

// ErrFallback is returned under strict checking when a fallback fails, or
// when it makes a selector or placeholder unmatched (spec/manifest.md 6).
var ErrFallback = errors.New("halyard: fallback failed")

// FallbackItem is the read-only item a code fallback gets.
type FallbackItem struct {
	ID, Type string
	// Label is the effective label (spec/manifest.md 6.2).
	Label string
	// Props are decoded against Type, with defaults. Do not modify them.
	Props map[string]any
}

// FallbackFunc maps an item to the label and raw props of the step's target
// type. It runs in the server with the request's context and must
// authorize any data it reads, as a provider does.
type FallbackFunc func(ctx context.Context, it FallbackItem) (label string, props halyard.Props, err error)

// CodeFallback replaces the expressions of a declared step
// (spec/manifest.md 6.6).
type CodeFallback struct {
	From, To string
	Map      FallbackFunc
}

// FallbackProblem describes a fallback failure for logging. It holds no
// values.
type FallbackProblem struct {
	// ID is the item id, or the action id for a selector or placeholder.
	ID       string
	From, To string
	Reason   string
}

// Reasons of a FallbackProblem.
const (
	ReasonNoRoute     = "no_route"
	ReasonSource      = "source_does_not_decode"
	ReasonResult      = "result_does_not_decode"
	ReasonLabel       = "label_not_string"
	ReasonCode        = "code_failed"
	ReasonBudget      = "budget"
	ReasonSelector    = "selector_unmatched"
	ReasonPlaceholder = "placeholder_unmatched"
)

// Fallback rewrites the items of pages whose types are outside the caps
// (spec/manifest.md 6). The zero value is not usable; set Catalog.
type Fallback struct {
	Catalog *manifest.Catalog
	Code    []CodeFallback
	// Report receives each problem. Nil: problems are not reported.
	Report func(FallbackProblem)
	// Strict turns every problem into ErrFallback.
	Strict bool
}

// Check reports a code fallback whose step the catalog does not declare.
func (f *Fallback) Check() error {
	for _, c := range f.Code {
		k, _, ok := f.Catalog.Lookup(c.From)
		if c.Map == nil || !ok || !manifest.IsTypeName(c.From) || !manifest.IsTypeName(c.To) || !f.Catalog.Declares(k, c.From, c.To) {
			return fmt.Errorf("halyard: code fallback %s -> %s is not a declared step", c.From, c.To)
		}
	}
	return nil
}

var lastResort = map[manifest.Kind]string{
	manifest.KindBlock:  baseline.TypeEntryV1,
	manifest.KindMarkup: baseline.TypeSectionV1,
	manifest.KindLink:   baseline.TypeRelatedV1,
}

func (f *Fallback) code(s manifest.Step) FallbackFunc {
	for _, c := range f.Code {
		if c.From == s.From && c.To == s.To {
			return c.Map
		}
	}
	return nil
}

func (f *Fallback) problem(p FallbackProblem) error {
	if f.Report != nil {
		f.Report(p)
	}
	if f.Strict {
		return ErrFallback
	}
	return nil
}

// defaultLabel is the label an item of kind k and type typ has when its
// label is absent: for a link the name part of its kind, else none. An id
// is never a label (core 3, 4, 5).
func defaultLabel(k manifest.Kind, typ string) string {
	if k == manifest.KindLink {
		if name := manifest.NamePart(typ); name != "" {
			return name
		}
		return typ
	}
	return ""
}

type fbItem struct {
	kind             manifest.Kind
	id, typ, label   string
	props            halyard.Props
	newTyp, newLabel string
	newProps         halyard.Props
	rewritten        bool
	// removed: a region entry with no route (spec/manifest.md 6.4).
	removed bool
}

// rewrite applies the fallback to one item (spec/manifest.md 6.3, 6.4).
func (f *Fallback) rewrite(ctx context.Context, caps manifest.Caps, memo map[string][][]manifest.Step, it *fbItem) error {
	if caps.Has(it.typ) {
		return nil
	}
	it.rewritten = true
	effective := it.label
	if effective == "" {
		effective = defaultLabel(it.kind, it.typ)
	}
	cands, cached := memo[it.typ]
	if !cached {
		cands = f.Catalog.Candidates(it.typ, caps)
		memo[it.typ] = cands
	}
	budget := manifest.MaxApplications
	reason, from, to := ReasonNoRoute, it.typ, ""
candidates:
	for _, route := range cands {
		label, props := effective, map[string]any(it.props)
		for _, s := range route {
			if budget == 0 {
				reason, from, to = ReasonBudget, s.From, s.To
				break candidates
			}
			budget--
			var why string
			label, props, why = f.step(ctx, it, s, label, props)
			if why != "" {
				reason, from, to = why, s.From, s.To
				continue candidates
			}
		}
		it.set(route[len(route)-1].To, label, halyard.Props(props))
		return nil
	}
	if it.kind == manifest.KindRegion {
		it.removed = true
		if reason == ReasonNoRoute {
			return nil
		}
	} else {
		it.set(lastResort[it.kind], effective, nil)
	}
	return f.problem(FallbackProblem{ID: it.id, From: from, To: to, Reason: reason})
}

// set records the item's new type, label and props. An absent label stays
// absent when the new type's default label equals the new label.
func (it *fbItem) set(typ, label string, props halyard.Props) {
	it.newTyp, it.newProps, it.newLabel = typ, props, label
	if it.label == "" && label == defaultLabel(it.kind, typ) {
		it.newLabel = ""
	}
}

// step applies one step. It returns the new label and props, or a reason
// when the step fails.
func (f *Fallback) step(ctx context.Context, it *fbItem, s manifest.Step, label string, props map[string]any) (string, map[string]any, string) {
	src, _ := f.Catalog.Decode(it.kind, s.From, props)
	if !src.OK {
		return "", nil, ReasonSource
	}
	var raw map[string]any
	if fn := f.code(s); fn != nil {
		l, p, err := callCode(ctx, fn, FallbackItem{ID: it.id, Type: s.From, Label: label, Props: src.Value})
		if err != nil {
			return "", nil, ReasonCode
		}
		label, raw = l, p
	} else {
		l, p, ok := manifest.EvalStep(s, map[string]any{"label": label, "props": src.Value})
		if !ok {
			return "", nil, ReasonLabel
		}
		label, raw = l, p
	}
	r, _ := f.Catalog.Decode(it.kind, s.To, raw)
	if !r.OK {
		return "", nil, ReasonResult
	}
	return label, r.Value, ""
}

func callCode(ctx context.Context, fn FallbackFunc, it FallbackItem) (label string, props map[string]any, err error) {
	defer func() {
		if recover() != nil {
			err = ErrFallback
		}
	}()
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	l, p, err := fn(ctx, it)
	if err == nil {
		err = ctx.Err()
	}
	return l, map[string]any(p), err
}

// Page returns p with every block, markup entry and link outside caps
// rewritten, selectors and placeholders adjusted (spec/manifest.md 6). It
// returns p itself when no item is outside caps.
func (f *Fallback) Page(ctx context.Context, caps manifest.Caps, p *halyard.Page) (*halyard.Page, error) {
	if p == nil {
		return nil, nil
	}
	var blocks, markup, links, regions []*fbItem
	rewrote := false
	for i := range p.Blocks {
		b := &p.Blocks[i]
		blocks = append(blocks, &fbItem{kind: manifest.KindBlock, id: b.ID, typ: b.Type, label: b.Label, props: b.Props})
	}
	for i := range p.Markup {
		m := &p.Markup[i]
		markup = append(markup, &fbItem{kind: manifest.KindMarkup, id: m.ID, typ: m.Kind, label: m.Label, props: m.Props})
	}
	for i := range p.Links {
		l := &p.Links[i]
		links = append(links, &fbItem{kind: manifest.KindLink, id: l.ID, typ: l.Kind, label: l.Label, props: l.Props})
	}
	for i := range p.Regions {
		r := &p.Regions[i]
		regions = append(regions, &fbItem{kind: manifest.KindRegion, id: r.ID, typ: r.Type, props: r.Props})
	}
	memo := map[string][][]manifest.Step{}
	for _, it := range concatItems(blocks, markup, links, regions) {
		if err := f.rewrite(ctx, caps, memo, it); err != nil {
			return nil, err
		}
		rewrote = rewrote || it.rewritten
	}
	if !rewrote {
		return p, nil
	}
	out := page.Clone(p)
	for i, it := range blocks {
		if it.rewritten {
			b := &out.Blocks[i]
			b.Type, b.Label, b.Props = it.newTyp, it.newLabel, it.newProps
			b.Decor = f.trimDecor(manifest.KindBlock, it.newTyp, b.Decor)
		}
	}
	for i, it := range markup {
		if it.rewritten {
			m := &out.Markup[i]
			m.Kind, m.Label, m.Props = it.newTyp, it.newLabel, it.newProps
			m.Decor = f.trimDecor(manifest.KindMarkup, it.newTyp, m.Decor)
		}
	}
	for i, it := range links {
		if it.rewritten {
			l := &out.Links[i]
			l.Kind, l.Label, l.Props = it.newTyp, it.newLabel, it.newProps
		}
	}
	if regions != nil {
		out.Regions = applyRegions(out.Regions, regions)
	}
	out.Actions = cloneActions(out.Actions)
	for i := range out.Actions {
		a := &out.Actions[i]
		if t := a.Scope.Target; t != nil && t.Selector != nil {
			typeKept := matchKept(blocks, t.Selector, "type")
			kindKept := matchKept(markup, t.Selector, "kind")
			if !typeKept || !kindKept {
				t.Selector["unmatched"] = "fallback"
				if err := f.problem(FallbackProblem{ID: a.ID, Reason: ReasonSelector}); err != nil {
					return nil, err
				}
			}
		}
	}
	changed := changedProps(blocks, markup, out.Actions)
	for i := range out.Actions {
		a := &out.Actions[i]
		to, hitTo := unmatchPlaceholders(a.To, changed)
		until, hitUntil := unmatchPlaceholders(a.Until, changed)
		if hitTo || hitUntil {
			a.To, a.Until = to, until
			if err := f.problem(FallbackProblem{ID: a.ID, Reason: ReasonPlaceholder}); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// applyRegions writes the rewritten region entries and drops the removed
// ones. A list that becomes empty stays empty.
func applyRegions(rs []halyard.Region, items []*fbItem) []halyard.Region {
	out := []halyard.Region{}
	for i, it := range items {
		if it.removed {
			continue
		}
		r := rs[i]
		if it.rewritten {
			r.Type, r.Props = it.newTyp, it.newProps
		}
		out = append(out, r)
	}
	return out
}

// Shell returns s with its region entries rewritten or removed
// (spec/manifest.md 6.7). It returns s itself when no entry is outside
// caps.
func (f *Fallback) Shell(ctx context.Context, caps manifest.Caps, s *halyard.Shell) (*halyard.Shell, error) {
	if s == nil {
		return nil, nil
	}
	var items []*fbItem
	rewrote := false
	memo := map[string][][]manifest.Step{}
	for i := range s.Regions {
		r := &s.Regions[i]
		it := &fbItem{kind: manifest.KindRegion, id: r.ID, typ: r.Type, props: r.Props}
		if err := f.rewrite(ctx, caps, memo, it); err != nil {
			return nil, err
		}
		rewrote = rewrote || it.rewritten
		items = append(items, it)
	}
	if !rewrote {
		return s, nil
	}
	c := *s
	c.Regions = applyRegions(s.Regions, items)
	return &c, nil
}

func concatItems(lists ...[]*fbItem) []*fbItem {
	var out []*fbItem
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}

func cloneActions(as []halyard.Action) []halyard.Action {
	if as == nil {
		return nil
	}
	out := make([]halyard.Action, len(as))
	copy(out, as)
	for i := range out {
		if t := out[i].Scope.Target; t != nil {
			c := *t
			if t.Selector != nil {
				c.Selector = make(map[string]string, len(t.Selector))
				for k, v := range t.Selector {
					c.Selector[k] = v
				}
			}
			out[i].Scope.Target = &c
		}
	}
	return out
}

// matchKept rewrites sel[member] and reports whether it still matches the
// same items (spec/manifest.md 6.5).
func matchKept(items []*fbItem, sel map[string]string, member string) bool {
	x, has := sel[member]
	if !has {
		return true
	}
	final := func(it *fbItem) string {
		if it.rewritten {
			return it.newTyp
		}
		return it.typ
	}
	before := map[string]bool{}
	types := map[string]bool{}
	for _, it := range items {
		if it.typ == x {
			before[it.id] = true
			types[final(it)] = true
		}
	}
	if len(types) > 1 {
		return false
	}
	value := x
	for t := range types {
		value = t
	}
	if value != x {
		sel[member] = value
	}
	n := 0
	for _, it := range items {
		if final(it) == value {
			if !before[it.id] {
				return false
			}
			n++
		}
	}
	return n == len(before)
}

// placeholderProp reads prop name of props as a {props.<name>} placeholder
// does: a string, or "" for no value.
func placeholderProp(props halyard.Props, name string) string {
	s, _ := props[name].(string)
	return s
}

// changedProps returns the prop names read by {props.<name>} placeholders
// whose value changed on some rewritten block or markup entry.
func changedProps(blocks, markup []*fbItem, actions []halyard.Action) map[string]bool {
	out := map[string]bool{}
	for _, a := range actions {
		for _, tmpl := range []string{a.To, a.Until} {
			for _, m := range action.Placeholder.FindAllStringSubmatch(tmpl, -1) {
				name, ok := strings.CutPrefix(m[1], "props.")
				if !ok || name == "" || out[name] {
					continue
				}
				for _, it := range concatItems(blocks, markup) {
					if it.rewritten && placeholderProp(it.props, name) != placeholderProp(it.newProps, name) {
						out[name] = true
						break
					}
				}
			}
		}
	}
	return out
}

func unmatchPlaceholders(tmpl string, changed map[string]bool) (string, bool) {
	hit := false
	out := action.Placeholder.ReplaceAllStringFunc(tmpl, func(m string) string {
		if name, ok := strings.CutPrefix(m[1:len(m)-1], "props."); ok && changed[name] {
			hit = true
			return "{unmatched}"
		}
		return m
	})
	return out, hit
}

func (f *Fallback) trimDecor(k manifest.Kind, typ string, ds []halyard.Decoration) []halyard.Decoration {
	var out []halyard.Decoration
	for _, d := range ds {
		if f.Catalog.DecorationApplies(d.Name, k, typ) {
			out = append(out, d)
		}
	}
	return out
}

// Frame applies the fallback to a frame of an outcome (spec/manifest.md
// 6.7). A page frame is rewritten. A patch or edit frame that holds an item
// outside caps gives nil: the server then sends the page after the submit.
func (f *Fallback) Frame(ctx context.Context, caps manifest.Caps, fr *halyard.Frame) (*halyard.Frame, error) {
	if fr == nil {
		return nil, nil
	}
	if fr.Page != nil {
		p, err := f.Page(ctx, caps, fr.Page)
		if err != nil || p == fr.Page {
			return fr, err
		}
		c := *fr
		c.Page = p
		return &c, nil
	}
	var blocks []halyard.Block
	var markup []halyard.Markup
	switch {
	case fr.Patch != nil:
		blocks, markup = fr.Patch.Blocks, fr.Patch.Markup
	case fr.Edit != nil:
		blocks, markup = fr.Edit.Blocks, fr.Edit.Markup
		for _, op := range fr.Edit.Ops {
			if op.Block != nil {
				blocks = append(blocks, *op.Block)
			}
			if op.Markup != nil {
				markup = append(markup, *op.Markup)
			}
		}
	}
	for _, b := range blocks {
		if !caps.Has(b.Type) {
			return nil, nil
		}
	}
	for _, m := range markup {
		if !caps.Has(m.Kind) {
			return nil, nil
		}
	}
	return fr, nil
}
