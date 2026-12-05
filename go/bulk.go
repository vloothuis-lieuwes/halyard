package halyard

import "slices"

// ManyCap is the caps name of a client that offers bulk actions (spec 6.8).
const ManyCap = "many@1"

// MaxSubjects is the most block ids a bulk submit holds (spec 6.8).
const MaxSubjects = 500

// IsBulk reports whether a is a bulk action: of kind submit with many, and
// block level or a drop gesture (spec 6.8). many on any other action has
// no effect.
func IsBulk(a *Action) bool {
	return a.Many && a.Kind == KindSubmit && (a.Scope.Level == LevelBlock || IsDrop(a))
}

// IsBulkDrop reports whether a is a bulk drop (spec 6.4, 6.8).
func IsBulkDrop(a *Action) bool { return IsBulk(a) && IsDrop(a) }

// IsDrop reports whether a is a drop gesture action.
func IsDrop(a *Action) bool { return a.Scope.Level == LevelGesture && a.Scope.Gesture == GestureDrop }

// ValidSelectKey reports whether s matches the grammar of a group key
// (spec 6.3): 1 to 64 characters from a-z, 0-9, '.', '_' and '-'.
func ValidSelectKey(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// SelectKey returns the group key of block id and whether the block is
// selectable: at least one bulk action applies to it (spec 6.8). A
// malformed key reads as the empty key.
func (r *Resolver) SelectKey(id string) (string, bool) {
	if !slices.ContainsFunc(r.BlockActions(id), IsBulk) {
		return "", false
	}
	cls, _ := r.class(r.blocks[id])
	if !ValidSelectKey(cls.Select) {
		return "", true
	}
	return cls.Select, true
}

// Applicable is a bulk action with its applicable subjects (spec 6.8).
type Applicable struct {
	Action   *Action
	Subjects []string
}

// BulkActions returns each bulk action that applies to at least one block
// in ids, in page order, with the blocks it applies to in the order of
// ids (spec 6.8). A bulk drop applies to a block with a drop target.
func (r *Resolver) BulkActions(ids []string) []Applicable {
	var out []Applicable
	for i := range r.p.Actions {
		a := &r.p.Actions[i]
		if !IsBulk(a) {
			continue
		}
		if subs := r.ApplicableSubjects(a, ids, ""); len(subs) > 0 {
			out = append(out, Applicable{Action: a, Subjects: subs})
		}
	}
	return out
}

// ApplicableSubjects returns the blocks in ids that bulk action a applies
// to, in the order of ids. For a bulk drop with a target, only the blocks
// that may drop on target.
func (r *Resolver) ApplicableSubjects(a *Action, ids []string, target string) []string {
	var out []string
	for _, id := range ids {
		if r.appliesTo(a, id, target) {
			out = append(out, id)
		}
	}
	return out
}

func (r *Resolver) appliesTo(a *Action, id, target string) bool {
	if IsDrop(a) {
		b, ok := r.blocks[id]
		if !ok {
			return false
		}
		ts := r.dropTargets(a, b)
		if target == "" {
			return len(ts) > 0
		}
		return slices.Contains(ts, target)
	}
	return slices.Contains(r.BlockActions(id), a)
}

// Zone is a drop target with the blocks that may drop on it.
type Zone struct {
	Target   string
	Subjects []string
}

// DropZones returns the drop targets of drop action actionID that at least
// one block in ids may drop on, in markup order, with those blocks in the
// order of ids (spec 6.8).
func (r *Resolver) DropZones(actionID string, ids []string) []Zone {
	var a *Action
	for i := range r.p.Actions {
		if r.p.Actions[i].ID == actionID && IsDrop(&r.p.Actions[i]) {
			a = &r.p.Actions[i]
			break
		}
	}
	if a == nil {
		return nil
	}
	per := map[string][]string{}
	for _, id := range ids {
		b, ok := r.blocks[id]
		if !ok {
			continue
		}
		for _, t := range r.dropTargets(a, b) {
			per[t] = append(per[t], id)
		}
	}
	var out []Zone
	for i := range r.p.Markup {
		if subs := per[r.p.Markup[i].ID]; len(subs) > 0 {
			out = append(out, Zone{Target: r.p.Markup[i].ID, Subjects: subs})
		}
	}
	return out
}
