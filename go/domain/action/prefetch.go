package action

import halyard "github.com/vloothuis-lieuwes/halyard/go"

// maxPrefetchActions is how many marked actions of a page count (spec 10.3).
const maxPrefetchActions = 16

// maxPrefetchFills is how many paths the actions of a page may fill.
const maxPrefetchFills = 1000

// PrefetchPaths returns the paths a client may fetch early (spec 10.3), from
// the offered actions of the page and from the shell's nav entries, each
// with its highest level. Only the first 16 actions that can count are
// read, and no path or `to` over MaxPath bytes, which bounds the result. shell may be nil.
func (r *Resolver) PrefetchPaths(shell *halyard.Shell) map[string]halyard.PrefetchLevel {
	out := map[string]halyard.PrefetchLevel{}
	add := func(l halyard.PrefetchLevel, path string, ok bool) {
		if ok && len(path) <= halyard.MaxPath && halyard.ValidPath(path) && l.Rank() > out[path].Rank() {
			out[path] = l
		}
	}
	counted, fills := 0, 0
	for i := range r.p.Actions {
		if counted == maxPrefetchActions {
			break
		}
		a := &r.p.Actions[i]
		if a.Prefetch.Rank() == 0 || a.Kind != halyard.KindOpen || r.targetsForm(a) || a.To == "" || len(a.To) > halyard.MaxPath {
			continue
		}
		switch a.Scope.Level {
		case halyard.LevelPage, halyard.LevelMarkup, halyard.LevelBlock, halyard.LevelField, halyard.LevelMark:
			counted++
		default:
			continue
		}
		fill := func(id string) {
			if fills == maxPrefetchFills {
				return
			}
			fills++
			path, ok := r.fillMax(a.To, id, "", halyard.MaxPath)
			add(a.Prefetch, path, ok)
		}
		switch a.Scope.Level {
		case halyard.LevelPage:
			fill(r.p.Subject)
		case halyard.LevelMarkup:
			for _, e := range r.p.Markup {
				if id, m := e.ID, r.markup[e.ID]; m != nil && r.matchMarkup(a.Scope.Target, m) {
					fill(id)
				}
			}
		case halyard.LevelBlock, halyard.LevelField:
			for _, e := range r.p.Blocks {
				if id, b := e.ID, r.blocks[e.ID]; b != nil && r.matchBlock(a.Scope.Target, b) {
					fill(id)
				}
			}
		case halyard.LevelMark:
			for _, e := range r.p.Blocks {
				if b := r.blocks[e.ID]; b != nil && r.matchBlock(a.Scope.Target, b) {
					for _, m := range halyard.Marks(b) {
						fill(m.ID)
					}
				}
			}
		}
	}
	if shell != nil {
		for _, n := range shell.Nav {
			add(n.Prefetch, n.Path, true)
		}
	}
	return out
}
