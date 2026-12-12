package action

import halyard "github.com/vloothuis-lieuwes/halyard/go"

// MaxSearchResults is the most results a client shows from a search page
// (spec 10.5).
const MaxSearchResults = 20

// SearchResult is one item a search page offers (spec 10.5).
type SearchResult struct {
	Path   string `json:"path"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
}

// SearchResults returns the results of a search page, in block order, at
// most MaxSearchResults (spec 10.5). A block gives the filled to of its
// first block action of kind open whose filled to is a path a client may
// follow; a block without one gives no result.
func (r *Resolver) SearchResults() []SearchResult {
	out := []SearchResult{}
	for i := range r.p.Blocks {
		if len(out) == MaxSearchResults {
			break
		}
		b := &r.p.Blocks[i]
		// A block without a label gives no result: ids are never shown (spec 3).
		if b.Label == "" {
			continue
		}
		for _, a := range r.BlockActions(b.ID) {
			if a.Kind != halyard.KindOpen || a.Scope.Level != halyard.LevelBlock {
				continue
			}
			to, ok := r.Fill(a, b.ID, "")
			if !ok || !halyard.ValidPath(to) {
				continue
			}
			res := SearchResult{Path: to, Label: b.Label}
			if b.Type == "halyard.entry@1" {
				res.Detail, _ = b.Props["text"].(string)
			}
			out = append(out, res)
			break
		}
	}
	return out
}
