package halyard

import (
	"maps"
	"slices"
)

// OwnAnswer is the answer to an earlier queued submit of the same client
// (spec 7.3).
type OwnAnswer struct {
	Submit  Submit   `json:"submit"`
	Touches []string `json:"touches"` // The touches of the submit's action.
	Outcome Outcome  `json:"outcome"`
}

// RefreshPreconditions returns the preconditions of a queued submit just
// before it is sent (spec 7.3). answers are the own answers received after
// the read point of the page the submit was made on (spec 7.3, rule 10), in
// the order received. For each field, the last stored answer on the same path and
// subject whose touches hold the field gives the token, if its frame holds
// the subject block or markup with one. Otherwise the recorded token stays; a
// precondition is never dropped. A submit without preconditions gives an
// empty map.
func RefreshPreconditions(s *Submit, answers []OwnAnswer) map[string]string {
	if s.Subject == "" {
		return maps.Clone(s.Preconditions)
	}
	return refreshSubject(s.Path, s.Subject, s.Preconditions, answers)
}

// RefreshSubjectPreconditions is RefreshPreconditions for each subject of
// a bulk submit (spec 7.3, rule 10). An earlier answer is on a subject
// when its subject is that block or its subjects hold it.
func RefreshSubjectPreconditions(s *Submit, answers []OwnAnswer) map[string]map[string]string {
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
		if b := FrameBlock(last.Outcome.Frame, subject); b != nil {
			if t, ok := b.V[field]; ok {
				out[field] = t
			}
		} else if m := FrameMarkup(last.Outcome.Frame, subject); m != nil {
			if t, ok := m.V[field]; ok {
				out[field] = t
			}
		}
	}
	return out
}

// FrameBlock returns the block with id in a frame: in page.blocks,
// patch.blocks, edit.blocks or the block of an insert op. A later entry
// wins, as when the frame is applied. It returns nil when there is none.
func FrameBlock(f *Frame, id string) *Block {
	if f == nil {
		return nil
	}
	last := func(bs []Block) *Block {
		var found *Block
		for i := range bs {
			if bs[i].ID == id {
				found = &bs[i]
			}
		}
		return found
	}
	switch {
	case f.Page != nil:
		return last(f.Page.Blocks)
	case f.Patch != nil:
		return last(f.Patch.Blocks)
	case f.Edit != nil:
		if b := last(f.Edit.Blocks); b != nil {
			return b
		}
		var inserted []Block
		for _, op := range f.Edit.Ops {
			if op.Op == "insert" && op.Block != nil {
				inserted = append(inserted, *op.Block)
			}
		}
		return last(inserted)
	}
	return nil
}

// FrameMarkup returns the markup with id in a frame, as FrameBlock does for
// blocks: in page.markup, patch.markup, edit.markup or the markup of an
// insert op. It returns nil when there is none.
func FrameMarkup(f *Frame, id string) *Markup {
	if f == nil {
		return nil
	}
	last := func(ms []Markup) *Markup {
		var found *Markup
		for i := range ms {
			if ms[i].ID == id {
				found = &ms[i]
			}
		}
		return found
	}
	switch {
	case f.Page != nil:
		return last(f.Page.Markup)
	case f.Patch != nil:
		return last(f.Patch.Markup)
	case f.Edit != nil:
		if m := last(f.Edit.Markup); m != nil {
			return m
		}
		var inserted []Markup
		for _, op := range f.Edit.Ops {
			if op.Op == "insert" && op.Markup != nil {
				inserted = append(inserted, *op.Markup)
			}
		}
		return last(inserted)
	}
	return nil
}
