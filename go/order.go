package halyard

import "slices"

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
// the subject block with one. Otherwise the recorded token stays; a
// precondition is never dropped. A submit without preconditions gives an
// empty map.
func RefreshPreconditions(s *Submit, answers []OwnAnswer) map[string]string {
	out := make(map[string]string, len(s.Preconditions))
	for field, token := range s.Preconditions {
		out[field] = token
		if s.Subject == "" {
			continue
		}
		var last *OwnAnswer
		for i := range answers {
			a := &answers[i]
			if a.Outcome.Outcome == "stored" && a.Submit.Path == s.Path && a.Submit.Subject == s.Subject && slices.Contains(a.Touches, field) {
				last = a
			}
		}
		if last == nil {
			continue
		}
		if b := FrameBlock(last.Outcome.Frame, s.Subject); b != nil {
			if t, ok := b.V[field]; ok {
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
