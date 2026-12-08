package manifest

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"regexp"
	"slices"
	"strings"
)

// Limits on a caps list in the query (core spec 18.2.1).
const (
	MaxCapsBytes = 4096
	MaxCapsNames = 256
)

// Limits on the body of POST {base}/caps (core spec 18.2.2).
const (
	MaxCapsPostBytes = 64 << 10
	MaxCapsPostNames = 1024
)

// MaxCapsToken is the longest caps token (core spec 18.2.2).
const MaxCapsToken = 64

// CoreCaps are the core caps this library knows (core spec 18.2.1).
var CoreCaps = []string{"edit@1", "many@1", "nav@1", "upload@1"}

// ErrBadCaps is returned for a caps value that breaks the rules of core spec
// 18.2. Its text never includes the value.
var ErrBadCaps = errors.New("manifest: malformed caps")

var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_:-]{1,64}$`)

// Caps is the set of type names and core caps a client renders. The
// baseline types are always implied. The zero value is the baseline only.
type Caps struct {
	names map[string]bool
}

// CapsValue is a parsed caps query value: a list or a token (core spec
// 18.2).
type CapsValue struct {
	// Token is the token, or "" for a list.
	Token string
	// List is the parsed list when Token is "".
	List Caps
}

// ParseCapsValue parses a caps query value. A value with "@" is a list,
// the empty value is the baseline only, and any other value is a token.
func ParseCapsValue(s string) (CapsValue, error) {
	if s == "" || strings.Contains(s, "@") {
		c, err := ParseCaps(s)
		return CapsValue{List: c}, err
	}
	if !tokenPattern.MatchString(s) {
		return CapsValue{}, ErrBadCaps
	}
	return CapsValue{Token: s}, nil
}

// ParseCaps parses a comma-separated caps list. The empty string is the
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

// NewCaps returns caps for names. Every name must be a type name or a bare
// core cap name@major; core caps this library does not know are dropped.
func NewCaps(names ...string) (Caps, error) {
	c := Caps{names: make(map[string]bool, len(names))}
	for _, n := range names {
		switch {
		case IsTypeName(n):
			c.names[n] = true
		case IsShortName(n):
			if slices.Contains(CoreCaps, n) {
				c.names[n] = true
			}
		default:
			return Caps{}, ErrBadCaps
		}
	}
	return c, nil
}

// Has reports whether the client renders the type named name, or has the
// core cap name. Baseline types are always rendered.
func (c Caps) Has(name string) bool {
	if c.names[name] {
		return true
	}
	_, _, ok := BaselineCatalog().Lookup(name)
	return ok
}

// Len returns the number of names, without the implied baseline.
func (c Caps) Len() int { return len(c.names) }

// Names returns the names, sorted by code point, without the implied
// baseline.
func (c Caps) Names() []string {
	out := make([]string, 0, len(c.names))
	for n := range c.names {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// SubsetOf reports whether every name of c is in d.
func (c Caps) SubsetOf(d Caps) bool {
	for n := range c.names {
		if !d.names[n] {
			return false
		}
	}
	return true
}

// String formats the caps as a list.
func (c Caps) String() string { return strings.Join(c.Names(), ",") }

// Hash returns the caps hash of the names.
func (c Caps) Hash() string { return CapsHash(c.Names()) }

// FormatCaps returns the caps list of names: sorted by code point, without
// duplicates.
func FormatCaps(names []string) string {
	out := slices.Clone(names)
	slices.Sort(out)
	return strings.Join(slices.Compact(out), ",")
}

// CapsHash returns the caps hash of names (core spec 18.2.2): "h:" and the
// base64url encoding, without padding, of the first 16 bytes of the SHA-256
// of the names sorted, without duplicates, joined by ",".
func CapsHash(names []string) string {
	sum := sha256.Sum256([]byte(FormatCaps(names)))
	return "h:" + base64.RawURLEncoding.EncodeToString(sum[:16])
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

// SnapCaps returns the token a server in closed mode answers for posted
// (core spec 18.2.3): the hash of posted when a profile equals it, else the
// hash of the largest profile that is a subset of posted, ties to the hash
// first in code-point order. The empty profile is always pinned.
func SnapCaps(profiles []Caps, posted Caps) string {
	best, bestLen := CapsHash(nil), 0
	want := posted.Hash()
	for _, p := range profiles {
		if !p.SubsetOf(posted) {
			continue
		}
		h := p.Hash()
		if h == want {
			return h
		}
		if p.Len() > bestLen || (p.Len() == bestLen && h < best) {
			best, bestLen = h, p.Len()
		}
	}
	return best
}
