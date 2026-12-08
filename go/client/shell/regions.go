package shell

import (
	"strings"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// Region navigation rules of a region type (spec 10.2.5).
const (
	RegionPush  = "push"
	RegionReset = "reset"
)

// RegionsOf returns the region entries of a screen whose page is p (spec
// 10.2.1): the page's regions, else the shell's. It drops an entry with a
// bad or repeated id, no type or a bad path, and keeps at most MaxRegions.
// It does not decode props. p and shell may be nil. The result is a new
// slice; the entries are not deep copies.
func RegionsOf(p *halyard.Page, shell *halyard.Shell) []halyard.Region {
	var in []halyard.Region
	switch {
	case p != nil && p.Regions != nil:
		in = p.Regions
	case shell != nil:
		in = shell.Regions
	}
	return cleanRegions(in)
}

func cleanRegions(in []halyard.Region) []halyard.Region {
	out := []halyard.Region{}
	seen := map[string]bool{}
	for _, r := range in {
		if len(out) == halyard.MaxRegions {
			break
		}
		if !halyard.ValidRegionID(r.ID) || seen[r.ID] || r.Type == "" || r.Path != "" && !halyard.ValidPath(r.Path) {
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
// region id of the page the action is on ("" for the screen), which is the
// top page of its region. It returns the new stacks of every region in
// regions and true; or nil and false when the client opens a.To as a
// screen by intent instead (10.1). See [RegionOpenAt]. stacks is not
// changed.
func RegionOpen(regions []halyard.Region, stacks RegionStacks, from string, a *halyard.Action) (RegionStacks, bool) {
	return RegionOpenAt(regions, stacks, from, len(stacks[from])-1, a)
}

// RegionOpenAt is [RegionOpen] from the page at index depth of from's
// region stack, -1 for the region's own path. A depth past the top is the
// top; a depth below -1 leaves the stacks unchanged. From a page in the region, a to with the same part before "?" as
// that page replaces it in place and keeps the pages above it; another to
// drops the pages above it and is pushed. A bad to leaves the stacks
// unchanged. stacks is not changed.
func RegionOpenAt(regions []halyard.Region, stacks RegionStacks, from string, depth int, a *halyard.Action) (RegionStacks, bool) {
	if a == nil || a.Region == "" {
		return nil, false
	}
	var reg *halyard.Region
	for i := range regions {
		if regions[i].ID == a.Region {
			reg = &regions[i]
			break
		}
	}
	if reg == nil {
		return nil, false
	}
	out := RegionStacks{}
	for _, r := range regions {
		out[r.ID] = append([]string{}, stacks[r.ID]...)
	}
	if !halyard.ValidPath(a.To) || depth < -1 {
		return out, true
	}
	if from != a.Region {
		out[a.Region] = []string{a.To}
		return out, true
	}
	st := out[a.Region]
	at := min(depth, len(st)-1)
	switch {
	case !SamePage(regionPageAt(*reg, st, at), a.To):
		out[a.Region] = append(st[:at+1:at+1], a.To)
	case at >= 0:
		st[at] = a.To
	default:
		out[a.Region] = []string{a.To}
	}
	return out, true
}

// regionPageAt returns the page at index at of region stack st of r, or
// r.Path for -1.
func regionPageAt(r halyard.Region, st []string, at int) string {
	if at >= 0 {
		return st[at]
	}
	return r.Path
}

// SamePage reports whether paths a and b are both set and have the same
// part before "?" (spec 6.5.1, 10.2.3).
func SamePage(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	pa, _, _ := strings.Cut(a, "?")
	pb, _, _ := strings.Cut(b, "?")
	return pa == pb
}

// RegionInPlace returns the stacks after navigation to to from the page
// at index depth of region from's stack (as for [RegionOpenAt]), when to
// updates that page in place (spec 10.2.3): it has the same part before
// "?" as that page. It returns nil and false otherwise, or when there is
// no such region. stacks is not changed.
func RegionInPlace(regions []halyard.Region, stacks RegionStacks, from string, depth int, to string) (RegionStacks, bool) {
	for _, r := range regions {
		if r.ID != from {
			continue
		}
		at := min(depth, len(stacks[from])-1)
		if depth < -1 || !halyard.ValidPath(to) || !SamePage(regionPageAt(r, stacks[from], at), to) {
			return nil, false
		}
		return RegionOpenAt(regions, stacks, from, at, &halyard.Action{Kind: "open", To: to, Region: from})
	}
	return nil, false
}

// NavOpen applies the user's activation of shell nav entry e (spec 10.2.3,
// nav entries). regions are the current screen's entries; task is true when
// the current entry of the screen stack is a task. It returns the new
// stacks of every region in regions and true; or nil and false when the
// client resets the screen stack to e.Path instead. stacks is not changed.
func NavOpen(regions []halyard.Region, stacks RegionStacks, e halyard.NavItem, task bool) (RegionStacks, bool) {
	if task || e.Region == "" {
		return nil, false
	}
	return RegionOpen(regions, stacks, "", &halyard.Action{Kind: halyard.KindOpen, Label: e.Label, To: e.Path, Region: e.Region})
}

// RegionNavigate applies navigation n from a page in a region whose type
// has navigation rule rule (spec 10.2.5). It returns the new screen stack
// and whether the region's top page closes. A dismiss closes it; until has
// no effect. A to opens by intent when rule is RegionPush or the intent is
// task; otherwise it
// replaces the stack with one drill entry. A bad to ignores the whole
// navigation. stack is not changed.
func RegionNavigate(rule string, stack []halyard.Screen, n halyard.Nav) ([]halyard.Screen, bool) {
	out := append([]halyard.Screen{}, stack...)
	if n.To != "" && !halyard.ValidPath(n.To) {
		return out, false
	}
	if n.To != "" {
		if rule == RegionPush || n.Intent == halyard.IntentTask {
			out = Navigate(out, halyard.Nav{To: n.To, Intent: n.Intent}, "")
		} else {
			out = []halyard.Screen{{Path: n.To}}
		}
	}
	return out, n.Dismiss
}

// RegionKeep returns the stacks of the entries of after when the screen
// changes from entries before (spec 10.2.4): a region with the same id,
// type and path keeps its stack; every other starts empty. stacks is not
// changed.
func RegionKeep(before, after []halyard.Region, stacks RegionStacks) RegionStacks {
	old := map[string]halyard.Region{}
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
