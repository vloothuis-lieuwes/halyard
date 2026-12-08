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
