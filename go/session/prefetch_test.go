package session

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
)

type fakePages struct {
	// answer gates each request: it returns when a value is sent.
	answer chan error
	asked  atomic.Int32
}

func (f *fakePages) page() *halyard.Page {
	return &halyard.Page{Halyard: halyard.Version, Path: "/a", Position: "p1", Blocks: []halyard.Block{}}
}

// Prefetch ignores ctx, so a cancelled request still answers late.
func (f *fakePages) Prefetch(context.Context, string) (*halyard.Page, error) {
	f.asked.Add(1)
	if err := <-f.answer; err != nil {
		return nil, err
	}
	return f.page(), nil
}

func (f *fakePages) Page(ctx context.Context, _ string) (*halyard.Page, error) {
	select {
	case err := <-f.answer:
		if err != nil {
			return nil, err
		}
		return f.page(), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (f *fakePages) Submit(context.Context, *halyard.Submit) (*halyard.Outcome, error) {
	return &halyard.Outcome{Outcome: halyard.Stored}, nil
}

func (f *fakePages) StreamOpened(context.Context, string, string, func(), func(*halyard.Frame) error) error {
	return client.ErrStatic
}

func TestPrefetcher(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakePages{answer: make(chan error)}
		q := NewQueue(f, QueueOptions{})
		p := NewPrefetcher(q, f)
		fetch := func(err error) {
			p.Prefetch("/a")
			f.answer <- err
			synctest.Wait()
		}
		fetch(nil)
		if p.Take("/a") == nil || p.Take("/a") != nil {
			t.Fatal("a held page is taken once")
		}
		fetch(nil)
		time.Sleep(HoldFor)
		if p.Take("/a") != nil {
			t.Fatal("held longer than 30 s")
		}
		// The 30 s start when the request is sent, not when it answers.
		p.Prefetch("/a")
		time.Sleep(HoldFor - time.Second)
		f.answer <- nil
		synctest.Wait()
		time.Sleep(time.Second)
		if p.Take("/a") != nil {
			t.Fatal("age counted from the answer")
		}
		fetch(nil)
		q.Invalidate()
		if p.Take("/a") != nil {
			t.Fatal("not dropped")
		}
		// A late answer after a drop is discarded.
		p.Prefetch("/a")
		synctest.Wait()
		p.Drop()
		f.answer <- nil
		synctest.Wait()
		if p.Take("/a") != nil {
			t.Fatal("late answer kept")
		}
		// A submit drops: sent and answered.
		fetch(nil)
		e, err := q.Add(Request{Submit: halyard.Submit{Path: "/a", Action: "x"}})
		if err != nil {
			t.Fatal(err)
		}
		e.Wait()
		if p.Take("/a") != nil {
			t.Fatal("kept over a submit")
		}
		// Requests in flight are limited.
		before := f.asked.Load()
		p.Prefetch("/a")
		p.Prefetch("/b")
		p.Prefetch("/c")
		synctest.Wait()
		if f.asked.Load()-before != 2 {
			t.Fatal("in flight", f.asked.Load()-before)
		}
		f.answer <- nil
		f.answer <- nil
		synctest.Wait()
		p.Drop()
		// After 429 the prefetcher waits for Retry-After.
		fetch(&client.ProblemError{Status: 429, RetryAfter: time.Minute})
		before = f.asked.Load()
		p.Prefetch("/a")
		time.Sleep(59 * time.Second)
		p.Prefetch("/a")
		synctest.Wait()
		if f.asked.Load() != before {
			t.Fatal("did not back off")
		}
		time.Sleep(time.Second)
		fetch(nil)
		if p.Take("/a") == nil {
			t.Fatal("did not resume")
		}
		p.Prefetch("//evil")
		p.Close()
		synctest.Wait()
	})
}

func TestHeldPage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakePages{answer: make(chan error)}
		q := NewQueue(f, QueueOptions{})
		open := func() *Session {
			s := New(q, "/a", Options{})
			if !s.Hold(f.page()) {
				t.Fatal("not held")
			}
			if n := s.Snapshot(); !n.Held || n.Page == nil || n.Confirmed != nil {
				t.Fatalf("%+v", n)
			}
			if _, err := s.Submit(t.Context(), &halyard.Action{ID: "x", Kind: halyard.KindSubmit}, Performance{}); !errors.Is(err, ErrNoPage) {
				t.Fatal("submit on a held page:", err)
			}
			return s
		}
		load := func(s *Session, err error) Snapshot {
			done := make(chan struct{})
			go func() { _ = s.Load(t.Context()); close(done) }()
			f.answer <- err
			<-done
			return s.Snapshot()
		}
		if n := load(open(), nil); n.Held || n.Confirmed == nil {
			t.Fatalf("fetched: %+v", n)
		}
		for _, status := range []int{401, 403, 404, 410} {
			n := load(open(), &client.ProblemError{Status: status})
			if n.Held || n.Page != nil || (status != 401) != (n.Gone != nil) {
				t.Fatalf("%d: %+v", status, n)
			}
		}
		s := open()
		if n := load(s, &client.ProblemError{Status: 500}); !n.Held || !n.Stale || n.Page == nil {
			t.Fatalf("500: %+v", n)
		}
		if n := load(s, nil); n.Held || n.Stale {
			t.Fatalf("retry: %+v", n)
		}
		// A fetch that does not answer counts as a failure.
		s = open()
		_ = s.Load(t.Context())
		if n := s.Snapshot(); !n.Stale {
			t.Fatalf("timeout: %+v", n)
		}
	})
}
