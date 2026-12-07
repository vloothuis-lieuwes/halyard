package halyard

import "encoding/json"

// PrefetchLevel says how early a client may fetch a path (spec 10.3). Any
// value other than the two constants means no prefetch.
type PrefetchLevel string

// maxPrefetchActions is how many marked actions of a page count (spec 10.3).
const maxPrefetchActions = 16

// maxPrefetchFills is how many paths the actions of a page may fill.
const maxPrefetchFills = 1000

const (
	// PrefetchIntent allows a fetch when the user shows intent to choose.
	PrefetchIntent PrefetchLevel = "intent"
	// PrefetchVisible also allows a fetch because the item is on screen.
	PrefetchVisible PrefetchLevel = "visible"
)

// UnmarshalJSON reads a string. Any other value reads as no level, so it
// never rejects the page.
func (l *PrefetchLevel) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) != nil {
		s = ""
	}
	*l = PrefetchLevel(s)
	return nil
}

func (l PrefetchLevel) rank() int {
	switch l {
	case PrefetchIntent:
		return 1
	case PrefetchVisible:
		return 2
	}
	return 0
}

// PrefetchPaths returns the paths a client may fetch early (spec 10.3), from
// the offered actions of the page and from the shell's nav entries, each
// with its highest level. Only the first 16 actions that can count are
// read, and no path or `to` over MaxPath bytes, which bounds the result. shell may be nil.
func (r *Resolver) PrefetchPaths(shell *Shell) map[string]PrefetchLevel {
	out := map[string]PrefetchLevel{}
	add := func(l PrefetchLevel, path string, ok bool) {
		if ok && len(path) <= MaxPath && ValidPath(path) && l.rank() > out[path].rank() {
			out[path] = l
		}
	}
	counted, fills := 0, 0
	for i := range r.p.Actions {
		if counted == maxPrefetchActions {
			break
		}
		a := &r.p.Actions[i]
		if a.Prefetch.rank() == 0 || a.Kind != KindOpen || r.targetsForm(a) || a.To == "" || len(a.To) > MaxPath {
			continue
		}
		switch a.Scope.Level {
		case LevelPage, LevelMarkup, LevelBlock, LevelField, LevelMark:
			counted++
		default:
			continue
		}
		fill := func(id string) {
			if fills == maxPrefetchFills {
				return
			}
			fills++
			path, ok := r.fillMax(a.To, id, "", MaxPath)
			add(a.Prefetch, path, ok)
		}
		switch a.Scope.Level {
		case LevelPage:
			fill(r.p.Subject)
		case LevelMarkup:
			for _, e := range r.p.Markup {
				if id, m := e.ID, r.markup[e.ID]; m != nil && r.matchMarkup(a.Scope.Target, m) {
					fill(id)
				}
			}
		case LevelBlock, LevelField:
			for _, e := range r.p.Blocks {
				if id, b := e.ID, r.blocks[e.ID]; b != nil && r.matchBlock(a.Scope.Target, b) {
					fill(id)
				}
			}
		case LevelMark:
			for _, e := range r.p.Blocks {
				if b := r.blocks[e.ID]; b != nil && r.matchBlock(a.Scope.Target, b) {
					for _, m := range Marks(b) {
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
