package manifest

import (
	"errors"
	"slices"
	"strings"
)

// Limits on a caps value (core spec 18.2).
const (
	MaxCapsBytes = 4096
	MaxCapsNames = 256
)

// ErrBadCaps is returned for a caps value that breaks the rules of core spec
// 18.2. Its text never includes the value.
var ErrBadCaps = errors.New("manifest: malformed caps")

// Caps is the set of type names a client renders. The baseline types are
// always implied. The zero value is the baseline only.
type Caps struct {
	names map[string]bool
}

// ParseCaps parses a comma-separated caps value. The empty string is the
// baseline only.
func ParseCaps(s string) (Caps, error) {
	if s == "" {
		return Caps{}, nil
	}
	if len(s) > MaxCapsBytes || strings.Count(s, ",") >= MaxCapsNames {
		return Caps{}, ErrBadCaps
	}
	return NewCaps(strings.Split(s, ",")...)
}

// NewCaps returns caps for names. Every name must be a type name.
func NewCaps(names ...string) (Caps, error) {
	c := Caps{names: make(map[string]bool, len(names))}
	for _, n := range names {
		t, err := ParseTypeName(n)
		if err != nil {
			return Caps{}, ErrBadCaps
		}
		c.names[t.String()] = true
	}
	return c, nil
}

// Has reports whether the client renders the type named name. Baseline types
// are always rendered.
func (c Caps) Has(name string) bool {
	n := Canonical(name)
	if c.names[n] {
		return true
	}
	_, _, ok := BaselineCatalog().Lookup(n)
	return ok
}

// Names returns the names given, in canonical form, sorted, without the
// implied baseline.
func (c Caps) Names() []string {
	out := make([]string, 0, len(c.names))
	for n := range c.names {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// String formats the caps as sent on the wire.
func (c Caps) String() string { return strings.Join(c.Names(), ",") }

// FormatCaps returns the caps value for names: canonical, sorted, without
// duplicates. Invalid names are kept as given, so a server refuses them.
func FormatCaps(names []string) string {
	seen := map[string]bool{}
	out := []string{}
	for _, n := range names {
		c := Canonical(n)
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	slices.Sort(out)
	return strings.Join(out, ",")
}

// BaselineNames returns the names of the baseline types.
func BaselineNames() []string {
	var out []string
	for _, r := range Baseline().Names() {
		out = append(out, r.Name)
	}
	slices.Sort(out)
	return out
}
