package halyard

import (
	"encoding/json"
	"math"
	"unicode/utf8"
)

// Bounds of marks (spec 3.1) and quote values (spec 6.4), in code points
// except MaxMarks.
const (
	MaxMarks     = 256
	MaxMarkLabel = 256
	MaxQuote     = 1000
	MaxContext   = 32
)

// Mark is a passage of a block's text (spec 3.1). Start and End are code
// point offsets into the block's string prop text.
type Mark struct {
	ID    string
	Start int
	End   int
	Label string
	Class string
	// raw is the entry as sent when it is not a well-formed mark, so that
	// it is written back unchanged.
	raw json.RawMessage
	// bad: not an object, or the id, offsets, label or class have the
	// wrong type.
	bad bool
}

type markWire struct {
	ID    string `json:"id"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	Label string `json:"label"`
	Class string `json:"class,omitempty"`
}

// MarshalJSON writes the mark, or the entry as sent when it was malformed.
func (m Mark) MarshalJSON() ([]byte, error) {
	if m.raw != nil {
		return m.raw, nil
	}
	return json.Marshal(markWire{m.ID, m.Start, m.End, m.Label, m.Class})
}

// UnmarshalJSON never fails on a JSON value: a malformed entry is kept as
// sent and ignored by Marks.
func (m *Mark) UnmarshalJSON(b []byte) error {
	*m = Mark{}
	var obj map[string]any
	if err := json.Unmarshal(b, &obj); err != nil || obj == nil {
		m.raw, m.bad = append(json.RawMessage(nil), b...), true
		return nil
	}
	id, okI := obj["id"].(string)
	start, okS := integer(obj["start"])
	end, okE := integer(obj["end"])
	label, okL := obj["label"].(string)
	class, okC := obj["class"].(string)
	if _, has := obj["class"]; !has {
		okC = true
	}
	m.ID, m.Start, m.End, m.Label, m.Class = id, start, end, label, class
	m.bad = !okI || !okS || !okE || !okL || !okC
	if m.bad {
		m.raw = append(json.RawMessage(nil), b...)
	}
	return nil
}

// MarkList is a block's marks. A value that is not a list reads as absent
// (spec 3.1).
type MarkList []Mark

// UnmarshalJSON reads a list, or nothing for any other JSON value.
func (l *MarkList) UnmarshalJSON(b []byte) error {
	var list []Mark
	if json.Unmarshal(b, &list) != nil {
		list = nil
	}
	*l = list
	return nil
}

func integer(v any) (int, bool) {
	f, ok := v.(float64)
	if !ok || f != math.Trunc(f) || math.Abs(f) > 1<<53 {
		return 0, false
	}
	return int(f), true
}

// Marks returns the marks a client keeps for b, in order (spec 3.1). It
// returns nil when b's text prop is absent or not a string.
func Marks(b *Block) []Mark {
	text, ok := b.Props["text"].(string)
	if !ok || len(b.Marks) == 0 {
		return nil
	}
	n := utf8.RuneCountInString(text)
	var out []Mark
	for i, m := range b.Marks {
		if i == MaxMarks {
			break
		}
		l := utf8.RuneCountInString(m.Label)
		if m.bad || m.ID == "" || m.Start < 0 || m.End <= m.Start || m.End > n || l < 1 || l > MaxMarkLabel {
			continue
		}
		out = append(out, Mark{ID: m.ID, Start: m.Start, End: m.End, Label: m.Label, Class: m.Class})
	}
	return out
}

// markIDs returns the ids that count for duplicate_id: every entry's id
// that is a non-empty string, kept or not (spec 3.1, 12).
func markIDs(b *Block) []string {
	var out []string
	for _, m := range b.Marks {
		if m.ID != "" {
			out = append(out, m.ID)
		}
	}
	return out
}

// IsQuote reports whether a is a quote gesture action (spec 6.4).
func IsQuote(a *Action) bool {
	return a.Scope.Level == LevelGesture && a.Scope.Gesture == GestureQuote
}

// QuoteProblem checks the values of a quote submit (spec 6.4): none at
// all, or a string quote of 1 to MaxQuote code points with string prefix
// and suffix of at most MaxContext. Other names are the type's to define.
// It returns the JSON pointer of the first bad value, or "".
func QuoteProblem(values map[string]any) string {
	if len(values) == 0 {
		return ""
	}
	q, ok := values["quote"].(string)
	if n := utf8.RuneCountInString(q); !ok || n < 1 || n > MaxQuote {
		return "/values/quote"
	}
	for _, name := range []string{"prefix", "suffix"} {
		v, present := values[name]
		if !present {
			continue
		}
		s, ok := v.(string)
		if !ok || utf8.RuneCountInString(s) > MaxContext {
			return "/values/" + name
		}
	}
	return ""
}
