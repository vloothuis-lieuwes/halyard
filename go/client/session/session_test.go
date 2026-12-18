package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

type fake struct {
	mu      sync.Mutex
	pages   []*halyard.Page // returned in turn; the last repeats
	pageErr error
	submit  func(*halyard.Submit) (*halyard.Outcome, error)
	stream  func(ctx context.Context, fn func(*halyard.Frame) error) error
	sent    []halyard.Submit
	loads   int
	// pageGate, when set, holds page fetches until it is closed or the
	// fetch's context ends.
	pageGate chan struct{}
}

func (f *fake) Page(ctx context.Context, _ string) (*halyard.Page, error) {
	f.mu.Lock()
	gate := f.pageGate
	f.loads++
	f.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pageErr != nil {
		return nil, f.pageErr
	}
	p := f.pages[0]
	if len(f.pages) > 1 {
		f.pages = f.pages[1:]
	}
	return page.Clone(p), nil
}

func (f *fake) Submit(_ context.Context, s *halyard.Submit) (*halyard.Outcome, error) {
	f.mu.Lock()
	f.sent = append(f.sent, *s)
	f.mu.Unlock()
	return f.submit(s)
}

func (f *fake) StreamOpened(ctx context.Context, _, _ string, _ func(), fn func(*halyard.Frame) error) error {
	return f.stream(ctx, fn)
}

func board(pos string, owner string) *halyard.Page {
	return &halyard.Page{
		Halyard: halyard.Version, Path: "/board", Title: "Board", Position: pos,
		Blocks: []halyard.Block{
			{ID: "a", Type: "halyard.entry@1", Label: "A", Class: "c", V: map[string]string{"owner": "1"},
				Props: halyard.Props{"fields": []any{map[string]any{"field": "owner", "label": "Owner", "value": owner}}}},
			{ID: "b", Type: "halyard.entry@1", Label: "B", Class: "c"},
		},
		Markup: []halyard.Markup{
			{ID: "todo", Kind: "halyard.section@1", Start: "a", End: "a"},
			{ID: "done", Kind: "halyard.section@1", Start: "b", End: "b"},
		},
		Actions: []halyard.Action{
			{ID: "owner", Label: "Owner", Kind: halyard.KindSubmit, Optimistic: "set", Touches: []string{"owner"},
				Scope: halyard.Scope{Level: halyard.LevelField, Field: "owner"}},
			{ID: "move", Label: "Move", Kind: halyard.KindSubmit, Optimistic: "move",
				Scope: halyard.Scope{Level: halyard.LevelGesture, Gesture: halyard.GestureDrop}},
		},
		Classes: map[string]halyard.Class{"c": {Edit: []string{"owner"}, Drop: []string{"*"}}},
	}
}

func owner(p *halyard.Page) string {
	fs, _ := p.Blocks[0].Props["fields"].([]any)
	m, _ := fs[0].(map[string]any)
	s, _ := m["value"].(string)
	return s
}

func TestSubmitOptimisticThenReload(t *testing.T) {
	release := make(chan struct{})
	f := &fake{pages: []*halyard.Page{board("1", "Ann"), board("2", "Bo")}}
	f.submit = func(*halyard.Submit) (*halyard.Outcome, error) {
		<-release
		return &halyard.Outcome{Outcome: halyard.Stored, Focus: "a"}, nil
	}
	s := New(NewQueue(f, QueueOptions{}), "/board", Options{})
	ctx := context.Background()
	if err := s.Load(ctx); err != nil {
		t.Fatal(err)
	}
	p := s.Snapshot().Page
	done := make(chan error)
	go func() {
		_, err := s.Submit(ctx, &p.Actions[0], Performance{Subject: "a", Field: "owner", Values: map[string]any{"value": "Bo"}})
		done <- err
	}()
	waitFor(t, func() bool { return s.Snapshot().Pending == 1 })
	snap := s.Snapshot()
	if owner(snap.Page) != "Bo" || owner(snap.Confirmed) != "Ann" {
		t.Fatalf("optimistic: shown %q confirmed %q", owner(snap.Page), owner(snap.Confirmed))
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	snap = s.Snapshot()
	if snap.Pending != 0 || snap.Confirmed.Position != "2" || owner(snap.Page) != "Bo" {
		t.Fatalf("after reload: %+v", snap)
	}
	if f.sent[0].Preconditions["owner"] != "1" || f.sent[0].Position != "1" {
		t.Fatalf("submit: %+v", f.sent[0])
	}
	if s.TakeFocus() != "a" || s.TakeFocus() != "" {
		t.Fatal("focus not taken once")
	}
}

func TestRefusedShowsProblemsAndDropsChange(t *testing.T) {
	f := &fake{pages: []*halyard.Page{board("1", "Ann")}}
	f.submit = func(*halyard.Submit) (*halyard.Outcome, error) {
		return &halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{{Code: halyard.CodeStale}}}, nil
	}
	s := New(NewQueue(f, QueueOptions{}), "/board", Options{})
	ctx := context.Background()
	_ = s.Load(ctx)
	p := s.Snapshot().Page
	if _, err := s.Submit(ctx, &p.Actions[1], Performance{Subject: "a", Target: "done"}); err != nil {
		t.Fatal(err)
	}
	snap := s.Snapshot()
	if len(snap.Problems) != 1 || snap.Problems[0].Code != halyard.CodeStale {
		t.Fatalf("problems: %+v", snap.Problems)
	}
	if snap.Page.Markup[0].Start != "a" {
		t.Fatalf("move not rolled back: %+v", snap.Page.Markup)
	}
}

