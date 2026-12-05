package halyard

import "slices"

// PrefetchPaths returns the paths a client may fetch early (spec 10.3), from
// the offered actions of the page and from the shell's nav entries, sorted
// and without duplicates. shell may be nil.
func (r *Resolver) PrefetchPaths(shell *Shell) []string {
	out := []string{}
	add := func(path string, ok bool) {
		if ok && ValidPath(path) {
			out = append(out, path)
		}
	}
	for i := range r.p.Actions {
		a := &r.p.Actions[i]
		if !a.Prefetch || a.Kind != KindOpen || len(a.Form) > 0 || a.To == "" {
			continue
		}
		switch a.Scope.Level {
		case LevelPage:
			add(r.Fill(a, r.p.Subject, ""))
		case LevelMarkup:
			for id, m := range r.markup {
				if r.matchMarkup(a.Scope.Target, m) {
					add(r.Fill(a, id, ""))
				}
			}
		case LevelBlock, LevelField:
			for id, b := range r.blocks {
				if r.matchBlock(a.Scope.Target, b) {
					add(r.Fill(a, id, ""))
				}
			}
		}
	}
	if shell != nil {
		for _, n := range shell.Nav {
			add(n.Path, n.Prefetch)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
