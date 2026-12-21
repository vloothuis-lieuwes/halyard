package explore

import (
	"context"
	"sync/atomic"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
)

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

// Only the submit queue uses this wrapper. Application property reads and
// lookups cannot be mistaken for a performed action.
type capture struct {
	session.Client
	sent atomic.Pointer[h.Submit]
}

func (c *capture) Submit(ctx context.Context, s *h.Submit) (*h.Outcome, error) {
	copy := *s
	c.sent.Store(&copy)
	return c.Client.Submit(ctx, s)
}
