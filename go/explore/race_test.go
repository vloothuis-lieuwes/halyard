package explore

import (
	"context"
	"errors"
	"sync"
	"testing"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
)

type raceClient struct {
	session.Client
	send func(context.Context, *h.Submit) (*h.Outcome, error)
}

func (c raceClient) Submit(ctx context.Context, s *h.Submit) (*h.Outcome, error) {
	return c.send(ctx, s)
}

func TestCheckRace(t *testing.T) {
	for _, lose := range []bool{false, true} {
		var lock sync.Mutex
		var facts map[string]string
		var barrier sync.WaitGroup
		round := 0
		client := raceClient{send: func(ctx context.Context, s *h.Submit) (*h.Outcome, error) {
			if round == 3 {
				barrier.Done()
				barrier.Wait()
			}
			lock.Lock()
			defer lock.Unlock()
			if !lose || round != 3 || s.Subject != "A" {
				facts[s.Subject] = "saved"
			}
			facts["last"] = s.Subject
			return &h.Outcome{Outcome: h.Stored}, nil
		}}
		c := Config{Write: true, Clients: []session.Client{client, client}, Reset: func(context.Context) error {
			round++
			facts = map[string]string{}
			if round == 3 {
				barrier.Add(2)
			}
			return nil
		}}
		prepare := func(context.Context) ([2]h.Submit, error) { return [2]h.Submit{{Subject: "A"}, {Subject: "B"}}, nil }
		read := func(context.Context) (map[string]string, error) { return facts, nil }
		runs, err := c.CheckRace(t.Context(), prepare, read)
		if runs[0].Facts["last"] != "B" || runs[1].Facts["last"] != "A" || (lose && !errors.Is(err, ErrDifference)) || (!lose && err != nil) {
			t.Fatal(lose, runs, err)
		}
		c.Write = false
		if _, err := c.CheckRace(t.Context(), prepare, read); err == nil || round != 3 {
			t.Fatal("write guard")
		}
	}
}
