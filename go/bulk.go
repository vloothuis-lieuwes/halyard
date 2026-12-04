package halyard

// ManyCap is the caps name of a client that offers bulk actions (spec 6.8).
const ManyCap = "many@1"

// MaxSubjects is the most block ids a bulk submit holds (spec 6.8).
const MaxSubjects = 500

// IsBulk reports whether a is a bulk action: block level, submit and many
// (spec 6.8). many on any other action has no effect.
func IsBulk(a *Action) bool {
	return a.Many && a.Kind == KindSubmit && a.Scope.Level == LevelBlock
}

// BulkActions returns the bulk actions that apply to every block in ids,
// in page order. With no ids it returns nil.
func (r *Resolver) BulkActions(ids []string) []*Action {
	if len(ids) == 0 {
		return nil
	}
	var out []*Action
	for _, a := range r.BlockActions(ids[0]) {
		if IsBulk(a) && r.appliesToAll(a, ids[1:]) {
			out = append(out, a)
		}
	}
	return out
}

func (r *Resolver) appliesToAll(a *Action, ids []string) bool {
	for _, id := range ids {
		found := false
		for _, b := range r.BlockActions(id) {
			if b == a {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
