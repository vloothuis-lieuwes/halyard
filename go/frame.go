package halyard

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// ErrReload means the client must fetch the page again.
var ErrReload = errors.New("halyard: reload required")

// Clone returns a deep copy of p.
func Clone(p *Page) *Page {
	b, err := json.Marshal(p)
	if err != nil {
		panic(fmt.Sprintf("halyard: clone: %v", err))
	}
	var out Page
	if err := json.Unmarshal(b, &out); err != nil {
		panic(fmt.Sprintf("halyard: clone: %v", err))
	}
	return &out
}

// ApplyFrame returns the page after frame f (spec 9, 9.1). It returns
// ErrReload for a reload frame and for a patch or edit the page cannot take.
func ApplyFrame(p *Page, f *Frame) (*Page, error) {
	switch {
	case f.Gone != nil:
		return nil, ErrGone
	case f.Page != nil:
		return Clone(f.Page), nil
	case f.Edit != nil && !f.Reload:
		return applyEdit(p, f)
	case f.Reload || f.Patch == nil || f.Base != p.Position:
		return nil, ErrReload
	}
	out := Clone(p)
	if err := replace(out, f.Patch.Blocks, f.Patch.Markup, f.Patch.Classes); err != nil {
		return nil, err
	}
	out.Position = f.Position
	return Clone(out), nil
}

func sameStructure(a, b Markup) bool {
	return a.ID == b.ID && a.Parent == b.Parent && a.Start == b.Start && a.End == b.End && a.At == b.At
}

// Diff returns the frame that turns old into new by the diff rule (spec 9):
// a patch when the structure is unchanged, else the whole page.
func Diff(old, new *Page) *Frame {
	if !samePageStructure(old, new) || !onlyPatchable(old, new) {
		return &Frame{Position: new.Position, Page: Clone(new)}
	}
	patch := &Patch{}
	for i := range new.Blocks {
		if !jsonEqual(old.Blocks[i], new.Blocks[i]) {
			patch.Blocks = append(patch.Blocks, new.Blocks[i])
		}
	}
	for i := range new.Markup {
		if !jsonEqual(old.Markup[i], new.Markup[i]) {
			patch.Markup = append(patch.Markup, new.Markup[i])
		}
	}
	for k, c := range new.Classes {
		if oc, ok := old.Classes[k]; !ok || !jsonEqual(oc, c) {
			if patch.Classes == nil {
				patch.Classes = map[string]Class{}
			}
			patch.Classes[k] = c
		}
	}
	return &Frame{Position: new.Position, Base: old.Position, Patch: patch}
}

func samePageStructure(a, b *Page) bool {
	if len(a.Blocks) != len(b.Blocks) || len(a.Markup) != len(b.Markup) {
		return false
	}
	for i := range a.Blocks {
		if a.Blocks[i].ID != b.Blocks[i].ID {
			return false
		}
	}
	for i := range a.Markup {
		if !sameStructure(a.Markup[i], b.Markup[i]) {
			return false
		}
	}
	return true
}

// onlyPatchable reports whether everything outside blocks, markup and
// classes is equal, and no class was removed.
func onlyPatchable(a, b *Page) bool {
	ca, cb := *a, *b
	ca.Blocks, cb.Blocks, ca.Markup, cb.Markup = nil, nil, nil, nil
	ca.Classes, cb.Classes, ca.Position, cb.Position = nil, nil, "", ""
	if !jsonEqual(ca, cb) {
		return false
	}
	for k := range a.Classes {
		if _, ok := b.Classes[k]; !ok {
			return false
		}
	}
	return true
}

func jsonEqual(a, b any) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

// OptimisticMove moves block id to the end of markup target (spec 6.7).
func OptimisticMove(p *Page, id, target string) (*Page, error) {
	out := Clone(p)
	root, err := Tree(out)
	if err != nil {
		return nil, err
	}
	node, parent := root.Find(id)
	dest, _ := root.Find(target)
	if node == nil || node.Block == nil || dest == nil || dest.Markup == nil {
		return nil, fmt.Errorf("halyard: move %s to %s: not found", id, target)
	}
	parent.Children = slices.DeleteFunc(parent.Children, func(n *Node) bool { return n == node })
	dest.Children = append(dest.Children, node)
	out.Blocks, out.Markup = Flatten(root)
	return Clone(out), nil
}

