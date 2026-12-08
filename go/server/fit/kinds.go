package fit

import (
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// FitKinds returns p without the actions of a vocabulary kind that caps do
// not hold (spec 18.3). It returns p itself when nothing is left out;
// otherwise a shallow copy.
func FitKinds(p *halyard.Page, caps manifest.Caps) *halyard.Page {
	if p == nil {
		return p
	}
	keep := func(a *halyard.Action) bool { return !halyard.IsVocabularyKind(a.Kind) || caps.Has(a.Kind) }
	n := 0
	for i := range p.Actions {
		if keep(&p.Actions[i]) {
			n++
		}
	}
	if n == len(p.Actions) {
		return p
	}
	c := *p
	c.Actions = make([]halyard.Action, 0, n)
	for i := range p.Actions {
		if keep(&p.Actions[i]) {
			c.Actions = append(c.Actions, p.Actions[i])
		}
	}
	return &c
}

// FitFrame applies FitKinds to a page frame. f is not changed.
func FitFrame(f *halyard.Frame, caps manifest.Caps) *halyard.Frame {
	if f == nil || f.Page == nil {
		return f
	}
	p := FitKinds(f.Page, caps)
	if p == f.Page {
		return f
	}
	c := *f
	c.Page = p
	return &c
}
