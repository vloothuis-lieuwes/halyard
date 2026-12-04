package halyard

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// MaxPath is the longest path in bytes a client opens or a server accepts
// (spec 6.5.1, 11).
const MaxPath = 2048

// Errors of Resolver.Query.
var (
	// ErrNotOffered: the action is not a query form, its `to` cannot be
	// filled, or a form or value breaks the rules of spec 6.5.1.
	ErrNotOffered = errors.New("halyard: not an offered query form")
	// ErrRequired: a required input has no value.
	ErrRequired = errors.New("halyard: a required input has no value")
	// ErrTooLong: the path is longer than MaxPath.
	ErrTooLong = errors.New("halyard: path too long")
)

// IsQueryForm reports whether a is a query form: kind open with `to` and a
// form (spec 6.5.1).
func IsQueryForm(a *Action) bool {
	return a.Kind == KindOpen && a.To != "" && len(a.Form) > 0
}

// queryOK checks the parts of a query form that do not depend on the
// user's values: no gesture, no `#` in to, unique non-empty names and
// initial values of the right shape.
func queryOK(a *Action, filled string) bool {
	if a.Scope.Level == LevelGesture || strings.Contains(filled, "#") {
		return false
	}
	seen := map[string]bool{}
	for i := range a.Form {
		in := &a.Form[i]
		if in.Name == "" || seen[in.Name] {
			return false
		}
		seen[in.Name] = true
		if _, ok := QueryValues(in.Type, in.Value); !ok {
			return false
		}
	}
	return true
}

// QueryValues returns the values an input of type typ gives for v, or false
// when v has the wrong shape for the type (spec 6.5.1).
func QueryValues(typ string, v any) ([]string, bool) {
	if v == nil {
		return nil, true
	}
	switch typ {
	case "boolean":
		b, ok := v.(bool)
		if !ok {
			return nil, false
		}
		if b {
			return []string{"true"}, true
		}
		return nil, true
	case "multichoice":
		var l []any
		switch x := v.(type) {
		case []string:
			for _, s := range x {
				l = append(l, s)
			}
		case []any:
			l = x
		default:
			return nil, false
		}
		var items []string
		for _, x := range l {
			s, ok := x.(string)
			if !ok || !utf8.ValidString(s) {
				return nil, false
			}
			if s != "" {
				items = append(items, s)
			}
		}
		return items, true
	default:
		s, ok := v.(string)
		if !ok || !utf8.ValidString(s) {
			return nil, false
		}
		if s == "" {
			return nil, true
		}
		return []string{s}, true
	}
}

// Query builds the path a query form opens (spec 6.5.1). values holds what
// the user entered by input name. A name absent from values takes the
// input's initial value; a nil value clears it. It returns ErrNotOffered,
// ErrRequired or ErrTooLong. It does not check that the action applies to
// subject: take the action from the resolver's action lists.
func (r *Resolver) Query(a *Action, subject, target string, values map[string]any) (string, error) {
	if !IsQueryForm(a) {
		return "", ErrNotOffered
	}
	filled, ok := r.Fill(a, subject, target)
	if !ok || !queryOK(a, filled) {
		return "", ErrNotOffered
	}
	// n is the length of the path so far. Pairs stop being encoded once it
	// passes MaxPath, so the work is bounded whatever the input size; an
	// escaped value is never shorter than the raw one.
	var pairs []string
	n := len(filled)
	missing, tooLong := false, n > MaxPath
	for i := range a.Form {
		in := &a.Form[i]
		v, given := values[in.Name]
		if !given {
			v = in.Value
		}
		vs, ok := QueryValues(in.Type, v)
		if !ok {
			return "", ErrNotOffered
		}
		if in.Required && len(vs) == 0 {
			missing = true
		}
		for _, s := range vs {
			if tooLong || n+2+len(in.Name)+len(s) > MaxPath {
				tooLong = true
				continue
			}
			p := Escape(in.Name) + "=" + Escape(s)
			n += 1 + len(p)
			tooLong = n > MaxPath
			pairs = append(pairs, p)
		}
	}
	switch {
	case missing:
		return "", ErrRequired
	case tooLong:
		return "", ErrTooLong
	case len(pairs) == 0:
		return filled, nil
	case strings.Contains(filled, "?"):
		return filled + "&" + strings.Join(pairs, "&"), nil
	}
	return filled + "?" + strings.Join(pairs, "&"), nil
}

// ParseQuery returns the query of path as ordered name and value pairs,
// keeping repeated names (spec 6.5.1). The query starts after the first
// `?`. A pair with a bad escape or invalid UTF-8 is left out.
func ParseQuery(path string) [][2]string {
	_, q, ok := strings.Cut(path, "?")
	if !ok {
		return nil
	}
	var out [][2]string
	for part := range strings.SplitSeq(q, "&") {
		if part == "" {
			continue
		}
		k, v, _ := strings.Cut(part, "=")
		name, ok1 := unescapeQuery(k)
		value, ok2 := unescapeQuery(v)
		if ok1 && ok2 {
			out = append(out, [2]string{name, value})
		}
	}
	return out
}

func unescapeQuery(s string) (string, bool) {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '+':
			sb.WriteByte(' ')
		case '%':
			if i+2 >= len(s) {
				return "", false
			}
			h, ok1 := unhex(s[i+1])
			l, ok2 := unhex(s[i+2])
			if !ok1 || !ok2 {
				return "", false
			}
			sb.WriteByte(h<<4 | l)
			i += 2
		default:
			sb.WriteByte(c)
		}
	}
	out := sb.String()
	return out, utf8.ValidString(out)
}

func unhex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}