// FieldList is the manifest type of a field list (spec 6.7).
const FieldList = "list<halyard.field>"

// PropTypes returns the manifest types of a block type's props, with struct
// names qualified by vocabulary. ok is false when the client does not know
// the type. [manifest.Catalog.PropTypes] fits.
type PropTypes func(blockType string) (types map[string]string, ok bool)

func orBaseline(types PropTypes) PropTypes {
	if types == nil {
		return manifest.BaselineCatalog().PropTypes
	}
	return types
}

// OptimisticSet sets the value of field in every field list of block id
// (spec 6.7). A nil types knows the baseline only.
func OptimisticSet(p *Page, types PropTypes, id, field, value string) (*Page, error) {
	out := Clone(p)
	i := slices.IndexFunc(out.Blocks, func(b Block) bool { return b.ID == id })
	if i < 0 {
		return nil, fmt.Errorf("halyard: set %s: no block", id)
	}
	lists, ok := fieldLists(orBaseline(types), &out.Blocks[i])
	if !ok || setFields(lists, map[string]any{field: value}) == 0 {
		return nil, fmt.Errorf("halyard: set %s: no field %s", id, field)
	}
	return out, nil
}

func fieldLists(types PropTypes, b *Block) ([][]any, bool) {
	props, ok := types(b.Type)
	if !ok {
		return nil, false
	}
	var out [][]any
	for _, name := range slices.Sorted(maps.Keys(props)) {
		if props[name] != FieldList {
			continue
		}
		if list, isList := b.Props[name].([]any); isList {
			out = append(out, list)
		}
	}
	return out, true
}

func setFields(lists [][]any, values map[string]any) int {
	n := 0
	for _, list := range lists {
		for _, f := range list {
			m, ok := f.(map[string]any)
			key, _ := m["field"].(string)
			if v, has := values[key]; ok && has && key != "" {
				m["value"] = valueText(v)
				// A stale raw value must not show (spec 6.7).
				delete(m, "kind")
				delete(m, "raw")
				delete(m, "currency")
				n++
			}
		}
	}
	return n
}

// Outline renders the page's canonical outline over the baseline (spec 13).
func Outline(p *Page) (string, error) {
	root, err := Tree(p)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	writeNodes(&sb, root, 0)
	writeLinks(&sb, p)
	for _, w := range p.Warnings {
		sb.WriteString("warning " + w.Code + ": " + w.Detail + "\n")
	}
	return sb.String(), nil
}

func writeNodes(sb *strings.Builder, n *Node, depth int) {
	ind := strings.Repeat("  ", depth)
	for _, c := range n.Children {
		if c.Markup == nil {
			writeBlock(sb, c.Block, ind)
			continue
		}
		if c.Markup.Layout() {
			writeNodes(sb, c, depth)
			continue
		}
		if c.Markup.Kind == baseline.TypeSectionV1 || c.Markup.Kind == baseline.TypeFormV1 {
			sb.WriteString(ind + "# " + c.Markup.Name() + "\n")
		} else {
			sb.WriteString(ind + "# ! " + c.Markup.Kind + ": " + c.Markup.Name() + "\n")
		}
		writeNodes(sb, c, depth+1)
	}
}

