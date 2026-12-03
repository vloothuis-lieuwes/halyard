package halyard

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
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

// ApplyFrame returns the page after frame f (spec 9). It returns ErrReload
// for a reload frame and for a patch the page cannot take.
func ApplyFrame(p *Page, f *Frame) (*Page, error) {
	switch {
	case f.Gone != nil:
		return nil, ErrGone
	case f.Page != nil:
		return Clone(f.Page), nil
	case f.Reload || f.Patch == nil || f.Base != p.Position:
		return nil, ErrReload
	}
	out := Clone(p)
	for _, nb := range f.Patch.Blocks {
		i := slices.IndexFunc(out.Blocks, func(b Block) bool { return b.ID == nb.ID })
		if i < 0 {
			return nil, ErrReload
		}
		out.Blocks[i] = nb
	}
	for _, nm := range f.Patch.Markup {
		i := slices.IndexFunc(out.Markup, func(m Markup) bool { return m.ID == nm.ID })
		if i < 0 || !sameStructure(out.Markup[i], nm) {
			return nil, ErrReload
		}
		out.Markup[i] = nm
	}
	if len(f.Patch.Classes) > 0 && out.Classes == nil {
		out.Classes = map[string]Class{}
	}
	maps.Copy(out.Classes, f.Patch.Classes)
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

// OptimisticSet sets field of block id to value (spec 6.7).
func OptimisticSet(p *Page, id, field, value string) (*Page, error) {
	out := Clone(p)
	i := slices.IndexFunc(out.Blocks, func(b Block) bool { return b.ID == id })
	if i < 0 {
		return nil, fmt.Errorf("halyard: set %s: no block", id)
	}
	fields, _ := out.Blocks[i].Props["fields"].([]any)
	for _, f := range fields {
		if m, ok := f.(map[string]any); ok && m["field"] == field {
			m["value"] = value
			return out, nil
		}
	}
	return nil, fmt.Errorf("halyard: set %s: no field %s", id, field)
}

// Outline renders the page's canonical outline (spec 13).
func Outline(p *Page) (string, error) {
	root, err := Tree(p)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	var walk func(n *Node, depth int)
	walk = func(n *Node, depth int) {
		ind := strings.Repeat("  ", depth)
		for _, c := range n.Children {
			if c.Markup != nil {
				sb.WriteString(ind + "# " + orID(c.Markup.Props.Title(), c.Markup.ID) + "\n")
				walk(c, depth+1)
				continue
			}
			b := c.Block
			sb.WriteString(ind + "- " + orID(b.Props.Title(), b.ID) + "\n")
			for _, f := range b.Props.Fields() {
				if f.Value != "" {
					sb.WriteString(ind + "  " + f.Label + ": " + f.Value + "\n")
				}
			}
			if t := b.Props.Text(); t != "" {
				sb.WriteString(ind + "  > " + t + "\n")
			}
		}
	}
	walk(root, 0)
	titles := map[string]string{}
	for _, b := range p.Blocks {
		titles[b.ID] = orID(b.Props.Title(), b.ID)
	}
	for _, l := range p.Links {
		from, ok1 := titles[l.From]
		to, ok2 := titles[l.To]
		if ok1 && ok2 {
			sb.WriteString("link " + l.Kind + ": " + from + " -> " + to + "\n")
		}
	}
	for _, w := range p.Warnings {
		sb.WriteString("warning " + w.Code + ": " + w.Detail + "\n")
	}
	return sb.String(), nil
}

func orID(title, id string) string {
	if title != "" {
		return title
	}
	return id
}

// ErrGone means the page is no longer available; see Frame.Gone.
var ErrGone = errors.New("halyard: page gone")

// Optimistic returns the page with the optimistic change of submit s (spec
// 6.7). ok is false when the action has no known optimistic kind or the
// change does not apply to the page.
func Optimistic(p *Page, s *Submit) (out *Page, ok bool) {
	i := slices.IndexFunc(p.Actions, func(a Action) bool { return a.ID == s.Action })
	if i < 0 {
		return nil, false
	}
	a := p.Actions[i]
	switch a.Optimistic {
	case "move":
		np, err := OptimisticMove(p, s.Subject, s.Target)
		return np, err == nil
	case "set":
		return optimisticSetValues(p, &a, s)
	}
	return nil, false
}

func optimisticSetValues(p *Page, a *Action, s *Submit) (*Page, bool) {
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
	fields, _ := out.Blocks[i].Props["fields"].([]any)
	for _, f := range fields {
		m, ok := f.(map[string]any)
		if !ok {
			continue
		}
		key, _ := m["field"].(string)
		if v, ok := values[key]; ok && key != "" {
			m["value"] = valueText(v)
		}
	}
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
func Display(confirmed *Page, pending []Submit) *Page {
	cur := confirmed
	for i := range pending {
		if np, ok := Optimistic(cur, &pending[i]); ok {
			cur = np
		}
	}
	return Clone(cur)
}
