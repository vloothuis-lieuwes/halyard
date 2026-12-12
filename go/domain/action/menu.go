package action

import halyard "github.com/vloothuis-lieuwes/halyard/go"

// MaxMainEntries is the most main entries a client honours (spec 10.6).
const MaxMainEntries = 3

// weightMain is the weight of a primary action (spec 6.1.5).
const weightMain = "main"

// MenuEntry is one entry of a menu page (spec 10.6).
type MenuEntry struct {
	// ID is the id of the entry's block.
	ID string `json:"id"`
	// Label is the block's label; a block without one is no entry (spec 3).
	Label string `json:"label"`
	// Path is the filled to of the entry action.
	Path string `json:"path"`
	// Action is the entry action: its region, intent, key, weight and
	// prefetch apply to the entry.
	Action *halyard.Action `json:"-"`
}

// MenuEntries returns the entries of a menu page, in block order (spec
// 10.6). The entry action of a block is its first offered action of kind
// open and scope level block; a query form has level markup, so it never
// is one. A block whose entry action has a filled to that breaks the path
// rules is no entry; it does not fall back to a later action.
func (r *Resolver) MenuEntries() []MenuEntry {
	es, _ := r.menuEntries()
	return es
}

// BadMenuEntries returns the ids of the blocks of a menu page whose entry
// action has a filled to that breaks the path rules, or that have no
// label, in block order: a client reports them to developers (spec 3,
// 10.6).
func (r *Resolver) BadMenuEntries() []string {
	_, bad := r.menuEntries()
	return bad
}

func (r *Resolver) menuEntries() (es []MenuEntry, bad []string) {
	es = []MenuEntry{}
	for i := range r.p.Blocks {
		b := &r.p.Blocks[i]
		for _, a := range r.BlockActions(b.ID) {
			if a.Kind != halyard.KindOpen || a.Scope.Level != halyard.LevelBlock {
				continue
			}
			if to, ok := r.Fill(a, b.ID, ""); ok && halyard.ValidPath(to) && b.Label != "" {
				es = append(es, MenuEntry{ID: b.ID, Label: b.Label, Path: to, Action: a})
			} else {
				bad = append(bad, b.ID)
			}
			break
		}
	}
	return es, bad
}

// MainEntries returns the main entries a client honours (spec 10.6): the
// entries whose entry action has weight main, no region and an intent
// other than task, in block order, each with a path no earlier main entry
// has, at most MaxMainEntries.
func (r *Resolver) MainEntries() []MenuEntry {
	return mainEntries(r.MenuEntries(), MaxMainEntries)
}

func mainEntries(es []MenuEntry, limit int) []MenuEntry {
	out := []MenuEntry{}
	seen := map[string]bool{}
	for _, e := range es {
		if len(out) == limit {
			break
		}
		if !isMain(e.Action) || seen[e.Path] {
			continue
		}
		seen[e.Path] = true
		out = append(out, e)
	}
	return out
}

// MenuKeys returns the usable keys of a menu page, from key to entry path
// (spec 10.4). A key that is not valid, or that an earlier entry carries,
// is ignored.
func (r *Resolver) MenuKeys() map[string]string {
	out := map[string]string{}
	for _, e := range r.MenuEntries() {
		k := e.Action.Key
		if _, seen := out[k]; halyard.ValidNavKey(k) && !seen {
			out[k] = e.Path
		}
	}
	return out
}

// MenuProblems lists what is wrong with a page served as a menu page, for
// a library's strict check (spec 3, 10.6): an entry without a label, and
// more than MaxMainEntries main entries (see TooManyMain). It holds no
// values.
func (r *Resolver) MenuProblems() []string {
	var out []string
	for i := range r.p.Blocks {
		b := &r.p.Blocks[i]
		if b.Label != "" {
			continue
		}
		for _, a := range r.BlockActions(b.ID) {
			if a.Kind != halyard.KindOpen || a.Scope.Level != halyard.LevelBlock {
				continue
			}
			if to, ok := r.Fill(a, b.ID, ""); ok && halyard.ValidPath(to) {
				out = append(out, "menu: an entry has no label")
			}
			break
		}
	}
	if r.TooManyMain() {
		out = append(out, "menu: more than 3 main entries")
	}
	return out
}

// TooManyMain reports whether more than MaxMainEntries entries of a menu
// page are main by the rule of MainEntries, counted before the limit and
// before repeated paths are removed (spec 10.6).
func (r *Resolver) TooManyMain() bool {
	n := 0
	for _, e := range r.MenuEntries() {
		if isMain(e.Action) {
			n++
		}
	}
	return n > MaxMainEntries
}

func isMain(a *halyard.Action) bool {
	return a.Weight == weightMain && a.Region == "" && a.Intent != halyard.IntentTask
}
