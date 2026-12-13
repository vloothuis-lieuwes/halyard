package action

import (
	"fmt"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// Kinds says which vocabulary action kinds a client runs: those in its caps
// that its catalog declares as action kinds (spec 6.1.1, 6.1.3). The zero
// value runs none.
type Kinds struct {
	Catalog *manifest.Catalog
	Caps    manifest.Caps
	// Offers reports whether the client has something to do for an action
	// whose props decode (spec 6.1.3). Nil: it always has.
	Offers func(a *halyard.Action) bool
}

// Props decodes the props of an action of a vocabulary kind. ok is false
// when the client does not run the kind, the props fail to decode or the
// client has nothing to do for them; such an action is not offered.
func (k Kinds) Props(a *halyard.Action) (props map[string]any, ok bool) {
	if k.Catalog == nil || !halyard.IsVocabularyKind(a.Kind) || !k.Caps.Has(a.Kind) {
		return nil, false
	}
	r, found := k.Catalog.Decode(manifest.KindAction, a.Kind, map[string]any(a.Props))
	if !found || !r.OK || k.Offers != nil && !k.Offers(a) {
		return nil, false
	}
	return r.Value, true
}

// runs reports whether a client with these kinds offers a at its level:
// open needs to, submit and dismiss always run, a vocabulary kind runs as
// Props says, and anything else never runs. A gesture action runs only
// with kind open or submit, and a quote gesture only with submit (spec
// 6.4).
func (k Kinds) runs(a *halyard.Action) bool {
	if a.Scope.Level == halyard.LevelGesture && a.Scope.Gesture == halyard.GestureQuote && a.Kind != halyard.KindSubmit {
		return false
	}
	switch a.Kind {
	case halyard.KindOpen:
		return a.To != ""
	case halyard.KindSubmit:
		return true
	case halyard.KindDismiss:
		return a.Scope.Level != halyard.LevelGesture
	}
	if a.Scope.Level == halyard.LevelGesture {
		return false
	}
	_, ok := k.Props(a)
	return ok
}

// KindProblems returns the strict-check problems of a's kind and members
// (spec 6.1, manifest.md 4.4), without its vocabulary props: a missing or
// unknown kind, a member on the wrong kind, open without to, and a gesture
// of a kind other than open or submit.
func KindProblems(a *halyard.Action) []string {
	at := "action " + a.ID + ": "
	var out []string
	vocab := halyard.IsVocabularyKind(a.Kind)
	switch {
	case a.Kind == "":
		return []string{at + "no kind"}
	case vocab:
	case !halyard.IsCoreWord(a.Kind):
		return []string{fmt.Sprintf("%sbad kind %q", at, a.Kind)}
	case a.Kind != halyard.KindOpen && a.Kind != halyard.KindSubmit && a.Kind != halyard.KindDismiss:
		return []string{fmt.Sprintf("%sunknown kind %q", at, a.Kind)}
	}
	if a.Kind == halyard.KindOpen && a.To == "" {
		out = append(out, at+"kind open without to")
	}
	if a.Scope.Level == halyard.LevelGesture && a.Kind != halyard.KindOpen && a.Kind != halyard.KindSubmit {
		out = append(out, fmt.Sprintf("%sa gesture of kind %q", at, a.Kind))
	}
	if a.Scope.Level == halyard.LevelGesture && a.Scope.Gesture == halyard.GestureQuote && a.Kind == halyard.KindOpen {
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
	wrong("to", a.To != "", halyard.KindOpen, halyard.KindDismiss)
	wrong("confirm", a.Confirm != "", halyard.KindSubmit)
	wrong("touches", len(a.Touches) > 0, halyard.KindSubmit)
	wrong("optimistic", a.Optimistic != "", halyard.KindSubmit)
	wrong("order", a.Order != "", halyard.KindSubmit)
	wrong("many", a.Many, halyard.KindSubmit)
	wrong("form", a.Form != "", halyard.KindSubmit, halyard.KindOpen)
	wrong("intent", a.Intent != "", halyard.KindOpen, halyard.KindDismiss)
	wrong("until", a.Until != "", halyard.KindDismiss)
	wrong("region", a.Region != "", halyard.KindOpen)
	wrong("prefetch", a.Prefetch != "", halyard.KindOpen)
	if vocab && a.Key != "" {
		out = append(out, at+"key does not apply to a vocabulary kind")
	}
	return out
}
