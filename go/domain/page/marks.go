package page

import halyard "github.com/vloothuis-lieuwes/halyard/go"

// markIDs returns the ids that count for duplicate_id: every entry's id
// that is a non-empty string, kept or not (spec 3.1, 12).
func markIDs(b *halyard.Block) []string {
	var out []string
	for _, m := range b.Marks {
		if m.ID != "" {
			out = append(out, m.ID)
		}
	}
	return out
}
