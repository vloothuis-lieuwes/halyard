package halyard

import (
	"encoding/json"
	"regexp"

	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// Core action kinds (spec 6.1.1). KindDismiss is gated by NavCap.
const (
	KindOpen    = "open"
	KindSubmit  = "submit"
	KindDismiss = "dismiss"
)

// IsVocabularyKind reports whether kind is read as a vocabulary kind: it is
// a type name (spec 6.1.1).
func IsVocabularyKind(kind string) bool { return manifest.IsTypeName(kind) }

var coreWordPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// IsCoreWord reports whether kind is read as a core action kind: it matches
// [a-z][a-z0-9-]* (spec 6.1.1). It may still be a word the core does not
// define.
func IsCoreWord(kind string) bool { return coreWordPattern.MatchString(kind) }

// MarshalJSON writes the action. For libraries v0.2 it also writes
// "submit": true on an action of kind submit, so that v0.1 readers still
// see the submit (spec 6.1). Readers ignore that member.
func (a Action) MarshalJSON() ([]byte, error) {
	type plain Action
	if a.Kind != KindSubmit {
		return json.Marshal(plain(a))
	}
	return json.Marshal(struct {
		plain
		Submit bool `json:"submit"`
	}{plain(a), true})
}
