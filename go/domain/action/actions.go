package action

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

// Resolver answers which actions apply where on one page. Build it once per
// page with NewResolver.
type Resolver struct {
	p      *halyard.Page
	root   *page.Node
	parent map[string]string
	blocks map[string]*halyard.Block
	markup map[string]*halyard.Markup
	nodes  map[string]*page.Node
	// markOf maps the id of each kept mark to its block, and mark to the
	// mark (spec 3.1).
	markOf map[string]*halyard.Block
	mark   map[string]halyard.Mark
	kinds  Kinds
}

// NewResolver resolves the page's tree. It fails on an invalid page.
func NewResolver(p *halyard.Page) (*Resolver, error) {
	if err := page.Validate(p); err != nil {
		return nil, err
	}
	root, _ := page.Tree(p)
	r := &Resolver{p: p, root: root, parent: map[string]string{}, blocks: map[string]*halyard.Block{}, markup: map[string]*halyard.Markup{}, nodes: map[string]*page.Node{}}
	var walk func(n *page.Node, parent string)
	walk = func(n *page.Node, parent string) {
		for _, c := range n.Children {
			if c.Block != nil {
				r.parent[c.Block.ID] = parent
				r.blocks[c.Block.ID] = c.Block
				continue
			}
			r.parent[c.Markup.ID] = parent
			r.markup[c.Markup.ID] = c.Markup
			r.nodes[c.Markup.ID] = c
			walk(c, c.Markup.ID)
		}
	}
	walk(root, "")
	r.markOf, r.mark = map[string]*halyard.Block{}, map[string]halyard.Mark{}
	for i := range p.Blocks {
		for _, m := range halyard.Marks(&p.Blocks[i]) {
			r.markOf[m.ID], r.mark[m.ID] = &p.Blocks[i], m
		}
	}
	return r, nil
}

// WithKinds sets the vocabulary action kinds the client runs and returns r.
// Without it, the resolver offers no action of a vocabulary kind.
func (r *Resolver) WithKinds(k Kinds) *Resolver {
	r.kinds = k
	return r
}

// Root returns the resolved tree.
func (r *Resolver) Root() *page.Node { return r.root }

