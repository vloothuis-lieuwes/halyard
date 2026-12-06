package halyard

import "strings"

// MaxSearchResults is the most results a client shows from a search page
// (spec 10.5).
const MaxSearchResults = 20

// SearchResult is one item a search page offers (spec 10.5).
type SearchResult struct {
	Path   string `json:"path"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
}

// SearchPath returns the path a client fetches to search items for the
// typed text (spec 10.5): the shell's search path with the text, trimmed
// of ASCII white space, as query q. It returns false when the shell has no usable search path,
// the trimmed text is empty, or the path is longer than MaxPath.
func SearchPath(s *Shell, text string) (string, bool) {
	text = strings.Trim(text, " \t\n\f\r")
	if s == nil || text == "" {
		return "", false
	}
	return RelationPath(s.Search, text)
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
		for _, a := range r.BlockActions(b.ID) {
			if a.Kind != KindOpen || a.Scope.Level != LevelBlock {
				continue
			}
			to, ok := r.Fill(a, b.ID, "")
			if !ok || !ValidPath(to) {
				continue
			}
			res := SearchResult{Path: to, Label: b.Name()}
			if b.Type == "halyard.entry@1" {
				res.Detail, _ = b.Props["text"].(string)
			}
			out = append(out, res)
			break
		}
	}
	return out
}
