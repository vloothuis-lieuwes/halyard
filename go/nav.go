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

// Navigate returns the stack after n, without changing stack (spec 10.1).
// home is the shell's home path. A navigation with a path a client may not
// follow leaves the stack as it is.
func Navigate(stack []Screen, n Nav, home string) []Screen {
	out := append([]Screen{}, stack...)
	if n.To != "" && !ValidPath(n.To) || n.Dismiss && n.Until != "" && !ValidPath(n.Until) {
		return out
	}
	if n.Dismiss {
		out = dismiss(out, n.Until)
		if len(out) == 0 {
			out = append(out, Screen{Path: home})
		}
	}
	if n.To == "" {
		return out
	}
	last := len(out) - 1
	switch n.Intent {
	case IntentTask:
		out = append(out, Screen{Path: n.To, Intent: IntentTask})
	case IntentReplace:
		if last < 0 {
			return append(out, Screen{Path: n.To})
		}
		out[last].Path = n.To
	default:
		if last < 0 || out[last].Path != n.To {
			out = append(out, Screen{Path: n.To})
		}
	}
	return out
}

func dismiss(s []Screen, until string) []Screen {
	if len(s) == 0 {
		return s
	}
	if until == "" {
		return s[:len(s)-1]
	}
	for i := len(s) - 2; i >= 0; i-- {
		if s[i].Path == until {
			return s[:i+1]
		}
	}
	s[len(s)-1] = Screen{Path: until}
	return s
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

// NavFallbackOutcome returns o as a server sends it to a client whose caps
// lack NavCap (spec 10.1): a dismiss with until and no to opens until, and
// intent, dismiss and until are removed. o is not changed.
func NavFallbackOutcome(o *Outcome) *Outcome {
	if o == nil || o.Intent == "" && !o.Dismiss && o.Until == "" {
		return o
	}
	c := *o
	if c.Dismiss && c.To == "" {
		c.To = c.Until
	}
	c.Intent, c.Dismiss, c.Until = "", false, ""
	return &c
}

// NavFallbackAction returns a as a server sends it to a client whose caps
// lack NavCap (spec 10.1), or nil when the action must be left out. An
// action of kind dismiss becomes kind open with its to, else its until;
// without either it is left out. intent and until are removed. a is not
// changed.
func NavFallbackAction(a *Action) *Action {
	if a.Kind != KindDismiss && a.Intent == "" && a.Until == "" {
		return a
	}
	c := *a
	if c.Kind == KindDismiss {
		if c.To == "" {
			c.To = c.Until
		}
		if c.To == "" {
			return nil
		}
		c.Kind = KindOpen
		c.Prefetch = ""
	}
	c.Intent, c.Until = "", ""
	return &c
}

// NavFallbackPage returns p with NavFallbackAction applied to every action.
// It returns p itself when no action changes; otherwise a shallow copy.
func NavFallbackPage(p *Page) *Page {
	if p == nil {
		return p
	}
	changed := false
	acts := make([]Action, 0, len(p.Actions))
	for i := range p.Actions {
		a := NavFallbackAction(&p.Actions[i])
		if a != &p.Actions[i] {
			changed = true
		}
		if a != nil {
			acts = append(acts, *a)
		}
	}
	if !changed {
		return p
	}
	c := *p
	c.Actions = acts
	return &c
}

// NavFallbackFrame applies NavFallbackPage to a page frame. f is not
// changed.
func NavFallbackFrame(f *Frame) *Frame {
	if f == nil || f.Page == nil {
		return f
	}
	p := NavFallbackPage(f.Page)
	if p == f.Page {
		return f
	}
	c := *f
	c.Page = p
	return &c
}

// ValidNavKey reports whether k is a navigation key: one character from
// a-z or 0-9 (spec 10.4).
func ValidNavKey(k string) bool {
	return len(k) == 1 && (k[0] >= 'a' && k[0] <= 'z' || k[0] >= '0' && k[0] <= '9')
}

// NavKeys returns the usable navigation keys of a shell, from key to path
// (spec 10.4). A key that is not valid, or that an earlier entry carries,
// is ignored.
func NavKeys(s *Shell) map[string]string {
	out := map[string]string{}
	if s == nil {
		return out
	}
	for _, n := range s.Nav {
		if _, seen := out[n.Key]; ValidNavKey(n.Key) && !seen {
			out[n.Key] = n.Path
		}
	}
	return out
}
