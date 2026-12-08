package halyard

import (
	"encoding/json"
	"strings"
)

// NavCap is the caps name of a client that follows navigation (spec 10.1).
const NavCap = "nav@1"

// Intents (spec 10.1). An absent or unknown intent is IntentDrill.
const (
	IntentDrill   = "drill"
	IntentTask    = "task"
	IntentReplace = "replace"
)

// MaxStack is the most stack entries a client sends and a server uses.
const MaxStack = 32

// Screen is one entry of a client's stack (spec 10.1).
type Screen struct {
	Path   string `json:"path"`
	Intent string `json:"intent,omitempty"`
}

// Stack is the stack a client sends with a submit. It is a hint: a stack
// that does not decode reads as empty, and the submit is still handled.
type Stack []Screen

// UnmarshalJSON reads a list of screens, or nothing when b is not one.
func (s *Stack) UnmarshalJSON(b []byte) error {
	var l []Screen
	if json.Unmarshal(b, &l) != nil {
		*s = nil
		return nil
	}
	*s = l
	return nil
}

// Nav is the navigation of an action or an outcome (spec 10.1).
type Nav struct {
	To      string `json:"to,omitempty"`
	Intent  string `json:"intent,omitempty"`
	Dismiss bool   `json:"dismiss,omitempty"`
	Until   string `json:"until,omitempty"`
}

// Nav returns the navigation of the outcome. A refused outcome has none.
func (o *Outcome) Nav() Nav {
	if o.Outcome != Stored {
		return Nav{}
	}
	return Nav{To: o.To, Intent: o.Intent, Dismiss: o.Dismiss, Until: o.Until}
}

// ValidPath reports whether a client may follow p: it starts with "/", not
// with "//" or "/\", and holds no ASCII control character (spec 10.1).
// Browsers drop tabs and line breaks from a URL, so "/\t/x" would become
// "//x".
func ValidPath(p string) bool {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.HasPrefix(p, `/\`) {
		return false
	}
	for i := 0; i < len(p); i++ {
		if p[i] < 0x20 || p[i] == 0x7f {
			return false
		}
	}
	return true
}

// Screens returns the stack of the submit as a server may use it (spec
// 10.1): at most the last MaxStack entries, with intents other than task
// read as drill. It is empty when the last entry is not the submit's path.
// The stack is a hint: never use it for authority or validation, and do
// not store or log it.
func (s *Submit) Screens() []Screen {
	n := len(s.Stack)
	if n == 0 || s.Stack[n-1].Path != s.Path {
		return nil
	}
	in := s.Stack[max(0, n-MaxStack):]
	out := make([]Screen, len(in))
	for i, e := range in {
		out[i] = Screen{Path: e.Path}
		if e.Intent == IntentTask {
			out[i].Intent = IntentTask
		}
	}
	return out
}

// ValidNavKey reports whether k is a navigation key: one character from
// a-z or 0-9 (spec 10.4).
func ValidNavKey(k string) bool {
	return len(k) == 1 && (k[0] >= 'a' && k[0] <= 'z' || k[0] >= '0' && k[0] <= '9')
}
