package halyard

import (
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"
)

// Bounds of page facts (spec 2.2, 17). A server sends at most FactsBudget
// facts and at most FactsBudgetText code points of label and value summed
// over all facts. A client keeps at most MaxFacts facts and cuts each label
// and value to MaxFactText code points.
const (
	FactsBudget     = 4
	FactsBudgetText = 120
	MaxFacts        = 8
	MaxFactText     = 256
)

// Tone is the state a value is in, for emphasis (spec 17).
type Tone string

// The values of the enum tone (spec 17). An unknown tone reads as
// ToneNeutral.
const (
	ToneNeutral Tone = "neutral"
	ToneInfo    Tone = "info"
	ToneActive  Tone = "active"
	ToneWaiting Tone = "waiting"
	ToneSuccess Tone = "success"
	ToneWarning Tone = "warning"
	ToneDanger  Tone = "danger"
)

// Fact is one short fact about a page, shown with its title (spec 2.2,
// 17): a halyard.field without field, plus Tone and Action.
type Fact struct {
	Label string `json:"label"`
	// Value states the fact on its own. It is never empty.
	Value    string `json:"value"`
	Kind     string `json:"kind,omitempty"`
	Raw      string `json:"raw,omitempty"`
	Currency string `json:"currency,omitempty"`
	// Tone empty means ToneNeutral.
	Tone Tone `json:"tone,omitempty"`
	// Action is the id of a page action of scope level page that the fact
	// runs. Empty: none.
	Action string `json:"action,omitempty"`
	// raw is the entry as sent when it is not a well-formed fact, so that
	// it is written back unchanged and decoded with its problems.
	raw json.RawMessage
	// src is the entry as received, and read the fields it set, so that
	// Source can tell whether the fact changed since.
	src  json.RawMessage
	read factWire
}

func (f Fact) wire() factWire {
	return factWire{f.Label, f.Value, f.Kind, f.Raw, f.Currency, f.Tone, f.Action}
}

// Source returns the entry as received when f was decoded from JSON and has
// not changed since, else nil. A reader decodes it rather than f, since
// marshalling f drops members such as an empty tone.
func (f Fact) Source() json.RawMessage {
	if f.raw != nil {
		return f.raw
	}
	if f.src == nil || f.wire() != f.read {
		return nil
	}
	return f.src
}

type factWire struct {
	Label    string `json:"label"`
	Value    string `json:"value"`
	Kind     string `json:"kind,omitempty"`
	Raw      string `json:"raw,omitempty"`
	Currency string `json:"currency,omitempty"`
	Tone     Tone   `json:"tone,omitempty"`
	Action   string `json:"action,omitempty"`
}

// MarshalJSON writes the fact, or the entry as sent when it was malformed.
func (f Fact) MarshalJSON() ([]byte, error) {
	if f.raw != nil {
		return f.raw, nil
	}
	return json.Marshal(f.wire())
}

// UnmarshalJSON never fails on a JSON value: an entry that is not an
// object, lacks label or value, or has a member of the wrong JSON type is
// kept as sent. page.Facts reports and drops it (spec 19).
func (f *Fact) UnmarshalJSON(b []byte) error {
	*f = Fact{}
	var obj map[string]any
	if err := json.Unmarshal(b, &obj); err != nil || obj == nil {
		f.raw = append(json.RawMessage(nil), b...)
		return nil
	}
	good := true
	str := func(key string, required bool) string {
		v, has := obj[key]
		s, ok := v.(string)
		if (has && !ok) || (!has && required) {
			good = false
		}
		return s
	}
	f.Label, f.Value = str("label", true), str("value", true)
	f.Kind, f.Raw, f.Currency = str("kind", false), str("raw", false), str("currency", false)
	f.Tone, f.Action = Tone(str("tone", false)), str("action", false)
	if !good {
		f.raw = append(json.RawMessage(nil), b...)
		return nil
	}
	f.src, f.read = append(json.RawMessage(nil), b...), f.wire()
	return nil
}

// FactList is a page's facts. A value that is not a list reads as absent.
type FactList []Fact

// UnmarshalJSON reads a list, or nothing for any other JSON value.
func (l *FactList) UnmarshalJSON(b []byte) error {
	var list []Fact
	if json.Unmarshal(b, &list) != nil {
		list = nil
	}
	*l = list
	return nil
}

// ErrFactsBudget means a page has more facts, or longer ones, than a
// server may send (spec 17). A page builder refuses such a page.
var ErrFactsBudget = errors.New("halyard: page facts over budget")

// CheckFactsBudget returns an error wrapping ErrFactsBudget when facts
// holds more than FactsBudget facts, or more than FactsBudgetText code
// points of label and value summed (spec 17).
func CheckFactsBudget(facts []Fact) error {
	if len(facts) > FactsBudget {
		return fmt.Errorf("%w: %d facts, at most %d", ErrFactsBudget, len(facts), FactsBudget)
	}
	if n := FactsText(facts); n > FactsBudgetText {
		return fmt.Errorf("%w: %d code points, at most %d", ErrFactsBudget, n, FactsBudgetText)
	}
	return nil
}

// FactsText returns the number of code points of label and value summed
// over facts.
func FactsText(facts []Fact) int {
	n := 0
	for _, f := range facts {
		n += utf8.RuneCountInString(f.Label) + utf8.RuneCountInString(f.Value)
	}
	return n
}

// CleanFactText prepares a fact's label or value for display (spec 2.2):
// it replaces control characters and bidi controls with spaces, as for
// notices (7.3), and cuts the text to MaxFactText code points. cut reports
// whether it cut.
func CleanFactText(s string) (clean string, cut bool) {
	return cleanText(s, MaxFactText)
}