func (r *Resolver) matchMarkup(t *halyard.Target, m *halyard.Markup) bool {
	if m.Layout() {
		return false
	}
	if t == nil {
		return true
	}
	if t.Selector == nil {
		return t.ID == m.ID
	}
	for k, v := range t.Selector {
		switch k {
		case "kind":
			if m.Kind != v {
				return false
			}
		case "parent":
			if r.parent[m.ID] != v {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (r *Resolver) matchBlock(t *halyard.Target, b *halyard.Block) bool {
	if t == nil {
		return true
	}
	if t.Selector == nil {
		return t.ID == b.ID
	}
	for k, v := range t.Selector {
		switch k {
		case "type":
			if b.Type != v {
				return false
			}
		case "class":
			if b.Class != v {
				return false
			}
		case "parent":
			if r.parent[b.ID] != v {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (r *Resolver) class(b *halyard.Block) (halyard.Class, bool) {
	if b.Class == "" {
		return halyard.Class{}, false
	}
	c, ok := r.p.Classes[b.Class]
	return c, ok
}

// usable reports whether the client runs a's kind and every path of the
// kind fills (spec 6.1, 6.6). Members of other kinds are ignored. A form
// action is usable only at scope level page or markup and when its form
// offers form actions; its subject is the form. A query form also needs no
// file input and no `#` in the filled `to` (spec 6.5, 6.5.1).
func (r *Resolver) usable(a *halyard.Action, subject, target string) bool {
	if !r.kinds.runs(a) {
		return false
	}
	form := IsFormAction(a)
	var inputs []FormInput
	if form {
		if a.Scope.Level != halyard.LevelPage && a.Scope.Level != halyard.LevelMarkup {
			return false
		}
		subject = a.Form
		var ok bool
		if inputs, ok = r.Form(subject); !ok {
			return false
		}
	}
	if (a.Kind == halyard.KindOpen || a.Kind == halyard.KindDismiss) && a.To != "" {
		s, ok := r.Fill(a, subject, target)
		if !ok || form && a.Kind == halyard.KindOpen && (hasFile(inputs) || strings.Contains(s, "#")) {
			return false
		}
	}
	if a.Kind == halyard.KindDismiss && a.Until != "" {
		if _, ok := r.FillUntil(a, subject, target); !ok {
			return false
		}
	}
	return true
}

// PageActions returns the page-level actions.
func (r *Resolver) PageActions() []*halyard.Action {
	var out []*halyard.Action
	for i := range r.p.Actions {
		a := &r.p.Actions[i]
		if a.Scope.Level == halyard.LevelPage && r.usable(a, r.p.Subject, "") {
			out = append(out, a)
		}
	}
	return out
}

// MarkupActions returns the actions on markup id.
func (r *Resolver) MarkupActions(id string) []*halyard.Action {
	m, ok := r.markup[id]
	if !ok {
		return nil
	}
	var out []*halyard.Action
	for i := range r.p.Actions {
		a := &r.p.Actions[i]
		if a.Scope.Level == halyard.LevelMarkup && r.matchMarkup(a.Scope.Target, m) && r.usable(a, id, "") {
			out = append(out, a)
		}
	}
	return out
}

// BlockActions returns the block-level actions on block id, including the
// non-gesture twins of gesture actions (spec 6.4).
func (r *Resolver) BlockActions(id string) []*halyard.Action {
	b, ok := r.blocks[id]
	if !ok {
		return nil
	}
	cls, hasCls := r.class(b)
	var out []*halyard.Action
	for i := range r.p.Actions {
		a := &r.p.Actions[i]
		switch a.Scope.Level {
		case halyard.LevelBlock:
			if !r.matchBlock(a.Scope.Target, b) {
				continue
			}
			if a.Kind == halyard.KindSubmit && (!hasCls || !slices.Contains(cls.Actions, a.ID)) {
				continue
			}
			if r.usable(a, id, "") {
				out = append(out, a)
			}
		case halyard.LevelGesture:
			if IsFormAction(a) {
				// A form action is offered only at page or markup level (spec 6.5).
				continue
			}
			switch a.Scope.Gesture {
			case halyard.GestureDrop:
				if len(r.dropTargets(a, b)) > 0 {
					out = append(out, a)
				}
			case halyard.GestureDrag, halyard.GestureQuote:
				if r.matchBlock(a.Scope.Target, b) && hasCls && slices.Contains(cls.Actions, a.ID) && r.kinds.runs(a) {
					out = append(out, a)
				}
			}
		}
	}
	return out
}

// MarkActions returns the actions on mark id: actions of level mark whose
// target matches the mark's block. A submit applies only when the mark's
// own class lists it (spec 3.1, 6.2, 6.3). A mark the client ignores has
// none.
func (r *Resolver) MarkActions(id string) []*halyard.Action {
	b, ok := r.markOf[id]
	if !ok {
		return nil
	}
	cls, hasCls := r.p.Classes[r.mark[id].Class]
	hasCls = hasCls && r.mark[id].Class != ""
	var out []*halyard.Action
	for i := range r.p.Actions {
		a := &r.p.Actions[i]
		if a.Scope.Level != halyard.LevelMark || !r.matchBlock(a.Scope.Target, b) {
			continue
		}
		if a.Kind == halyard.KindSubmit && (!hasCls || !slices.Contains(cls.Actions, a.ID)) {
			continue
		}
		if r.usable(a, id, "") {
			out = append(out, a)
		}
	}
	return out
}

// FieldActions returns the actions on field of block id.
func (r *Resolver) FieldActions(id, field string) []*halyard.Action {
	b, ok := r.blocks[id]
	if !ok {
		return nil
	}
	cls, hasCls := r.class(b)
	var out []*halyard.Action
	for i := range r.p.Actions {
		a := &r.p.Actions[i]
		if a.Scope.Level != halyard.LevelField || a.Scope.Field != field || !r.matchBlock(a.Scope.Target, b) {
			continue
		}
		if !hasCls || !slices.Contains(cls.Edit, field) {
			continue
		}
		if r.usable(a, id, "") {
			out = append(out, a)
		}
	}
	return out
}

func (r *Resolver) dropTargets(a *halyard.Action, b *halyard.Block) []string {
	cls, ok := r.class(b)
	if !ok || IsFormAction(a) {
		return nil
	}
	var out []string
	for i := range r.p.Markup {
		m := r.markup[r.p.Markup[i].ID]
		if m == nil || !r.matchMarkup(a.Scope.Target, m) {
			continue
		}
		if !slices.Contains(cls.Drop, "*") && !slices.Contains(cls.Drop, m.ID) {
			continue
		}
		if !r.usable(a, b.ID, m.ID) {
			continue
		}
		out = append(out, m.ID)
	}
	return out
}

// DropTargets returns the markup ids block id may be dropped on with drop
// action actionID, in markup order.
func (r *Resolver) DropTargets(actionID, id string) []string {
	b, ok := r.blocks[id]
	if !ok {
		return nil
	}
	for i := range r.p.Actions {
		a := &r.p.Actions[i]
		if a.ID == actionID && a.Scope.Level == halyard.LevelGesture && a.Scope.Gesture == halyard.GestureDrop {
			return r.dropTargets(a, b)
		}
	}
	return nil
}

// DropAction returns the first drop action that lets block id land on
// markup target, or nil.
func (r *Resolver) DropAction(id, target string) *halyard.Action {
	b, ok := r.blocks[id]
	if !ok {
		return nil
	}
	for i := range r.p.Actions {
		a := &r.p.Actions[i]
		if a.Scope.Level == halyard.LevelGesture && a.Scope.Gesture == halyard.GestureDrop && slices.Contains(r.dropTargets(a, b), target) {
			return a
		}
	}
	return nil
}

// Placeholder matches one {name} placeholder in an action's to or until
// (spec 6.6). Callers must not change it.
var Placeholder = regexp.MustCompile(`\{([^{}]*)\}`)

// Fill resolves the placeholders of a.To for subject and target (spec 6.6).
// ok is false when a placeholder has no value.
func (r *Resolver) Fill(a *halyard.Action, subject, target string) (string, bool) {
	return r.fill(a.To, subject, target)
}

// FillUntil resolves the placeholders of a.Until as Fill does for a.To
// (spec 6.6, 10.1).
func (r *Resolver) FillUntil(a *halyard.Action, subject, target string) (string, bool) {
	return r.fill(a.Until, subject, target)
}

func (r *Resolver) fill(tmpl, subject, target string) (string, bool) {
	return r.fillMax(tmpl, subject, target, 0)
}

// fillMax is fill that gives up once the values alone pass max bytes, so
// one long value is not copied again and again. 0 means no limit.
func (r *Resolver) fillMax(tmpl, subject, target string, max int) (string, bool) {
	ok, used := true, 0
	out := Placeholder.ReplaceAllStringFunc(tmpl, func(m string) string {
		name := m[1 : len(m)-1]
		var v string
		switch {
		case name == "id":
			v = subject
		case name == "subject":
			v = r.p.Subject
		case name == "target":
			v = target
		case len(name) > 6 && name[:6] == "props.":
			v = r.subjectProp(subject, name[6:])
		}
		if used += len(v); max > 0 && used > max {
			ok = false
			return ""
		}
		if v == "" || v == "." || v == ".." {
			ok = false
		}
		return Escape(v)
	})
	return out, ok
}

// Escape percent-encodes every byte except the unreserved characters.
func Escape(s string) string {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~' {
			sb.WriteByte(c)
			continue
		}
		fmt.Fprintf(&sb, "%%%02X", c)
	}
	return sb.String()
}

func (r *Resolver) subjectProp(id, prop string) string {
	var props halyard.Props
	if b, ok := r.blocks[id]; ok {
		props = b.Props
	} else if m, ok := r.markup[id]; ok {
		props = m.Props
	}
	s, _ := props[prop].(string)
	return s
}

// Preconditions returns the subject's version tokens for the fields an
// action of kind submit touches: of the subject block, or of the form for
// a form action (spec 6.5, 7).
func (r *Resolver) Preconditions(a *halyard.Action, subject string) map[string]string {
	return r.PreconditionsFor(a, subject, nil)
}

// PreconditionsFor is Preconditions limited to fields, when fields is not
// nil: the inputs a change of an autosave action sends (spec 6.5.4).
func (r *Resolver) PreconditionsFor(a *halyard.Action, subject string, fields []string) map[string]string {
	var v map[string]string
	if form := FormOf(a); form != "" {
		m, ok := r.markup[form]
		if !ok {
			return nil
		}
		v = m.V
	} else if b, ok := r.blocks[subject]; ok {
		v = b.V
	} else {
		return nil
	}
	if a.Kind != halyard.KindSubmit || len(a.Touches) == 0 {
		return nil
	}
	out := map[string]string{}
	for _, f := range a.Touches {
		if fields != nil && !slices.Contains(fields, f) {
			continue
		}
		if t, ok := v[f]; ok {
			out[f] = t
		}
	}
	return out
}
