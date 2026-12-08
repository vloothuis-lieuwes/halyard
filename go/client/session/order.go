package session

import (
	"maps"
	"slices"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/frame"
)

// OwnAnswer is the answer to an earlier queued submit of the same client
// (spec 7.3).
type OwnAnswer struct {
	Submit  halyard.Submit  `json:"submit"`
	Touches []string        `json:"touches"` // The touches of the submit's action.
	Outcome halyard.Outcome `json:"outcome"`
}

// RefreshPreconditions returns the preconditions of a queued submit just
// before it is sent (spec 7.3). answers are the own answers received after
// the read point of the page the submit was made on (spec 7.3, rule 10), in
// the order received. For each field, the last stored answer on the same path and
// subject whose touches hold the field gives the token, if its frame holds
// the subject block or markup with one. Otherwise the recorded token stays; a
// precondition is never dropped. A submit without preconditions gives an
// empty map.
func RefreshPreconditions(s *halyard.Submit, answers []OwnAnswer) map[string]string {
	if s.Subject == "" {
		return maps.Clone(s.Preconditions)
	}
	return refreshSubject(s.Path, s.Subject, s.Preconditions, answers)
}

// RefreshSubjectPreconditions is RefreshPreconditions for each subject of
// a bulk submit (spec 7.3, rule 10). An earlier answer is on a subject
// when its subject is that block or its subjects hold it.
func RefreshSubjectPreconditions(s *halyard.Submit, answers []OwnAnswer) map[string]map[string]string {
	if s.SubjectPreconditions == nil {
		return nil
	}
	out := make(map[string]map[string]string, len(s.SubjectPreconditions))
	for id, pre := range s.SubjectPreconditions {
		out[id] = refreshSubject(s.Path, id, pre, answers)
	}
	return out
}

func refreshSubject(path, subject string, pre map[string]string, answers []OwnAnswer) map[string]string {
	out := make(map[string]string, len(pre))
	for field, token := range pre {
		out[field] = token
		var last *OwnAnswer
		for i := range answers {
			a := &answers[i]
			on := a.Submit.Subject == subject || slices.Contains(a.Submit.Subjects, subject)
			if a.Outcome.Outcome == "stored" && a.Submit.Path == path && on && slices.Contains(a.Touches, field) {
				last = a
			}
		}
		if last == nil {
			continue
		}
		if b := frame.FrameBlock(last.Outcome.Frame, subject); b != nil {
			if t, ok := b.V[field]; ok {
				out[field] = t
			}
		} else if m := frame.FrameMarkup(last.Outcome.Frame, subject); m != nil {
			if t, ok := m.V[field]; ok {
				out[field] = t
			}
		}
	}
	return out
}
