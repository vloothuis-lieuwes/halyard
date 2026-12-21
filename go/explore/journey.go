package explore

import (
	"context"
	"sync/atomic"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/journey"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
)

type Journey = journey.Journey
type Interaction = journey.Interaction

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
