// Package journey describes a portable Halyard client transcript.
package journey

import h "github.com/vloothuis-lieuwes/halyard/go"

// Step identifies an offered action or a client operation (back, menu, refresh, stream).
// Actor is zero based. Change names the one input of an autosave.
type Step struct {
	Actor    int            `json:"actor,omitempty"`
	Op       string         `json:"op,omitempty"`
	Action   string         `json:"action,omitempty"`
	Subject  string         `json:"subject,omitempty"`
	Subjects []string       `json:"subjects,omitempty"`
	Target   string         `json:"target,omitempty"`
	Field    string         `json:"field,omitempty"`
	Change   string         `json:"change,omitempty"`
	Lookup   string         `json:"lookup,omitempty"` // stop at a failed relation lookup
	Values   h.SubmitValues `json:"values,omitempty"`
	// Recorded observations guard replay and rebind generated identities.
	From   string `json:"from,omitempty"`
	Result string `json:"result,omitempty"`
	Focus  string `json:"focus,omitempty"`
	Choice string `json:"choice,omitempty"`
	To     string `json:"to,omitempty"`
}

// Journey is the portable transcript of completed interactions. Treat it as
// sensitive fixture data. Decimal seeds survive JSON readers using doubles.
type Journey struct {
	Version int           `json:"version"`
	Seed    string        `json:"seed"`
	Home    string        `json:"home"`
	Start   string        `json:"start"`
	Menu    string        `json:"menu,omitempty"`
	Events  []Interaction `json:"events"`
}

type Interaction struct {
	Step    Step       `json:"step"`
	Before  *h.Page    `json:"before"`
	Submit  *h.Submit  `json:"submit,omitempty"`
	Outcome *h.Outcome `json:"outcome,omitempty"`
	Stack   []h.Screen `json:"stack"`
	After   *h.Page    `json:"after"`
}

// Observe records the outcome fields used to guard replay.
func (s *Step) Observe(out *h.Outcome) {
	s.Result, s.Focus, s.Choice, s.To = "navigate", "", "", ""
	if out == nil {
		return
	}
	s.Result, s.Focus, s.To = out.Outcome, out.Focus, out.To
	if out.Choice != nil {
		s.Choice = out.Choice.Value
	}
	for _, pr := range out.Refused {
		s.Result += "/" + pr.Code
	}
}
