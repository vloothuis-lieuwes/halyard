package action

import (
	"strings"
	"unicode/utf8"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// RelationPath returns the path a relation input with source fetches for
// the typed text (spec 6.5.2): source with the query q=text added as a
// query form adds it. It returns false when source is not a path a client
// may follow, holds #, or the result is longer than MaxPath; the client
// then treats the input as text.
func RelationPath(source, text string) (string, bool) {
	if !halyard.ValidPath(source) || strings.Contains(source, "#") || !utf8.ValidString(text) {
		return "", false
	}
	if text == "" {
		return source, len(source) <= halyard.MaxPath
	}
	if len(source)+len(text)+3 > halyard.MaxPath {
		return "", false
	}
	sep := "?"
	if strings.Contains(source, "?") {
		sep = "&"
	}
	out := source + sep + "q=" + Escape(text)
	return out, len(out) <= halyard.MaxPath
}
