package halyard

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
)

// EditCap is the caps name of a client that applies edit frames (spec 9.1).
const EditCap = "edit@1"

// Edit ops (spec 9.1).
const (
	OpInsert = "insert"
	OpRemove = "remove"
	OpMove   = "move"
)

// Edit holds structural changes (spec 9.1): ops on the tree, then in-place
// replacements as in [Patch].
type Edit struct {
	Ops     []Op             `json:"ops,omitempty"`
	Blocks  []Block          `json:"blocks,omitempty"`
	Markup  []Markup         `json:"markup,omitempty"`
	Classes map[string]Class `json:"classes,omitempty"`

	// invalid is set when the edit did not decode; applying it reloads.
	invalid bool
}

// UnmarshalJSON decodes leniently: an edit that does not decode is kept as
// an invalid edit, so the frame reloads instead of failing to decode.
func (e *Edit) UnmarshalJSON(b []byte) error {
	type plain Edit
	var v plain
	if err := json.Unmarshal(b, &v); err != nil {
		*e = Edit{invalid: true}
		return nil
	}
	*e = Edit(v)
	return nil
}

// Op is one tree operation of an edit. Into and After are empty for the
// root and for the first place.
type Op struct {
	Op     string  `json:"op"`
	ID     string  `json:"id,omitempty"`
	Block  *Block  `json:"block,omitempty"`
	Markup *Markup `json:"markup,omitempty"`
	Into   string  `json:"into,omitempty"`
	After  string  `json:"after,omitempty"`
}

var errOp = errors.New("halyard: edit op does not apply")

// maxOps bounds the work of one edit: each op costs up to one walk of the
// tree, so an edit with more ops than the page has nodes, plus a small
// allowance for inserts on a small page, reloads instead (spec 9.1).
func maxOps(p *Page) int {
	return len(p.Blocks) + len(p.Markup) + 64
}

func applyEdit(p *Page, f *Frame) (*Page, error) {
	e := f.Edit
	if e.invalid || f.Base == "" || f.Base != p.Position || len(e.Ops) > maxOps(p) {
		return nil, ErrReload
	}
	out := Clone(p)
	root, err := Tree(out)
	if err != nil {
		return nil, ErrReload
	}
	for i := range e.Ops {
		if applyOp(root, &e.Ops[i]) != nil {
			return nil, ErrReload
		}
	}
	out.Blocks, out.Markup = Flatten(root)
	if err := replace(out, e.Blocks, e.Markup, e.Classes); err != nil {
		return nil, err
	}
	out.Position = f.Position
	return Clone(out), nil
}

func nodeID(n *Node) string {
	switch {
	case n.Block != nil:
		return n.Block.ID
	case n.Markup != nil:
		return n.Markup.ID
	}
	return ""
}

// applyOp applies one op to the tree (spec 9.1).
func applyOp(root *Node, op *Op) error {
	var node *Node
	switch op.Op {
	case OpInsert:
		switch {
		case op.Block != nil && op.Markup == nil:
			b := *op.Block
			node = &Node{Block: &b}
		case op.Markup != nil && op.Block == nil:
			m := *op.Markup
			m.Parent, m.Start, m.End, m.At = "", "", "", ""
			node = &Node{Markup: &m}
		default:
			return errOp
		}
		if n, _ := root.Find(nodeID(node)); n != nil {
			return errOp
		}
	case OpRemove, OpMove:
		n, parent := root.Find(op.ID)
		if n == nil {
			return errOp
		}
		parent.Children = slices.DeleteFunc(parent.Children, func(c *Node) bool { return c == n })
		if op.Op == OpRemove {
			return nil
		}
		node = n
	default:
		return errOp
	}
	into := root
	if op.Into != "" {
		n, _ := root.Find(op.Into)
		if n == nil || n.Markup == nil {
			return errOp
		}
		into = n
	}
	at := 0
	if op.After != "" {
		i := slices.IndexFunc(into.Children, func(c *Node) bool { return nodeID(c) == op.After })
		if i < 0 {
			return errOp
		}
		at = i + 1
	}
	into.Children = slices.Insert(into.Children, at, node)
	return nil
}

// replace applies in-place replacements as a patch does (spec 9).
func replace(out *Page, blocks []Block, markup []Markup, classes map[string]Class) error {
	for _, nb := range blocks {
		i := slices.IndexFunc(out.Blocks, func(b Block) bool { return b.ID == nb.ID })
		if i < 0 {
			return ErrReload
		}
		out.Blocks[i] = nb
	}
	for _, nm := range markup {
		i := slices.IndexFunc(out.Markup, func(m Markup) bool { return m.ID == nm.ID })
		if i < 0 || !sameStructure(out.Markup[i], nm) {
			return ErrReload
		}
		out.Markup[i] = nm
	}
	if len(classes) > 0 && out.Classes == nil {
		out.Classes = map[string]Class{}
	}
	maps.Copy(out.Classes, classes)
	return nil
}

// DiffEdit returns the frame that turns old into new for a client whose caps
// hold [EditCap] (spec 9, 9.1): a patch when the structure is unchanged, an
// edit when one is verified to give new, else the whole page.
func DiffEdit(old, new *Page) *Frame {
	f := Diff(old, new)
	if f.Page == nil || !onlyPatchable(old, new) {
		return f
	}
	if e := findEdit(old, new); e != nil && len(e.Ops) <= maxOps(old) {
		return &Frame{Position: new.Position, Base: old.Position, Edit: e}
	}
	return f
}

