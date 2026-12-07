package halyard

// MaxRegions is the most region entries a list holds (spec 10.2.1).
const MaxRegions = 32

// Region is one region entry (spec 10.2.1): a place beside the screen
// where the client shows live pages.
type Region struct {
	// ID is unique in the list and matches [a-z][a-z0-9-]*. Actions name it.
	ID string `json:"id"`
	// Type is a region type name, sent only when the caps hold it.
	Type string `json:"type"`
	// Path is the page the region shows when its region stack is empty.
	Path  string `json:"path,omitempty"`
	Props Props  `json:"props,omitempty"`
}

// Region navigation rules of a region type (spec 10.2.5).
const (
	RegionPush  = "push"
	RegionReset = "reset"
)

// ValidRegionID reports whether id matches [a-z][a-z0-9-]*.
func ValidRegionID(id string) bool {
	if id == "" || id[0] < 'a' || id[0] > 'z' {
		return false
	}
	for i := 1; i < len(id); i++ {
		c := id[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// RegionsOf returns the region entries of a screen whose page is p (spec
// 10.2.1): the page's regions, else the shell's. It drops an entry with a
// bad or repeated id, no type or a bad path, and keeps at most MaxRegions.
// It does not decode props. p and shell may be nil. The result is a new
// slice; the entries are not deep copies.
func RegionsOf(p *Page, shell *Shell) []Region {
	var in []Region
	switch {
	case p != nil && p.Regions != nil:
		in = p.Regions
	case shell != nil:
		in = shell.Regions
	}
	return cleanRegions(in)
}

// RegionProblems lists what is wrong with a list of region entries, for a
// library's strict check (spec 10.2.1). It holds no values.
func RegionProblems(rs []Region) []string {
	var out []string
	if len(rs) > MaxRegions {
		out = append(out, "regions: more than 32 entries")
	}
	seen := map[string]bool{}
	for _, r := range rs {
		switch {
		case !ValidRegionID(r.ID):
			out = append(out, "regions: an id breaks the grammar")
		case seen[r.ID]:
			out = append(out, "regions: an id is repeated")
		}
		seen[r.ID] = true
		if r.Type == "" {
			out = append(out, "regions: an entry has no type")
		}
		if r.Path != "" && !ValidPath(r.Path) {
			out = append(out, "regions: a path breaks the path rules")
		}
	}
	return out
}

func cleanRegions(in []Region) []Region {
	out := []Region{}
	seen := map[string]bool{}
	for _, r := range in {
		if len(out) == MaxRegions {
			break
		}
		if !ValidRegionID(r.ID) || seen[r.ID] || r.Type == "" || r.Path != "" && !ValidPath(r.Path) {
			continue
		}
		seen[r.ID] = true
		out = append(out, r)
	}
	return out
}

// RegionStacks maps a region id to its region stack: the paths opened in
// it, oldest first, without the region's own path. An empty stack shows
// the region's path, or nothing.
type RegionStacks map[string][]string

// RegionOpen applies the user's activation of an action of kind open
// (spec 10.2.3). regions are the current screen's entries, from is the
// region id of the page the action is on ("" for the screen). It returns
// the new stacks of every region in regions and true; or nil and false
// when the client opens a.To as a screen by intent instead (10.1). A bad
// to leaves the stacks unchanged. stacks is not changed.
func RegionOpen(regions []Region, stacks RegionStacks, from string, a *Action) (RegionStacks, bool) {
	if a == nil || a.Region == "" {
		return nil, false
	}
	found := false
	for _, r := range regions {
		found = found || r.ID == a.Region
	}
	if !found {
		return nil, false
	}
	out := RegionStacks{}
	for _, r := range regions {
		out[r.ID] = append([]string{}, stacks[r.ID]...)
	}
	if !ValidPath(a.To) {
		return out, true
	}
	if from == a.Region {
		out[a.Region] = append(out[a.Region], a.To)
	} else {
		out[a.Region] = []string{a.To}
	}
	return out, true
}

// NavOpen applies the user's activation of shell nav entry e (spec 10.2.3,
// nav entries). regions are the current screen's entries; task is true when
// the current entry of the screen stack is a task. It returns the new
// stacks of every region in regions and true; or nil and false when the
// client resets the screen stack to e.Path instead. stacks is not changed.
func NavOpen(regions []Region, stacks RegionStacks, e NavItem, task bool) (RegionStacks, bool) {
	if task || e.Region == "" {
		return nil, false
	}
	return RegionOpen(regions, stacks, "", &Action{Kind: KindOpen, Label: e.Label, To: e.Path, Region: e.Region})
}

// NavRegionProblems lists the nav entries of s whose region breaks the id
// grammar or names no region of the shell, for a library's strict check
// (spec 10.2.3). It holds no values.
func NavRegionProblems(s *Shell) []string {
	if s == nil {
		return nil
	}
	ids := map[string]bool{}
	for _, r := range s.Regions {
		ids[r.ID] = true
	}
	var out []string
	for _, n := range s.Nav {
		switch {
		case n.Region == "":
		case !ValidRegionID(n.Region):
			out = append(out, "nav: a region id breaks the grammar")
		case !ids[n.Region]:
			out = append(out, "nav: a region names no region of the shell")
		}
	}
	return out
}

// RegionNavigate applies navigation n from a page in a region whose type
// has navigation rule rule (spec 10.2.5). It returns the new screen stack
// and whether the region's top page closes. A dismiss closes it; until has
// no effect. A to opens by intent when rule is RegionPush or the intent is
// task; otherwise it
// replaces the stack with one drill entry. A bad to ignores the whole
// navigation. stack is not changed.
func RegionNavigate(rule string, stack []Screen, n Nav) ([]Screen, bool) {
	out := append([]Screen{}, stack...)
	if n.To != "" && !ValidPath(n.To) {
		return out, false
	}
	if n.To != "" {
		if rule == RegionPush || n.Intent == IntentTask {
			out = Navigate(out, Nav{To: n.To, Intent: n.Intent}, "")
		} else {
			out = []Screen{{Path: n.To}}
		}
	}
	return out, n.Dismiss
}

// RegionKeep returns the stacks of the entries of after when the screen
// changes from entries before (spec 10.2.4): a region with the same id,
// type and path keeps its stack; every other starts empty. stacks is not
// changed.
func RegionKeep(before, after []Region, stacks RegionStacks) RegionStacks {
	old := map[string]Region{}
	for _, r := range before {
		old[r.ID] = r
	}
	out := RegionStacks{}
	for _, r := range after {
		o, ok := old[r.ID]
		if ok && o.Type == r.Type && o.Path == r.Path {
			out[r.ID] = append([]string{}, stacks[r.ID]...)
		} else {
			out[r.ID] = []string{}
		}
	}
	return out
}
