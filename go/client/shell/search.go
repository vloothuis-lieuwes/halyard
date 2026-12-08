package shell

import (
	"strings"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
)

// SearchPath returns the path a client fetches to search items for the
// typed text (spec 10.5): the shell's search path with the text, trimmed
// of ASCII white space, as query q. It returns false when the shell has no usable search path,
// the trimmed text is empty, or the path is longer than MaxPath.
func SearchPath(s *halyard.Shell, text string) (string, bool) {
	text = strings.Trim(text, " \t\n\f\r")
	if s == nil || text == "" {
		return "", false
	}
	return action.RelationPath(s.Search, text)
}
