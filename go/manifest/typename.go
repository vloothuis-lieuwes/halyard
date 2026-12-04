package manifest

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	namePattern     = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	typeNamePattern = regexp.MustCompile(`^([a-z][a-z0-9-]*)(?:@([1-9][0-9]{0,8}))?$`)
	memberPattern   = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)
)

// TypeName is a parsed type name such as card@2 (core spec 2.1).
type TypeName struct {
	Name  string
	Major int
}

// String returns the canonical form name@major.
func (t TypeName) String() string { return t.Name + "@" + strconv.Itoa(t.Major) }

// ParseTypeName parses name or name@major. A name without a major is major 1.
func ParseTypeName(s string) (TypeName, error) {
	m := typeNamePattern.FindStringSubmatch(s)
	if m == nil {
		return TypeName{}, fmt.Errorf("manifest: bad type name %q", s)
	}
	major := 1
	if m[2] != "" {
		major, _ = strconv.Atoi(m[2])
	}
	return TypeName{Name: m[1], Major: major}, nil
}

// Canonical returns the canonical form of a type name, or s unchanged when it
// is not a valid type name.
func Canonical(s string) string {
	t, err := ParseTypeName(s)
	if err != nil {
		return s
	}
	return t.String()
}

// SameType reports whether a and b name the same type. Invalid names are
// compared as given.
func SameType(a, b string) bool { return Canonical(a) == Canonical(b) }

// isCanonical reports whether s is a type name written as name@major.
func isCanonical(s string) bool {
	t, err := ParseTypeName(s)
	return err == nil && strings.Contains(s, "@") && t.String() == s
}
