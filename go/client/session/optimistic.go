package session

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

// OptimisticMove moves block id to the end of markup target (spec 6.7).
func OptimisticMove(p *halyard.Page, id, target string) (*halyard.Page, error) {
	out := page.Clone(p)
	root, err := page.Tree(out)
	if err != nil {
		return nil, err
	}
	node, parent := root.Find(id)
	dest, _ := root.Find(target)
	if node == nil || node.Block == nil || dest == nil || dest.Markup == nil {
		return nil, fmt.Errorf("halyard: move %s to %s: not found", id, target)
	}
	parent.Children = slices.DeleteFunc(parent.Children, func(n *page.Node) bool { return n == node })
	dest.Children = append(dest.Children, node)
	out.Blocks, out.Markup = page.Flatten(root)
	return page.Clone(out), nil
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
func OptimisticSet(p *halyard.Page, types PropTypes, id, field, value string) (*halyard.Page, error) {
	out := page.Clone(p)
	i := slices.IndexFunc(out.Blocks, func(b halyard.Block) bool { return b.ID == id })
	if i < 0 {
		return nil, fmt.Errorf("halyard: set %s: no block", id)
	}
	lists, ok := fieldLists(orBaseline(types), &out.Blocks[i])
	if !ok || setFields(lists, map[string]any{field: value}) == 0 {
		return nil, fmt.Errorf("halyard: set %s: no field %s", id, field)
	}
	return out, nil
}

func fieldLists(types PropTypes, b *halyard.Block) ([][]any, bool) {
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

// Optimistic returns the page with the optimistic change of submit s (spec
// 6.7). ok is false when the action is not of kind submit or has no known
// optimistic kind, the subject
// block's type is unknown to types, or the change does not apply to the page.
// A nil types knows the baseline only. A bulk drop with optimistic move
// moves each subject in order; any other bulk submit has no optimistic
// change (spec 6.8). A quote action and a mark action have none (spec
// 6.7).
func Optimistic(p *halyard.Page, s *halyard.Submit, types PropTypes) (out *halyard.Page, ok bool) {
	i := slices.IndexFunc(p.Actions, func(a halyard.Action) bool { return a.ID == s.Action && a.Kind == halyard.KindSubmit })
	if i < 0 {
		return nil, false
	}
	a := p.Actions[i]
	if action.IsQuote(&a) || a.Scope.Level == halyard.LevelMark {
		return nil, false
	}
	if len(s.Subjects) > 0 {
		if !action.IsBulkDrop(&a) || a.Optimistic != "move" {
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

func optimisticSetValues(p *halyard.Page, a *halyard.Action, s *halyard.Submit, types PropTypes) (*halyard.Page, bool) {
	values := s.Values
	if a.Scope.Level == halyard.LevelField {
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
	out := page.Clone(p)
	i := slices.IndexFunc(out.Blocks, func(b halyard.Block) bool { return b.ID == s.Subject })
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

// Display returns the page shown to the user: the confirmed page with each
// pending submit's optimistic change applied in order (spec 7.3). Changes
// that do not apply are skipped.
func Display(confirmed *halyard.Page, pending []halyard.Submit, types PropTypes) *halyard.Page {
	cur := confirmed
	for i := range pending {
		if np, ok := Optimistic(cur, &pending[i], types); ok {
			cur = np
		}
	}
	return page.Clone(cur)
}

// valueText returns the text a client shows for a prop value: a string as
// it is, anything else as JSON.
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
