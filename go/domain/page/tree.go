package page

import (
	"fmt"
	"sort"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// Validation error codes (spec section 12).
const (
	ErrDuplicateID   = "duplicate_id"
	ErrUnknownBlock  = "unknown_block"
	ErrUnknownParent = "unknown_parent"
	ErrParentCycle   = "parent_cycle"
	ErrHalfRange     = "half_range"
	ErrReversedRange = "reversed_range"
	ErrOutsideParent = "outside_parent"
	ErrOverlap       = "overlap"
	ErrAtOnRange     = "at_on_range"
)

// InvalidPage reports why a page's tree cannot be built.
type InvalidPage struct {
	Code string
	ID   string
}

func (e *InvalidPage) Error() string { return fmt.Sprintf("invalid page: %s (%s)", e.Code, e.ID) }

// Node is one node of the resolved tree. Exactly one of Markup and Block is
// set, except for the root, which has neither.
type Node struct {
	Markup   *halyard.Markup
	Block    *halyard.Block
	Children []*Node
}

type span struct{ lo, hi int }

type resolver struct {
	p        *halyard.Page
	blockAt  map[string]int
	markup   map[string]*halyard.Markup
	ranges   map[string]span
	children map[string][]*halyard.Markup // by parent id, in markup order
}

// Tree resolves the page's blocks and markup into one tree (spec 4.3).
func Tree(p *halyard.Page) (*Node, error) {
	r := &resolver{p: p, blockAt: map[string]int{}, markup: map[string]*halyard.Markup{}, ranges: map[string]span{},
		children: map[string][]*halyard.Markup{}}
	if err := r.index(); err != nil {
		return nil, err
	}
	if err := r.checkParents(); err != nil {
		return nil, err
	}
	return r.build("", span{0, len(p.Blocks) - 1})
}

// Validate reports the first reason the page is invalid, or nil.
func Validate(p *halyard.Page) error {
	_, err := Tree(p)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, a := range p.Actions {
		if seen[a.ID] {
			return &InvalidPage{ErrDuplicateID, a.ID}
		}
		seen[a.ID] = true
	}
	return nil
}

func (r *resolver) index() error {
	for i := range r.p.Blocks {
		id := r.p.Blocks[i].ID
		if _, dup := r.blockAt[id]; dup {
			return &InvalidPage{ErrDuplicateID, id}
		}
		r.blockAt[id] = i
	}
	marks := map[string]bool{}
	for i := range r.p.Blocks {
		for _, id := range markIDs(&r.p.Blocks[i]) {
			if _, blk := r.blockAt[id]; blk || marks[id] {
				return &InvalidPage{ErrDuplicateID, id}
			}
			marks[id] = true
		}
	}
	for i := range r.p.Markup {
		m := &r.p.Markup[i]
		if _, dup := r.blockAt[m.ID]; dup {
			return &InvalidPage{ErrDuplicateID, m.ID}
		}
		if _, dup := r.markup[m.ID]; dup || marks[m.ID] {
			return &InvalidPage{ErrDuplicateID, m.ID}
		}
		r.markup[m.ID] = m
		r.children[m.Parent] = append(r.children[m.Parent], m)
	}
	for i := range r.p.Markup {
		m := &r.p.Markup[i]
		if (m.Start == "") != (m.End == "") {
			return &InvalidPage{ErrHalfRange, m.ID}
		}
		if m.Empty() {
			if m.At != "" {
				if _, ok := r.blockAt[m.At]; !ok {
					return &InvalidPage{ErrUnknownBlock, m.ID}
				}
			}
			continue
		}
		if m.At != "" {
			return &InvalidPage{ErrAtOnRange, m.ID}
		}
		lo, ok1 := r.blockAt[m.Start]
		hi, ok2 := r.blockAt[m.End]
		if !ok1 || !ok2 {
			return &InvalidPage{ErrUnknownBlock, m.ID}
		}
		if hi < lo {
			return &InvalidPage{ErrReversedRange, m.ID}
		}
		r.ranges[m.ID] = span{lo, hi}
	}
	return nil
}

func (r *resolver) checkParents() error {
	for i := range r.p.Markup {
		m := &r.p.Markup[i]
		seen := map[string]bool{m.ID: true}
		for cur := m.Parent; cur != ""; {
			pm, ok := r.markup[cur]
			if !ok {
				return &InvalidPage{ErrUnknownParent, m.ID}
			}
			if seen[cur] {
				return &InvalidPage{ErrParentCycle, m.ID}
			}
			seen[cur] = true
			cur = pm.Parent
		}
	}
	return nil
}

type item struct {
	node  *Node
	first int
}

// build assembles the children of markup id (root for "") whose range is
// rng; an empty parent has rng.lo > rng.hi.
func (r *resolver) build(id string, rng span) (*Node, error) {
	node := &Node{}
	if id != "" {
		node.Markup = r.markup[id]
	}
	var ranged, empty []*halyard.Markup
	for _, m := range r.children[id] {
		if m.Empty() {
			if m.At != "" {
				at := r.blockAt[m.At]
				if at < rng.lo || at > rng.hi {
					return nil, &InvalidPage{ErrOutsideParent, m.ID}
				}
			}
			empty = append(empty, m)
			continue
		}
		s := r.ranges[m.ID]
		if s.lo < rng.lo || s.hi > rng.hi {
			return nil, &InvalidPage{ErrOutsideParent, m.ID}
		}
		ranged = append(ranged, m)
	}
	sort.SliceStable(ranged, func(i, j int) bool { return r.ranges[ranged[i].ID].lo < r.ranges[ranged[j].ID].lo })
	for i := 1; i < len(ranged); i++ {
		if r.ranges[ranged[i].ID].lo <= r.ranges[ranged[i-1].ID].hi {
			return nil, &InvalidPage{ErrOverlap, ranged[i].ID}
		}
	}
	var items []item
	k := 0
	for b := rng.lo; b <= rng.hi; {
		if k < len(ranged) && r.ranges[ranged[k].ID].lo == b {
			s := r.ranges[ranged[k].ID]
			child, err := r.build(ranged[k].ID, s)
			if err != nil {
				return nil, err
			}
			items = append(items, item{child, s.lo})
			b = s.hi + 1
			k++
			continue
		}
		items = append(items, item{&Node{Block: &r.p.Blocks[b]}, b})
		b++
	}
	before := map[int][]*halyard.Markup{}
	var tail []*halyard.Markup
	for _, m := range empty {
		if m.At == "" {
			tail = append(tail, m)
			continue
		}
		// Items are in block order and cover rng, so the item holding at is
		// the last one that starts at or before it.
		at := r.blockAt[m.At]
		idx := sort.Search(len(items), func(i int) bool { return items[i].first > at }) - 1
		if idx < 0 {
			idx = len(items) - 1
		}
		before[idx] = append(before[idx], m)
	}
	for i, it := range items {
		for _, m := range before[i] {
			child, err := r.build(m.ID, span{0, -1})
			if err != nil {
				return nil, err
			}
			node.Children = append(node.Children, child)
		}
		node.Children = append(node.Children, it.node)
	}
	for _, m := range tail {
		child, err := r.build(m.ID, span{0, -1})
		if err != nil {
			return nil, err
		}
		node.Children = append(node.Children, child)
	}
	return node, nil
}

// Flatten turns a tree back into blocks and markup (spec 4.4). Markup
// parents are taken from the tree.
func Flatten(root *Node) ([]halyard.Block, []halyard.Markup) {
	var blocks []halyard.Block
	var markup []halyard.Markup
	var walk func(n *Node, parent string)
	walk = func(n *Node, parent string) {
		for i, c := range n.Children {
			if c.Block != nil {
				blocks = append(blocks, *c.Block)
				continue
			}
			m := *c.Markup
			m.Parent = parent
			m.Start, m.End, m.At = "", "", ""
			idx := len(markup)
			markup = append(markup, m)
			before := len(blocks)
			walk(c, m.ID)
			if len(blocks) > before {
				markup[idx].Start = blocks[before].ID
				markup[idx].End = blocks[len(blocks)-1].ID
			} else {
				markup[idx].At = firstBlock(n.Children[i+1:])
			}
		}
	}
	walk(root, "")
	return blocks, markup
}

func firstBlock(nodes []*Node) string {
	for _, n := range nodes {
		if n.Block != nil {
			return n.Block.ID
		}
		if id := firstBlock(n.Children); id != "" {
			return id
		}
	}
	return ""
}

// Find returns the node holding id and its parent, or nil.
func (n *Node) Find(id string) (node, parent *Node) {
	for _, c := range n.Children {
		if (c.Block != nil && c.Block.ID == id) || (c.Markup != nil && c.Markup.ID == id) {
			return c, n
		}
		if f, p := c.Find(id); f != nil {
			return f, p
		}
	}
	return nil, nil
}