func TestUnknownResultRefetchesAndNeverResends(t *testing.T) {
	f := &fake{pages: []*halyard.Page{board("1", "Ann")}}
	f.submit = func(*halyard.Submit) (*halyard.Outcome, error) { return nil, errors.New("down") }
	s := New(NewQueue(f, QueueOptions{}), "/board", Options{})
	ctx := context.Background()
	_ = s.Load(ctx)
	p := s.Snapshot().Page
	_, err := s.Submit(ctx, &p.Actions[0], Performance{Subject: "a", Values: map[string]any{"value": "X"}})
	if _, ok := errors.AsType[*Unknown](err); !ok {
		t.Fatalf("want *Unknown, got %v", err)
	}
	waitFor(t, func() bool { snap := s.Snapshot(); return snap.Pending == 0 && owner(snap.Page) == "Ann" })
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sent) != 1 || f.loads != 2 {
		t.Fatalf("sent %d times, loaded %d times", len(f.sent), f.loads)
	}
}

func TestWatchAppliesFramesAndGone(t *testing.T) {
	f := &fake{pages: []*halyard.Page{board("1", "Ann")}}
	f.stream = func(ctx context.Context, fn func(*halyard.Frame) error) error {
		next := board("2", "Chen")
		if err := fn(&halyard.Frame{Position: "2", Base: "1", Patch: &halyard.Patch{Blocks: next.Blocks[:1]}}); err != nil {
			return err
		}
		if err := fn(&halyard.Frame{Position: "3", Gone: &halyard.Problem{Code: halyard.CodeNotFound}}); err != nil {
			return err
		}
		<-ctx.Done()
		return ctx.Err()
	}
	var mu sync.Mutex
	var owners []string
	var s *Session
	s = New(NewQueue(f, QueueOptions{}), "/board", Options{OnChange: func() {
		if p := s.Snapshot().Page; p != nil {
			mu.Lock()
			owners = append(owners, owner(p))
			mu.Unlock()
		}
	}})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.Watch(ctx)
	snap := s.Snapshot()
	if snap.Gone == nil || snap.Gone.Code != halyard.CodeNotFound {
		t.Fatalf("gone: %+v", snap.Gone)
	}
	if owner(snap.Page) != "Chen" {
		t.Fatalf("patch not applied: %q", owner(snap.Page))
	}
	if _, err := s.Submit(ctx, &snap.Page.Actions[0], Performance{}); !errors.Is(err, ErrGone) {
		t.Fatalf("submit after gone: %v", err)
	}
}

func TestWatchStaticStops(t *testing.T) {
	f := &fake{pages: []*halyard.Page{board("1", "Ann")}}
	f.stream = func(context.Context, func(*halyard.Frame) error) error { return client.ErrStatic }
	s := New(NewQueue(f, QueueOptions{}), "/board", Options{})
	s.Watch(context.Background())
	if st := s.Snapshot().Stream; st != Static {
		t.Fatalf("state %q", st)
	}
}

func TestWatchReconnectsThenGoneOn404(t *testing.T) {
	f := &fake{pages: []*halyard.Page{board("1", "Ann")}}
	calls := 0
	f.stream = func(context.Context, func(*halyard.Frame) error) error {
		calls++
		if calls == 1 {
			return &client.ProblemError{Status: 503}
		}
		return &client.ProblemError{Status: 404}
	}
	s := New(NewQueue(f, QueueOptions{}), "/board", Options{Backoff: func(int) time.Duration { return time.Millisecond }})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.Watch(ctx)
	if calls != 2 || s.Snapshot().Gone == nil {
		t.Fatalf("calls %d gone %+v", calls, s.Snapshot().Gone)
	}
}

