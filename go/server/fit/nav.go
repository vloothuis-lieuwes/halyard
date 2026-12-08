package fit

import halyard "github.com/vloothuis-lieuwes/halyard/go"

// NavFallbackOutcome returns o as a server sends it to a client whose caps
// lack NavCap (spec 10.1): a dismiss with until and no to opens until, and
// intent, dismiss and until are removed. o is not changed.
func NavFallbackOutcome(o *halyard.Outcome) *halyard.Outcome {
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
func NavFallbackAction(a *halyard.Action) *halyard.Action {
	if a.Kind != halyard.KindDismiss && a.Intent == "" && a.Until == "" {
		return a
	}
	c := *a
	if c.Kind == halyard.KindDismiss {
		if c.To == "" {
			c.To = c.Until
		}
		if c.To == "" {
			return nil
		}
		c.Kind = halyard.KindOpen
		c.Prefetch = ""
	}
	c.Intent, c.Until = "", ""
	return &c
}

// NavFallbackPage returns p with NavFallbackAction applied to every action.
// It returns p itself when no action changes; otherwise a shallow copy.
func NavFallbackPage(p *halyard.Page) *halyard.Page {
	if p == nil {
		return p
	}
	changed := false
	acts := make([]halyard.Action, 0, len(p.Actions))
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
func NavFallbackFrame(f *halyard.Frame) *halyard.Frame {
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
