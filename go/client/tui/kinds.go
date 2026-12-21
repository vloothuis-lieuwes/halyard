package tui

import (
	"encoding/json"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// ActionItem is what the code of a vocabulary action kind gets when the
// user activates an action (spec 6.1.3).
//
// Props come as the server sent them, not cleaned for the terminal.
type ActionItem[P any] struct {
	Props P
	// Subject is the block, markup or mark id, the page's subject for a
	// page action, or "".
	Subject string
	// Field is the field key of a field action.
	Field string
	// Notice shows text in the status line, cleaned. Call it only before
	// the code returns, not from its command.
	Notice func(text string)
	// Save fetches path, a path under the server base, with the user's
	// credentials and saves it to a file the user names; name is the
	// suggested file name (spec 6.1.3). It is the only way a kind reaches
	// the server. The client says when it cannot download.
	Save func(path, name string) tea.Cmd
}

// kindEnv is what the client gives the code of a vocabulary kind.
type kindEnv struct {
	notice func(string)
	save   func(path, name string) tea.Cmd
}

type actionReg struct {
	offers func(props map[string]any) bool
	run    func(props map[string]any, subject, field string, env kindEnv) tea.Cmd
}

// Action runs actions of vocabulary kind name with run, on this client only
// (spec 6.1.3). decode is the generated decoder of the kind. The app calls
// run only when the user activates the action's own control, never for a
// `key` or anything the server sends (spec 6.1.4). Where run writes the
// clipboard, it shows what it wrote with [ActionItem.Notice]. offers, when
// not nil, says whether the client has something to do for the props; an
// action without is not offered.
func Action[P any](r *Renderers, name string, decode func(map[string]any) (P, []manifest.Problem, bool), offers func(P) bool, run func(ActionItem[P]) tea.Cmd) {
	r.actions[r.mustKnow(manifest.KindAction, name)] = actionReg{
		offers: func(props map[string]any) bool {
			p, _, ok := decode(props)
			return ok && (offers == nil || offers(p))
		},
		run: func(props map[string]any, subject, field string, env kindEnv) tea.Cmd {
			p, _, ok := decode(props)
			if !ok {
				return nil
			}
			return run(ActionItem[P]{Props: p, Subject: subject, Field: field, Notice: env.notice, Save: env.save})
		},
	}
}

// kinds are the vocabulary action kinds the client runs, for a resolver.
func (r *Renderers) kinds() action.Kinds {
	names := make([]string, 0, len(r.actions))
	for n := range r.actions {
		names = append(names, n)
	}
	caps, err := manifest.NewCaps(names...)
	if err != nil {
		panic(fmt.Sprintf("tui: caps: %v", err))
	}
	return action.Kinds{Catalog: r.cat, Caps: caps, Offers: func(a *halyard.Action) (ok bool) {
		defer func() {
			if recover() != nil {
				ok = false
				r.log.Error("action kind panicked", "kind", Line(a.Kind))
			}
		}()
		return r.actions[a.Kind].offers(a.Props)
	}}
}

// settleDelay is how long an action of a vocabulary kind waits after it
// appeared or its kind or props changed (spec 6.1.4).
var settleDelay = 500 * time.Millisecond

// settledAt says since when an action has its kind and props.
type settledAt struct {
	sig string
	at  time.Time
}

// noteKinds records since when each action of a vocabulary kind on pv is
// as it is, so a live update cannot put another effect under the key.
func (pv *pageView) noteKinds(now time.Time) {
	seen := map[string]settledAt{}
	for i := range pv.snap.Page.Actions {
		a := &pv.snap.Page.Actions[i]
		if !halyard.IsVocabularyKind(a.Kind) {
			continue
		}
		b, _ := json.Marshal(a.Props)
		e := settledAt{sig: a.Kind + "\x00" + string(b), at: now}
		if old, ok := pv.kindsSeen[a.ID]; ok && old.sig == e.sig {
			e = old
		}
		seen[a.ID] = e
	}
	pv.kindsSeen = seen
}

// runKind runs action a of a vocabulary kind on subject (spec 6.1.3).
func (m *model) runKind(pv *pageView, a *halyard.Action, subject string) (cmd tea.Cmd) {
	raw := rawAction(pv, a)
	seen, here := pv.kindsSeen[raw.ID]
	if _, ok := m.r.kinds().Props(raw); !ok || !here {
		m.setError(T("This action is not available here."))
		return nil
	}
	if time.Since(seen.at) < settleDelay {
		m.setInfo(fmt.Sprintf(T("%s just appeared under this key; press it again to run it."), a.Label))
		return nil
	}
	defer func() {
		if recover() != nil {
			cmd = nil
			m.r.log.Error("action kind panicked", "kind", Line(raw.Kind))
		}
	}()
	return m.r.actions[raw.Kind].run(raw.Props, subject, raw.Scope.Field, kindEnv{
		notice: func(text string) { m.setInfo(Line(clip(text, 1024))) },
		save:   m.save,
	})
}
