package halyard

import "encoding/json"

// PrefetchLevel says how early a client may fetch a path (spec 10.3). Any
// value other than the two constants means no prefetch.
type PrefetchLevel string

const (
	// PrefetchIntent allows a fetch when the user shows intent to choose.
	PrefetchIntent PrefetchLevel = "intent"
	// PrefetchVisible also allows a fetch because the item is on screen.
	PrefetchVisible PrefetchLevel = "visible"
)

// UnmarshalJSON reads a string. Any other value reads as no level, so it
// never rejects the page.
func (l *PrefetchLevel) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) != nil {
		s = ""
	}
	*l = PrefetchLevel(s)
	return nil
}

// Rank orders prefetch levels: none, intent, visible.
func (l PrefetchLevel) Rank() int {
	switch l {
	case PrefetchIntent:
		return 1
	case PrefetchVisible:
		return 2
	}
	return 0
}