func findEdit(old, new *Page) *Edit {
	work, err := Tree(Clone(old))
	if err != nil {
		return nil
	}
	target, err := Tree(new)
	if err != nil {
		return nil
	}
	isBlock := map[string]bool{}
	for _, b := range new.Blocks {
		isBlock[b.ID] = true
	}
	for _, m := range new.Markup {
		isBlock[m.ID] = false
	}
	for _, b := range old.Blocks {
		if blk, ok := isBlock[b.ID]; ok && !blk {
			return nil
		}
	}
	for _, m := range old.Markup {
		if blk, ok := isBlock[m.ID]; ok && blk {
			return nil
		}
	}
	keep := func(n *Node) bool { _, ok := isBlock[nodeID(n)]; return ok }

	e := &Edit{}
	emit := func(op Op) bool {
		e.Ops = append(e.Ops, op)
		return applyOp(work, &op) == nil
	}
	// Early removes: nodes not kept whose subtree holds nothing kept.
	var early []string
	var walkOld func(n *Node)
	walkOld = func(n *Node) {
		for _, c := range n.Children {
			if !keep(c) && !holdsAny(c, keep) {
				early = append(early, nodeID(c))
				continue
			}
			walkOld(c)
		}
	}
	walkOld(work)
	for _, id := range early {
		if !emit(Op{Op: OpRemove, ID: id}) {
			return nil
		}
	}
	// Placement in new tree order.
	placed := map[string]bool{}
	var place func(n *Node, into string) bool
	place = func(n *Node, into string) bool {
		after := ""
		for _, c := range n.Children {
			id := nodeID(c)
			w, wp := work.Find(id)
			switch {
			case w == nil:
				op := Op{Op: OpInsert, Into: into, After: after}
				if c.Block != nil {
					b := *c.Block
					op.Block = &b
				} else {
					m := *c.Markup
					m.Parent, m.Start, m.End, m.At = "", "", "", ""
					op.Markup = &m
				}
				if !emit(op) {
					return false
				}
			case nodeID(wp) != into || placedBefore(wp, w, placed) != after:
				if !emit(Op{Op: OpMove, ID: id, Into: into, After: after}) {
					return false
				}
			}
			placed[id] = true
			if c.Markup != nil && !place(c, id) {
				return false
			}
			after = id
		}
		return true
	}
	if !place(target, "") {
		return nil
	}
	// Late removes: whatever is left that the new page does not hold.
	var late []string
	var walkWork func(n *Node)
	walkWork = func(n *Node) {
		for _, c := range n.Children {
			if !keep(c) {
				late = append(late, nodeID(c))
				continue
			}
			walkWork(c)
		}
	}
	walkWork(work)
	for _, id := range late {
		if !emit(Op{Op: OpRemove, ID: id}) {
			return nil
		}
	}
	// Replacements.
	blocks, markup := Flatten(work)
	byBlock := map[string]*Block{}
	for i := range blocks {
		byBlock[blocks[i].ID] = &blocks[i]
	}
	for _, b := range new.Blocks {
		if !canonEqual(byBlock[b.ID], b) {
			e.Blocks = append(e.Blocks, b)
		}
	}
	byMarkup := map[string]*Markup{}
	for i := range markup {
		byMarkup[markup[i].ID] = &markup[i]
	}
	for _, m := range new.Markup {
		if !canonEqual(byMarkup[m.ID], m) {
			e.Markup = append(e.Markup, m)
		}
	}
	for k, c := range new.Classes {
		if oc, ok := old.Classes[k]; !ok || !jsonEqual(oc, c) {
			if e.Classes == nil {
				e.Classes = map[string]Class{}
			}
			e.Classes[k] = c
		}
	}
	// Verify (spec 9.1).
	got, err := ApplyFrame(old, &Frame{Position: new.Position, Base: old.Position, Edit: e})
	if err != nil || !canonEqual(got.Blocks, new.Blocks) || !canonEqual(got.Markup, new.Markup) ||
		!canonEqual(got.Classes, new.Classes) {
		return nil
	}
	return e
}

func holdsAny(n *Node, keep func(*Node) bool) bool {
	for _, c := range n.Children {
		if keep(c) || holdsAny(c, keep) {
			return true
		}
	}
	return false
}

// placedBefore returns the id of the nearest sibling before n in parent that
// is placed, or "".
func placedBefore(parent, n *Node, placed map[string]bool) string {
	i := slices.Index(parent.Children, n)
	for j := i - 1; j >= 0; j-- {
		if id := nodeID(parent.Children[j]); placed[id] {
			return id
		}
	}
	return ""
}

// canonEqual compares JSON values with an absent member equal to an empty
// list or map (spec 9).
func canonEqual(a, b any) bool {
	return canonJSON(a) == canonJSON(b)
}

func canonJSON(v any) string {
	raw, _ := json.Marshal(v)
	var x any
	_ = json.Unmarshal(raw, &x)
	out, _ := json.Marshal(dropEmpty(x))
	return string(out)
}

func dropEmpty(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			if e = dropEmpty(e); e != nil {
				out[k] = e
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case []any:
		if len(x) == 0 {
			return nil
		}
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = dropEmpty(e)
		}
		return out
	}
	return v
}
