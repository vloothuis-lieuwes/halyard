package explore

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
)

func TestRecovery(t *testing.T) {
	count := 0
	f := fixture{page: func(path string) *h.Page { return pageAt(path, pageAction("write", h.KindSubmit, "")) }, submit: func(*h.Submit) *h.Outcome { count++; return &h.Outcome{Outcome: h.Stored} }}
	c := config(f)
	c.Write = true
	c.Reset = func(context.Context) error { count = 0; return nil }
	read := func(context.Context, session.Client) (map[string]string, error) {
		return map[string]string{"count": strconv.Itoa(count)}, nil
	}
	for _, fault := range []Fault{{DropRequest: true}, {LoseReply: true}, {Timeout: true}, {Delay: time.Millisecond}, {Duplicate: true}} {
		err := c.CheckRecovery(t.Context(), Step{Action: "write"}, fault, read)
		if fault.Duplicate && !errors.Is(err, ErrDifference) || !fault.Duplicate && err != nil {
			t.Fatal(fault, err)
		}
	}
	c.Write = false
	if err := c.CheckRecovery(t.Context(), Step{Action: "write"}, Fault{Duplicate: true}, read); err == nil {
		t.Fatal("bypassed write guard")
	}
}

func TestDuplicateRequiresFirstDelivery(t *testing.T) {
	count, attempt := 0, 0
	f := fixture{page: func(path string) *h.Page { return pageAt(path, pageAction("write", h.KindSubmit, "")) }, submit: func(*h.Submit) *h.Outcome {
		if attempt == 2 {
			return &h.Outcome{Outcome: h.Refused, Refused: []h.Problem{{Code: h.CodeStale}}}
		}
		count++
		return &h.Outcome{Outcome: h.Stored}
	}}
	c := config(f)
	c.Write = true
	c.Reset = func(context.Context) error { attempt++; count = 0; return nil }
	read := func(context.Context, session.Client) (map[string]string, error) {
		return map[string]string{"count": strconv.Itoa(count)}, nil
	}
	err := c.CheckRecovery(t.Context(), Step{Action: "write"}, Fault{Duplicate: true}, read)
	if !errors.Is(err, ErrDiverged) {
		t.Fatal(err)
	}
}
