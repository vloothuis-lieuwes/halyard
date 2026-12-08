package action

import (
	"unicode/utf8"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// IsQuote reports whether a is a quote gesture action (spec 6.4).
func IsQuote(a *halyard.Action) bool {
	return a.Scope.Level == halyard.LevelGesture && a.Scope.Gesture == halyard.GestureQuote
}

// QuoteProblem checks the values of a quote submit (spec 6.4): none at
// all, or a string quote of 1 to MaxQuote code points with string prefix
// and suffix of at most MaxContext. Other names are the type's to define.
// It returns the JSON pointer of the first bad value, or "".
func QuoteProblem(values map[string]any) string {
	if len(values) == 0 {
		return ""
	}
	q, ok := values["quote"].(string)
	if n := utf8.RuneCountInString(q); !ok || n < 1 || n > halyard.MaxQuote {
		return "/values/quote"
	}
	for _, name := range []string{"prefix", "suffix"} {
		v, present := values[name]
		if !present {
			continue
		}
		s, ok := v.(string)
		if !ok || utf8.RuneCountInString(s) > halyard.MaxContext {
			return "/values/" + name
		}
	}
	return ""
}