func writeBlock(sb *strings.Builder, b *Block, ind string) {
	if b.Type == baseline.TypeInputV1 {
		in, _, ok := baseline.DecodeInputV1(b.Props)
		if !ok {
			sb.WriteString(ind + "- ! " + b.Type + ": " + b.Name() + "\n")
			return
		}
		line := ind + "- " + b.Name()
		if vs := InputPairs(in); len(vs) > 0 {
			line += ": " + strings.Join(vs, ", ")
		}
		sb.WriteString(line + "\n")
		return
	}
	var e baseline.EntryV1
	ok := (b.Type == baseline.TypeEntryV1)
	if ok {
		e, _, ok = baseline.DecodeEntryV1(b.Props)
	}
	if !ok {
		sb.WriteString(ind + "- ! " + b.Type + ": " + b.Name() + "\n")
		return
	}
	sb.WriteString(ind + "- " + b.Name() + "\n")
	for _, f := range e.Fields {
		if f.Value != "" {
			sb.WriteString(ind + "  " + f.Label + ": " + f.Value + "\n")
		}
	}
	if e.Text != "" {
		sb.WriteString(ind + "  > " + e.Text + "\n")
	}
}

func writeLinks(sb *strings.Builder, p *Page) {
	names := map[string]string{}
	for i := range p.Blocks {
		names[p.Blocks[i].ID] = p.Blocks[i].Name()
	}
	for i := range p.Links {
		l := &p.Links[i]
		from, ok1 := names[l.From]
		to, ok2 := names[l.To]
		if !ok1 || !ok2 {
			continue
		}
		head := "link " + l.Name()
		if !(l.Kind == baseline.TypeRelatedV1) {
			head = "link ! " + l.Kind
		}
		sb.WriteString(head + ": " + from + " -> " + to + "\n")
	}
}

func orID(label, id string) string {
	if label != "" {
		return label
	}
	return id
}

// ErrGone means the page is no longer available; see Frame.Gone.
var ErrGone = errors.New("halyard: page gone")

// Optimistic returns the page with the optimistic change of submit s (spec
// 6.7). ok is false when the action is not of kind submit or has no known
// optimistic kind, the subject
// block's type is unknown to types, or the change does not apply to the page.
// A nil types knows the baseline only. A bulk drop with optimistic move
// moves each subject in order; any other bulk submit has no optimistic
// change (spec 6.8). A quote action and a mark action have none (spec
// 6.7).
func Optimistic(p *Page, s *Submit, types PropTypes) (out *Page, ok bool) {
	i := slices.IndexFunc(p.Actions, func(a Action) bool { return a.ID == s.Action && a.Kind == KindSubmit })
	if i < 0 {
		return nil, false
	}
	a := p.Actions[i]
	if IsQuote(&a) || a.Scope.Level == LevelMark {
		return nil, false
	}
	if len(s.Subjects) > 0 {
		if !IsBulkDrop(&a) || a.Optimistic != "move" {
			return nil, false
		}
		out = p
		for _, id := range s.Subjects {
			np, err := OptimisticMove(out, id, s.Target)
			if err != nil {
				return nil, false
			}
			out = np
		}
		return out, true
	}
	switch a.Optimistic {
	case "move":
		np, err := OptimisticMove(p, s.Subject, s.Target)
		return np, err == nil
	case "set":
		return optimisticSetValues(p, &a, s, orBaseline(types))
	}
	return nil, false
}

func optimisticSetValues(p *Page, a *Action, s *Submit, types PropTypes) (*Page, bool) {
	values := s.Values
	if a.Scope.Level == LevelField {
		field := s.Field
		if field == "" {
			field = a.Scope.Field
		}
		v, ok := s.Values["value"]
		if !ok {
			return nil, false
		}
		values = map[string]any{field: v}
	}
	out := Clone(p)
	i := slices.IndexFunc(out.Blocks, func(b Block) bool { return b.ID == s.Subject })
	if i < 0 {
		return nil, false
	}
	lists, ok := fieldLists(types, &out.Blocks[i])
	if !ok {
		return nil, false
	}
	setFields(lists, values)
	return out, true
}

func valueText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// Display returns the page shown to the user: the confirmed page with each
// pending submit's optimistic change applied in order (spec 7.3). Changes
// that do not apply are skipped.
func Display(confirmed *Page, pending []Submit, types PropTypes) *Page {
	cur := confirmed
	for i := range pending {
		if np, ok := Optimistic(cur, &pending[i], types); ok {
			cur = np
		}
	}
	return Clone(cur)
}