func TestRetryEndsBackoff(t *testing.T) {
	f := &fake{pages: []*halyard.Page{board("1", "Ann")}}
	var calls atomic.Int32
	f.stream = func(context.Context, func(*halyard.Frame) error) error {
		if calls.Add(1) == 1 {
			return &client.ProblemError{Status: 503}
		}
		return &client.ProblemError{Status: 404}
	}
	// A UI can retry as soon as the session announces the backoff.
	var s *Session
	s = New(NewQueue(f, QueueOptions{}), "/board", Options{
		Backoff: func(int) time.Duration { return time.Hour },
		OnChange: func() {
			if s.Snapshot().Stream == Reconnecting {
				s.Retry()
			}
		},
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	s.Watch(ctx)
	if ctx.Err() != nil {
		t.Fatal("retry did not end the backoff")
	}
	if calls.Load() != 2 || s.Snapshot().Gone == nil {
		t.Fatalf("calls %d gone %+v", calls.Load(), s.Snapshot().Gone)
	}
}

func TestLoadGone(t *testing.T) {
	for _, status := range []int{403, 404, 410} {
		f := &fake{pageErr: &client.ProblemError{Status: status, Problem: halyard.Problem{Code: "gone_away"}}}
		s := New(NewQueue(f, QueueOptions{}), "/x", Options{})
		if err := s.Load(context.Background()); err == nil {
			t.Fatal("want error")
		}
		if g := s.Snapshot().Gone; g == nil || g.Code != "gone_away" {
			t.Fatalf("%d: gone %+v", status, g)
		}
	}
	f := &fake{pageErr: &client.ProblemError{Status: 500}}
	s := New(NewQueue(f, QueueOptions{}), "/x", Options{})
	_ = s.Load(context.Background())
	if s.Snapshot().Gone != nil {
		t.Fatal("500 made the page gone")
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timeout")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestNoticeAnnouncedAfterFetchAndFocus(t *testing.T) {
	for _, tc := range []struct {
		out  halyard.Outcome
		want []string
	}{
		{halyard.Outcome{Outcome: halyard.Stored, Focus: "a", Notice: "Set‮ owner."}, []string{"Set  owner."}},
		{halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{{Code: halyard.CodeStale}}, Notice: "x"}, nil},
		{halyard.Outcome{Outcome: halyard.Stored}, nil},
	} {
		f := &fake{pages: []*halyard.Page{board("1", "Ann"), board("2", "Bo")}}
		f.submit = func(*halyard.Submit) (*halyard.Outcome, error) { o := tc.out; return &o, nil }
		var got []string
		var s *Session
		s = New(NewQueue(f, QueueOptions{}), "/board", Options{OnNotice: func(n string) {
			snap := s.Snapshot()
			if snap.Pending != 0 || snap.Confirmed.Position != "2" || snap.Focus != "a" {
				t.Errorf("announced before fetch and focus: %+v", snap)
			}
			got = append(got, n)
		}})
		ctx := context.Background()
		if err := s.Load(ctx); err != nil {
			t.Fatal(err)
		}
		p := s.Snapshot().Page
		_, _ = s.Submit(ctx, &p.Actions[0], Performance{Subject: "a", Field: "owner", Values: map[string]any{"value": "Bo"}})
		if !slices.Equal(got, tc.want) {
			t.Errorf("%+v: announced %q, want %q", tc.out, got, tc.want)
		}
	}
}

func TestSubmitSendsNewestStack(t *testing.T) {
	f := &fake{pages: []*halyard.Page{board("1", "Ann"), board("2", "Ann")}}
	f.submit = func(*halyard.Submit) (*halyard.Outcome, error) {
		return &halyard.Outcome{Outcome: halyard.Stored}, nil
	}
	s := New(NewQueue(f, QueueOptions{}), "/board", Options{})
	ctx := context.Background()
	if err := s.Load(ctx); err != nil {
		t.Fatal(err)
	}
	var stack []halyard.Screen
	for i := range halyard.MaxStack + 5 {
		stack = append(stack, halyard.Screen{Path: fmt.Sprintf("/p%d", i)})
	}
	p := s.Snapshot().Page
	if _, err := s.Submit(ctx, &p.Actions[0], Performance{Subject: "a", Field: "owner", Values: map[string]any{"value": "Bo"}, Stack: stack}); err != nil {
		t.Fatal(err)
	}
	got := f.sent[0].Stack
	if len(got) != halyard.MaxStack || got[0].Path != "/p5" || got[len(got)-1].Path != stack[len(stack)-1].Path {
		t.Fatalf("stack %d entries, first %v", len(got), got[0])
	}
}
