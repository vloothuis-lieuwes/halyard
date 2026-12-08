package halyard

import "encoding/json"

// EditCap is the caps name of a client that applies edit frames (spec 9.1).
const EditCap = "edit@1"

// Edit ops (spec 9.1).
const (
	OpInsert = "insert"
	OpRemove = "remove"
	OpMove   = "move"
)

// Edit holds structural changes (spec 9.1): ops on the tree, then in-place
// replacements as in [Patch].
type Edit struct {
	Ops     []Op             `json:"ops,omitempty"`
	Blocks  []Block          `json:"blocks,omitempty"`
	Markup  []Markup         `json:"markup,omitempty"`
	Classes map[string]Class `json:"classes,omitempty"`

	// invalid is set when the edit did not decode; applying it reloads.
	invalid bool
}

// Malformed reports whether the edit did not decode. Applying a malformed
// edit reloads the page.
func (e *Edit) Malformed() bool { return e.invalid }

// UnmarshalJSON decodes leniently: an edit that does not decode is kept as
// an invalid edit, so the frame reloads instead of failing to decode.
func (e *Edit) UnmarshalJSON(b []byte) error {
	type plain Edit
	var v plain
	if err := json.Unmarshal(b, &v); err != nil {
		*e = Edit{invalid: true}
		return nil
	}
	*e = Edit(v)
	return nil
}

// Op is one tree operation of an edit. Into and After are empty for the
// root and for the first place.
type Op struct {
	Op     string  `json:"op"`
	ID     string  `json:"id,omitempty"`
	Block  *Block  `json:"block,omitempty"`
	Markup *Markup `json:"markup,omitempty"`
	Into   string  `json:"into,omitempty"`
	After  string  `json:"after,omitempty"`
}
