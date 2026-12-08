package halyard

import (
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// Core action kinds (spec 6.1.1). KindDismiss is gated by NavCap.
const (
	KindOpen    = "open"
	KindSubmit  = "submit"
	KindDismiss = "dismiss"
)

// IsVocabularyKind reports whether kind is read as a vocabulary kind: it is
// a type name (spec 6.1.1).
func IsVocabularyKind(kind string) bool { return manifest.IsTypeName(kind) }

var coreWordPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// IsCoreWord reports whether kind is read as a core action kind: it matches
// [a-z][a-z0-9-]* (spec 6.1.1). It may still be a word the core does not
// define.
func IsCoreWord(kind string) bool { return coreWordPattern.MatchString(kind) }

// MarshalJSON writes the action. For libraries v0.2 it also writes
// "submit": true on an action of kind submit, so that v0.1 readers still
// see the submit (spec 6.1). Readers ignore that member.
func (a Action) MarshalJSON() ([]byte, error) {
	type plain Action
	if a.Kind != KindSubmit {
		return json.Marshal(plain(a))
	}
	return json.Marshal(struct {
		plain
		Submit bool `json:"submit"`
	}{plain(a), true})
}

// Kinds says which vocabulary action kinds a client runs: those in its caps
// that its catalog declares as action kinds (spec 6.1.1, 6.1.3). The zero
// value runs none.
type Kinds struct {
	Catalog *manifest.Catalog
	Caps    manifest.Caps
}

// Props decodes the props of an action of a vocabulary kind. ok is false
// when the client does not run the kind or the props fail to decode; such
// an action is not offered.
func (k Kinds) Props(a *Action) (props map[string]any, ok bool) {
	if k.Catalog == nil || !IsVocabularyKind(a.Kind) || !k.Caps.Has(a.Kind) {
		return nil, false
	}
	r, found := k.Catalog.Decode(manifest.KindAction, a.Kind, map[string]any(a.Props))
	if !found || !r.OK {
		return nil, false
	}
	return r.Value, true
}

// runs reports whether a client with these kinds offers a at its level:
// open needs to, submit and dismiss always run, a vocabulary kind runs as
// Props says, and anything else never runs. A gesture action runs only
// with kind open or submit, and a quote gesture only with submit (spec
// 6.4).
func (k Kinds) runs(a *Action) bool {
	if a.Scope.Level == LevelGesture && a.Scope.Gesture == GestureQuote && a.Kind != KindSubmit {
		return false
	}
	switch a.Kind {
	case KindOpen:
		return a.To != ""
	case KindSubmit:
		return true
	case KindDismiss:
		return a.Scope.Level != LevelGesture
	}
	if a.Scope.Level == LevelGesture {
		return false
	}
	_, ok := k.Props(a)
	return ok
}

// KindProblems returns the strict-check problems of a's kind and members
// (spec 6.1, manifest.md 4.4), without its vocabulary props: a missing or
// unknown kind, a member on the wrong kind, open without to, and a gesture
// of a kind other than open or submit.
func KindProblems(a *Action) []string {
	at := "action " + a.ID + ": "
	var out []string
	vocab := IsVocabularyKind(a.Kind)
	switch {
	case a.Kind == "":
		return []string{at + "no kind"}
	case vocab:
	case !IsCoreWord(a.Kind):
		return []string{fmt.Sprintf("%sbad kind %q", at, a.Kind)}
	case a.Kind != KindOpen && a.Kind != KindSubmit && a.Kind != KindDismiss:
		return []string{fmt.Sprintf("%sunknown kind %q", at, a.Kind)}
	}
	if a.Kind == KindOpen && a.To == "" {
		out = append(out, at+"kind open without to")
	}
	if a.Scope.Level == LevelGesture && a.Kind != KindOpen && a.Kind != KindSubmit {
		out = append(out, fmt.Sprintf("%sa gesture of kind %q", at, a.Kind))
	}
	if a.Scope.Level == LevelGesture && a.Scope.Gesture == GestureQuote && a.Kind == KindOpen {
		out = append(out, at+"a quote gesture of kind open")
	}
	wrong := func(member string, set bool, kinds ...string) {
		if !set {
			return
		}
		for _, k := range kinds {
			if a.Kind == k {
				return
			}
		}
		out = append(out, fmt.Sprintf("%s%s does not belong to kind %q", at, member, a.Kind))
	}
	wrong("to", a.To != "", KindOpen, KindDismiss)
	wrong("confirm", a.Confirm != "", KindSubmit)
	wrong("touches", len(a.Touches) > 0, KindSubmit)
	wrong("optimistic", a.Optimistic != "", KindSubmit)
	wrong("order", a.Order != "", KindSubmit)
	wrong("many", a.Many, KindSubmit)
	wrong("intent", a.Intent != "", KindOpen, KindDismiss)
	wrong("until", a.Until != "", KindDismiss)
	wrong("region", a.Region != "", KindOpen)
	wrong("prefetch", a.Prefetch != "", KindOpen)
	if vocab && a.Key != "" {
		out = append(out, at+"key does not apply to a vocabulary kind")
	}
	return out
}

// FitKinds returns p without the actions of a vocabulary kind that caps do
// not hold (spec 18.3). It returns p itself when nothing is left out;
// otherwise a shallow copy.
func FitKinds(p *Page, caps manifest.Caps) *Page {
	if p == nil {
		return p
	}
	keep := func(a *Action) bool { return !IsVocabularyKind(a.Kind) || caps.Has(a.Kind) }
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
	c.Actions = make([]Action, 0, n)
	for i := range p.Actions {
		if keep(&p.Actions[i]) {
			c.Actions = append(c.Actions, p.Actions[i])
		}
	}
	return &c
}

// FitFrame applies FitKinds to a page frame. f is not changed.
func FitFrame(f *Frame, caps manifest.Caps) *Frame {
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
