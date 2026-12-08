package manifest

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	namePattern      = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	typeNamePattern  = regexp.MustCompile(`^([a-z][a-z0-9-]*)\.([a-z][a-z0-9-]*)@([1-9][0-9]{0,8})$`)
	shortNamePattern = regexp.MustCompile(`^([a-z][a-z0-9-]*)@([1-9][0-9]{0,8})$`)
	memberPattern    = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)
)

// TypeName is a parsed type name such as halyard-ui.card@2 (core spec 2.1).
type TypeName struct {
	Vocab string
	Name  string
	Major int
}

// String returns the type name vocab.name@major.
func (t TypeName) String() string { return t.Vocab + "." + t.Short() }

// Short returns the short name name@major, as used for manifest keys.
func (t TypeName) Short() string { return t.Name + "@" + strconv.Itoa(t.Major) }

// ParseTypeName parses a type name vocab.name@major. There is no other
// form: names are equal when they are equal byte for byte.
func ParseTypeName(s string) (TypeName, error) {
	m := typeNamePattern.FindStringSubmatch(s)
	if m == nil {
		return TypeName{}, fmt.Errorf("manifest: bad type name %q", s)
	}
	major, _ := strconv.Atoi(m[3])
	return TypeName{Vocab: m[1], Name: m[2], Major: major}, nil
}

// IsTypeName reports whether s is a type name.
func IsTypeName(s string) bool { return typeNamePattern.MatchString(s) }

// IsShortName reports whether s is a short name name@major: a manifest key
// or a core cap.
func IsShortName(s string) bool { return shortNamePattern.MatchString(s) }

// NamePart returns the name part of a type name, the text between "." and
// "@", or "" when s is not a type name.
func NamePart(s string) string {
	t, err := ParseTypeName(s)
	if err != nil {
		return ""
	}
	return t.Name
}

// FullName returns the type name that key defines in vocabulary vocab.
func FullName(vocab, key string) string { return vocab + "." + key }

// splitFull splits a type name into vocabulary and short name.
func splitFull(s string) (vocab, short string, ok bool) {
	if !IsTypeName(s) {
		return "", "", false
	}
	vocab, short, _ = strings.Cut(s, ".")
	return vocab, short, true
}
