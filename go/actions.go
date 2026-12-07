package halyard

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Resolver answers which actions apply where on one page. Build it once per
// page with NewResolver.
type Resolver struct {
	p      *Page
	root   *Node
	parent map[string]string
	blocks map[string]*Block
	markup map[string]*Markup
	nodes  map[string]*Node
	// markOf maps the id of each kept mark to its block, and mark to the
	// mark (spec 3.1).
	markOf map[string]*Block
	mark   map[string]Mark
	kinds  Kinds
}

// NewResolver resolves the page's tree. It fails on an invalid page.
func NewResolver(p *Page) (*Resolver, error) {
	if err := Validate(p); err != nil {
		return nil, err
	}
	root, _ := Tree(p)
	r := &Resolver{p: p, root: root, parent: map[string]string{}, blocks: map[string]*Block{}, markup: map[string]*Markup{}, nodes: map[string]*Node{}}
	var walk func(n *Node, parent string)
	walk = func(n *Node, parent string) {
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
	r.markOf, r.mark = map[string]*Block{}, map[string]Mark{}
	for i := range p.Blocks {
		for _, m := range Marks(&p.Blocks[i]) {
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
func (r *Resolver) Root() *Node { return r.root }

func (r *Resolver) matchMarkup(t *Target, m *Markup) bool {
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

func (r *Resolver) matchBlock(t *Target, b *Block) bool {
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

func (r *Resolver) class(b *Block) (Class, bool) {
	if b.Class == "" {
		return Class{}, false
	}
	c, ok := r.p.Classes[b.Class]
	return c, ok
}

// usable reports whether the client runs a's kind and every path of the
// kind fills (spec 6.1, 6.6). Members of other kinds are ignored. A form
// action is usable only when its form offers form actions; a query form
// also needs no file input and no `#` in the filled `to` (spec 6.5, 6.5.1).
func (r *Resolver) usable(a *Action, subject, target string) bool {
	if !r.kinds.runs(a) {
		return false
	}
	form := r.formTarget(a, subject)
	var inputs []FormInput
	if form {
		var ok bool
		if inputs, ok = r.Form(subject); !ok {
			return false
		}
	}
	if (a.Kind == KindOpen || a.Kind == KindDismiss) && a.To != "" {
		s, ok := r.Fill(a, subject, target)
		if !ok || form && a.Kind == KindOpen && (hasFile(inputs) || strings.Contains(s, "#")) {
			return false
		}
	}
	if a.Kind == KindDismiss && a.Until != "" {
		if _, ok := r.FillUntil(a, subject, target); !ok {
			return false
		}
	}
	return true
}

// PageActions returns the page-level actions.
func (r *Resolver) PageActions() []*Action {
	var out []*Action
	for i := range r.p.Actions {
		a := &r.p.Actions[i]
		if a.Scope.Level == LevelPage && r.usable(a, r.p.Subject, "") {
			out = append(out, a)
		}
	}
	return out
}

// MarkupActions returns the actions on markup id.
func (r *Resolver) MarkupActions(id string) []*Action {
	m, ok := r.markup[id]
	if !ok {
		return nil
	}
	var out []*Action
	for i := range r.p.Actions {
		a := &r.p.Actions[i]
		if a.Scope.Level == LevelMarkup && r.matchMarkup(a.Scope.Target, m) && r.usable(a, id, "") {
			out = append(out, a)
		}
	}
	return out
}

// BlockActions returns the block-level actions on block id, including the
// non-gesture twins of gesture actions (spec 6.4).
func (r *Resolver) BlockActions(id string) []*Action {
	b, ok := r.blocks[id]
	if !ok {
		return nil
	}
	cls, hasCls := r.class(b)
	var out []*Action
	for i := range r.p.Actions {
		a := &r.p.Actions[i]
		switch a.Scope.Level {
		case LevelBlock:
			if !r.matchBlock(a.Scope.Target, b) {
				continue
			}
			if a.Kind == KindSubmit && (!hasCls || !slices.Contains(cls.Actions, a.ID)) {
				continue
			}
			if r.usable(a, id, "") {
				out = append(out, a)
			}
		case LevelGesture:
			switch a.Scope.Gesture {
			case GestureDrop:
				if len(r.dropTargets(a, b)) > 0 {
					out = append(out, a)
				}
			case GestureDrag, GestureQuote:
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
func (r *Resolver) MarkActions(id string) []*Action {
	b, ok := r.markOf[id]
	if !ok {
		return nil
	}
	cls, hasCls := r.p.Classes[r.mark[id].Class]
	hasCls = hasCls && r.mark[id].Class != ""
	var out []*Action
	for i := range r.p.Actions {
		a := &r.p.Actions[i]
		if a.Scope.Level != LevelMark || !r.matchBlock(a.Scope.Target, b) {
			continue
		}
		if a.Kind == KindSubmit && (!hasCls || !slices.Contains(cls.Actions, a.ID)) {
			continue
		}
		if r.usable(a, id, "") {
			out = append(out, a)
		}
	}
	return out
}

// FieldActions returns the actions on field of block id.
func (r *Resolver) FieldActions(id, field string) []*Action {
	b, ok := r.blocks[id]
	if !ok {
		return nil
	}
	cls, hasCls := r.class(b)
	var out []*Action
	for i := range r.p.Actions {
		a := &r.p.Actions[i]
		if a.Scope.Level != LevelField || a.Scope.Field != field || !r.matchBlock(a.Scope.Target, b) {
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

func (r *Resolver) dropTargets(a *Action, b *Block) []string {
	cls, ok := r.class(b)
	if !ok {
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
		if a.ID == actionID && a.Scope.Level == LevelGesture && a.Scope.Gesture == GestureDrop {
			return r.dropTargets(a, b)
		}
	}
	return nil
}

// DropAction returns the first drop action that lets block id land on
// markup target, or nil.
func (r *Resolver) DropAction(id, target string) *Action {
	b, ok := r.blocks[id]
	if !ok {
		return nil
	}
	for i := range r.p.Actions {
		a := &r.p.Actions[i]
		if a.Scope.Level == LevelGesture && a.Scope.Gesture == GestureDrop && slices.Contains(r.dropTargets(a, b), target) {
			return a
		}
	}
	return nil
}

var placeholder = regexp.MustCompile(`\{([^{}]*)\}`)

// Fill resolves the placeholders of a.To for subject and target (spec 6.6).
// ok is false when a placeholder has no value.
func (r *Resolver) Fill(a *Action, subject, target string) (string, bool) {
	return r.fill(a.To, subject, target)
}

// FillUntil resolves the placeholders of a.Until as Fill does for a.To
// (spec 6.6, 10.1).
func (r *Resolver) FillUntil(a *Action, subject, target string) (string, bool) {
	return r.fill(a.Until, subject, target)
}

func (r *Resolver) fill(tmpl, subject, target string) (string, bool) {
	return r.fillMax(tmpl, subject, target, 0)
}

// fillMax is fill that gives up once the values alone pass max bytes, so
// one long value is not copied again and again. 0 means no limit.
func (r *Resolver) fillMax(tmpl, subject, target string, max int) (string, bool) {
	ok, used := true, 0
	out := placeholder.ReplaceAllStringFunc(tmpl, func(m string) string {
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
	var props Props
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
func (r *Resolver) Preconditions(a *Action, subject string) map[string]string {
	return r.PreconditionsFor(a, subject, nil)
}

// PreconditionsFor is Preconditions limited to fields, when fields is not
// nil: the inputs a change of an autosave action sends (spec 6.5.4).
func (r *Resolver) PreconditionsFor(a *Action, subject string, fields []string) map[string]string {
	var v map[string]string
	if b, ok := r.blocks[subject]; ok {
		v = b.V
	} else if m, ok := r.markup[subject]; ok && r.formTarget(a, subject) {
		v = m.V
	} else {
		return nil
	}
	if a.Kind != KindSubmit || len(a.Touches) == 0 {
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
