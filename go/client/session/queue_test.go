package session

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
)

// gated is a fake whose submits wait until released, keyed by action and
// subject, and answer with the outcome or error set for that key.
type gated struct {
	*fake
	mu      sync.Mutex
	gates   map[string]chan struct{}
	answers map[string]func(*halyard.Submit) (*halyard.Outcome, error)
	order   []string
}

func keyOf(s *halyard.Submit) string { return s.Action + "/" + s.Subject }

func newGated(pages ...*halyard.Page) *gated {
	g := &gated{fake: &fake{pages: pages}, gates: map[string]chan struct{}{}, answers: map[string]func(*halyard.Submit) (*halyard.Outcome, error){}}
	g.fake.submit = func(s *halyard.Submit) (*halyard.Outcome, error) {
		k := keyOf(s)
		g.mu.Lock()
		g.order = append(g.order, k)
		gate, ans := g.gates[k], g.answers[k]
		g.mu.Unlock()
		if gate != nil {
			<-gate
		}
		if ans != nil {
			return ans(s)
		}
		return &halyard.Outcome{Outcome: halyard.Stored, Frame: &halyard.Frame{Position: "1", Base: "1", Patch: &halyard.Patch{}}}, nil
	}
	return g
}

func (g *gated) hold(k string) chan struct{} {
	g.mu.Lock()
	defer g.mu.Unlock()
	c := make(chan struct{})
	g.gates[k] = c
	return c
}

func (g *gated) answer(k string, fn func(*halyard.Submit) (*halyard.Outcome, error)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.answers[k] = fn
}

func (g *gated) sentKeys() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.order...)
}

// queuePage has two subjects, a queued action, an "any" action and a bulk
// action.
func queuePage(pos string) *halyard.Page {
	p := board(pos, "Ann")
	p.Subject = "page"
	p.Actions = append(p.Actions,
		halyard.Action{ID: "note", Label: "Note", Kind: halyard.KindSubmit, Scope: halyard.Scope{Level: halyard.LevelBlock}},
		halyard.Action{ID: "ping", Label: "Ping", Kind: halyard.KindSubmit, Order: "any", Scope: halyard.Scope{Level: halyard.LevelBlock}},
	)
	return p
}

func actionByID(p *halyard.Page, id string) *halyard.Action {
	for i := range p.Actions {
		if p.Actions[i].ID == id {
			return &p.Actions[i]
		}
	}
	panic(id)
}

type call struct {
	out *halyard.Outcome
	err error
}

func submitAsync(s *Session, ctx context.Context, a *halyard.Action, perf Performance) chan call {
	c := make(chan call, 1)
	go func() {
		out, err := s.Submit(ctx, a, perf)
		c <- call{out, err}
	}()
	return c
}

func loaded(t *testing.T, g *gated, opts QueueOptions) (*Session, *halyard.Page) {
	t.Helper()
	s := New(NewQueue(g, opts), "/board", Options{})
	if err := s.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s, s.Snapshot().Page
}

func TestQueueSendsInOrder(t *testing.T) {
	g := newGated(queuePage("1"))
	first := g.hold("note/a")
	s, p := loaded(t, g, QueueOptions{})
	ctx := context.Background()
	c1 := submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "a"})
	waitFor(t, func() bool { return len(g.sentKeys()) == 1 })
	c2 := submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "b"})
	waitFor(t, func() bool { return s.Snapshot().Pending == 2 })
	time.Sleep(20 * time.Millisecond)
	if got := g.sentKeys(); len(got) != 1 {
		t.Fatalf("second sent before the first was answered: %v", got)
	}
	close(first)
	if r := <-c1; r.err != nil {
		t.Fatal(r.err)
	}
	if r := <-c2; r.err != nil {
		t.Fatal(r.err)
	}
	if got := g.sentKeys(); len(got) != 2 || got[1] != "note/b" {
		t.Fatalf("order %v", got)
	}
}

func TestAnySubmitDoesNotWait(t *testing.T) {
	g := newGated(queuePage("1"))
	first := g.hold("note/a")
	defer close(first)
	s, p := loaded(t, g, QueueOptions{})
	ctx := context.Background()
	submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "a"})
	c := submitAsync(s, ctx, actionByID(p, "ping"), Performance{Subject: "b"})
	select {
	case r := <-c:
		if r.err != nil {
			t.Fatal(r.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("an any submit waited for the queue")
	}
}

func TestRefusalDropsLaterSubmitsOnTheSameSubject(t *testing.T) {
	g := newGated(queuePage("1"))
	first := g.hold("note/a")
	g.answer("note/a", func(*halyard.Submit) (*halyard.Outcome, error) {
		return &halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{{Code: halyard.CodeStale, Subject: "a"}, {Detail: "no code"}}}, nil
	})
	s, p := loaded(t, g, QueueOptions{})
	ctx := context.Background()
	c1 := submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "a"})
	waitFor(t, func() bool { return len(g.sentKeys()) == 1 })
	c2 := submitAsync(s, ctx, actionByID(p, "owner"), Performance{Subject: "a", Values: map[string]any{"value": "Bo"}})
	c3 := submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "b"})
	waitFor(t, func() bool { return s.Snapshot().Pending == 3 })
	close(first)
	if r := <-c1; r.err != nil || r.out.Outcome != halyard.Refused {
		t.Fatalf("first: %+v", r)
	}
	r2 := <-c2
	if d, ok := errors.AsType[*Dropped](r2.err); !ok || d.Reason != DropRefused {
		t.Fatalf("second: %v", r2.err)
	}
	if r := <-c3; r.err != nil {
		t.Fatalf("third: %v", r.err)
	}
	snap := s.Snapshot()
	if len(snap.Problems) != 1 || snap.Problems[0].Code != halyard.CodeStale {
		t.Fatalf("problems %+v", snap.Problems)
	}
	var sent []string
	for _, key := range g.sentKeys() {
		_, id, _ := strings.Cut(key, "/")
		sent = append(sent, strings.ToUpper(id))
	}
	if !slices.Equal(sent, sessionCases(t).DependentRefusal.Sent) {
		t.Fatalf("sent %v", sent)
	}
	if owner(snap.Page) != "Ann" {
		t.Fatal("dropped change still shown")
	}
}

func TestQueueTimeoutBoundsTheWait(t *testing.T) {
	synctest.Test(t, testQueueTimeout)
}

func testQueueTimeout(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	f := &ctxFake{fake: &fake{pages: []*halyard.Page{queuePage("1")}}, block: block}
	s := New(NewQueue(f, QueueOptions{Timeout: 50 * time.Millisecond}), "/board", Options{})
	ctx := context.Background()
	_ = s.Load(ctx)
	p := s.Snapshot().Page
	c1 := submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "a"})
	waitFor(t, func() bool { return s.Snapshot().Pending == 1 })
	c2 := submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "b"})
	synctest.Wait()
	if s.Snapshot().Pending != 2 {
		t.Fatal("expected both submits pending before timeout")
	}
	start := time.Now()
	r1 := <-c1
	if _, ok := errors.AsType[*Unknown](r1.err); !ok {
		t.Fatalf("first: %v", r1.err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("waited %v", d)
	}
	r2 := <-c2
	if d, ok := errors.AsType[*Dropped](r2.err); !ok || d.Reason != DropUnknown {
		t.Fatalf("second: %v", r2.err)
	}
	if n := f.submits(); n != sessionCases(t).LostResponse.Requests {
		t.Fatalf("sent %d submits, want 1: an unknown result is never sent again", n)
	}
}

// ctxFake blocks every submit until its context ends.
type ctxFake struct {
	*fake
	block chan struct{}
	mu    sync.Mutex
	n     int
}

func (f *ctxFake) Submit(ctx context.Context, _ *halyard.Submit) (*halyard.Outcome, error) {
	f.mu.Lock()
	f.n++
	f.mu.Unlock()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-f.block:
		return nil, errors.New("released")
	}
}

func (f *ctxFake) submits() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.n
}

func TestQueueLimitRefusesAtOnce(t *testing.T) {
	g := newGated(queuePage("1"))
	first := g.hold("note/a")
	defer close(first)
	s, p := loaded(t, g, QueueOptions{Limit: 1})
	ctx := context.Background()
	submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "a"})
	waitFor(t, func() bool { return len(g.sentKeys()) == 1 })
	submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "b"})
	waitFor(t, func() bool { return s.Snapshot().Pending == 2 })
	if _, err := s.Submit(ctx, actionByID(p, "note"), Performance{Subject: "page"}); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("want ErrQueueFull, got %v", err)
	}
	if n := s.Snapshot().Pending; n != 2 {
		t.Fatalf("a refused submit is shown: %d pending", n)
	}
}

func TestQueueOptionDefaults(t *testing.T) {
	q := NewQueue(&fake{}, QueueOptions{Timeout: -time.Second, Limit: -3})
	if q.timeout != DefaultTimeout || q.limit != DefaultLimit {
		t.Fatalf("timeout %v limit %d", q.timeout, q.limit)
	}
	if q := NewQueue(&fake{}, QueueOptions{Timeout: NoTimeout}); q.timeout != NoTimeout {
		t.Fatal("NoTimeout not kept")
	}
}

func TestCancelDropsUnsentSubmitsOnTheSameSubject(t *testing.T) {
	g := newGated(queuePage("1"))
	first := g.hold("note/a")
	s, p := loaded(t, g, QueueOptions{})
	bg := context.Background()
	c1 := submitAsync(s, bg, actionByID(p, "note"), Performance{Subject: "a"})
	waitFor(t, func() bool { return len(g.sentKeys()) == 1 })
	ctx, cancel := context.WithCancel(bg)
	c2 := submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "b"})
	waitFor(t, func() bool { return s.Snapshot().Pending == 2 })
	c3 := submitAsync(s, bg, actionByID(p, "owner"), Performance{Subject: "b", Values: map[string]any{"value": "Bo"}})
	waitFor(t, func() bool { return s.Snapshot().Pending == 3 })
	cancel()
	if r := <-c2; !errors.Is(r.err, context.Canceled) {
		t.Fatalf("cancelled: %v", r.err)
	}
	if r := <-c3; func() bool { d, ok := errors.AsType[*Dropped](r.err); return !ok || d.Reason != DropCancelled }() {
		t.Fatalf("later on the same subject: %v", r.err)
	}
	close(first)
	<-c1
	if got := g.sentKeys(); len(got) != 1 {
		t.Fatalf("sent %v", got)
	}
}

func TestPreconditionsComeFromOwnAnswers(t *testing.T) {
	g := newGated(queuePage("1"))
	first := g.hold("owner/a")
	g.answer("owner/a", func(*halyard.Submit) (*halyard.Outcome, error) {
		b := queuePage("2").Blocks[0]
		b.V = map[string]string{"owner": "2"}
		return &halyard.Outcome{Outcome: halyard.Stored, Frame: &halyard.Frame{Position: "2", Base: "1", Patch: &halyard.Patch{Blocks: []halyard.Block{b}}}}, nil
	})
	var second halyard.Submit
	g.answer("note/a", func(s *halyard.Submit) (*halyard.Outcome, error) {
		second = *s
		return &halyard.Outcome{Outcome: halyard.Stored, Frame: &halyard.Frame{Position: "2", Base: "2", Patch: &halyard.Patch{}}}, nil
	})
	s, p := loaded(t, g, QueueOptions{})
	ctx := context.Background()
	// Both are made on the page at position 1, with token "1".
	c1 := submitAsync(s, ctx, actionByID(p, "owner"), Performance{Subject: "a", Values: map[string]any{"value": "Bo"}})
	waitFor(t, func() bool { return len(g.sentKeys()) == 1 })
	touching := *actionByID(p, "note")
	touching.Touches = []string{"owner"}
	c2 := submitAsync(s, ctx, &touching, Performance{Subject: "a"})
	waitFor(t, func() bool { return s.Snapshot().Pending == 2 })
	close(first)
	if r := <-c1; r.err != nil {
		t.Fatal(r.err)
	}
	if r := <-c2; r.err != nil {
		t.Fatal(r.err)
	}
	if second.Preconditions["owner"] != "2" {
		t.Fatalf("second sent with %v, want the token of the first answer", second.Preconditions)
	}
}

func TestStreamTokenIsNeverUsed(t *testing.T) {
	g := newGated(queuePage("1"))
	first := g.hold("note/a")
	var second halyard.Submit
	g.answer("owner/a", func(s *halyard.Submit) (*halyard.Outcome, error) {
		second = *s
		return &halyard.Outcome{Outcome: halyard.Stored, Frame: &halyard.Frame{Position: "1", Base: "1", Patch: &halyard.Patch{}}}, nil
	})
	s, p := loaded(t, g, QueueOptions{})
	ctx := context.Background()
	c1 := submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "a"})
	waitFor(t, func() bool { return len(g.sentKeys()) == 1 })
	c2 := submitAsync(s, ctx, actionByID(p, "owner"), Performance{Subject: "a", Values: map[string]any{"value": "Bo"}})
	waitFor(t, func() bool { return s.Snapshot().Pending == 2 })
	// Another user's change arrives on the stream with token "9".
	b := queuePage("5").Blocks[0]
	b.V = map[string]string{"owner": "9"}
	if err := s.Apply(ctx, &halyard.Frame{Position: "5", Base: "1", Patch: &halyard.Patch{Blocks: []halyard.Block{b}}}); err != nil {
		t.Fatal(err)
	}
	close(first)
	<-c1
	<-c2
	if second.Preconditions["owner"] != "1" {
		t.Fatalf("token %q taken from a stream frame", second.Preconditions["owner"])
	}
}

func TestOutcomeFrameOlderThanThePageFetches(t *testing.T) {
	g := newGated(queuePage("1"), queuePage("3"))
	first := g.hold("note/a")
	// A whole page frame applies to any page, so only the age check can
	// stop it from replacing the newer page.
	g.answer("note/a", func(*halyard.Submit) (*halyard.Outcome, error) {
		return &halyard.Outcome{Outcome: halyard.Stored, Frame: &halyard.Frame{Position: "2", Page: queuePage("2")}}, nil
	})
	s, p := loaded(t, g, QueueOptions{})
	ctx := context.Background()
	c := submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "a"})
	waitFor(t, func() bool { return len(g.sentKeys()) == 1 })
	// A stream frame after the submit was sent: the outcome frame may be
	// older than the page.
	if err := s.Apply(ctx, &halyard.Frame{Position: "3", Base: "1", Patch: &halyard.Patch{}}); err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	before := g.loads
	g.mu.Unlock()
	close(first)
	if r := <-c; r.err != nil {
		t.Fatal(r.err)
	}
	g.mu.Lock()
	after := g.loads
	g.mu.Unlock()
	if after != before+1 {
		t.Fatalf("loads %d → %d, want a fetch instead of the outcome frame", before, after)
	}
	if pos := s.Snapshot().Confirmed.Position; pos != "3" {
		t.Fatalf("confirmed position %q: an older outcome frame replaced the page", pos)
	}
}

func TestGoneAnswerDropsThePage(t *testing.T) {
	g := newGated(queuePage("1"))
	first := g.hold("note/a")
	g.answer("note/a", func(*halyard.Submit) (*halyard.Outcome, error) {
		return nil, &client.ProblemError{Status: 410, Problem: halyard.Problem{Code: "gone_away"}}
	})
	s, p := loaded(t, g, QueueOptions{})
	ctx := context.Background()
	c1 := submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "a"})
	waitFor(t, func() bool { return len(g.sentKeys()) == 1 })
	c2 := submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "b"})
	waitFor(t, func() bool { return s.Snapshot().Pending == 2 })
	close(first)
	if r := <-c1; func() bool { pe, ok := errors.AsType[*client.ProblemError](r.err); return !ok || pe.Status != 410 }() {
		t.Fatalf("first: %v", r.err)
	}
	if r := <-c2; func() bool { d, ok := errors.AsType[*Dropped](r.err); return !ok || d.Reason != DropGone }() {
		t.Fatalf("second: %v", r.err)
	}
	if g := s.Snapshot().Gone; g == nil || g.Code != "gone_away" {
		t.Fatalf("gone %+v", g)
	}
}

func TestOther4xxIsARefusal(t *testing.T) {
	g := newGated(queuePage("1"))
	g.answer("note/a", func(*halyard.Submit) (*halyard.Outcome, error) {
		return nil, &client.ProblemError{Status: 422}
	})
	s, p := loaded(t, g, QueueOptions{})
	out, err := s.Submit(context.Background(), actionByID(p, "note"), Performance{Subject: "a"})
	if err != nil || out.Outcome != halyard.Refused || out.Refused[0].Code != halyard.CodeInvalid {
		t.Fatalf("out %+v err %v", out, err)
	}
}

func TestClosedPageSubmitsAreStillSentButNotApplied(t *testing.T) {
	g := newGated(queuePage("1"))
	first := g.hold("note/a")
	q := NewQueue(g, QueueOptions{})
	var mu sync.Mutex
	var events []Event
	q.Subscribe(func(e Event) { mu.Lock(); events = append(events, e); mu.Unlock() })
	s := New(q, "/board", Options{})
	ctx := context.Background()
	_ = s.Load(ctx)
	p := s.Snapshot().Page
	c := submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "a"})
	waitFor(t, func() bool { return len(g.sentKeys()) == 1 })
	s.Close()
	g.mu.Lock()
	before := g.loads
	g.mu.Unlock()
	close(first)
	if r := <-c; r.err != nil {
		t.Fatal(r.err)
	}
	g.mu.Lock()
	after := g.loads
	g.mu.Unlock()
	if after != before || s.Snapshot().Pending != 0 {
		t.Fatalf("closed page fetched (%d → %d) or still pending", before, after)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(events) != 1 || !events[0].Detached {
		t.Fatalf("events %+v", events)
	}
}

func TestFocusOnlyForTheLatestSubmit(t *testing.T) {
	g := newGated(queuePage("1"))
	first := g.hold("note/a")
	g.answer("note/a", func(*halyard.Submit) (*halyard.Outcome, error) {
		return &halyard.Outcome{Outcome: halyard.Stored, Focus: "b", Frame: &halyard.Frame{Position: "1", Base: "1", Patch: &halyard.Patch{}}}, nil
	})
	second := g.hold("note/b")
	s, p := loaded(t, g, QueueOptions{})
	ctx := context.Background()
	c1 := submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "a"})
	waitFor(t, func() bool { return len(g.sentKeys()) == 1 })
	c2 := submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "b"})
	waitFor(t, func() bool { return s.Snapshot().Pending == 2 })
	close(first)
	<-c1
	if f := s.TakeFocus(); f != "" {
		t.Fatalf("focus %q from an older submit", f)
	}
	close(second)
	<-c2
}

func sessionCases(t *testing.T) (cases struct {
	ConcurrentEdit   struct{ Read, Stream, Sent string }
	DependentRefusal struct{ Sent []string }
	LostResponse     struct{ Requests int }
	ShortStreams     struct {
		Closes   int
		Attempts []int
	}
}) {
	t.Helper()
	data, err := os.ReadFile("../../../spec/session-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	return
}

func TestShortStreams(t *testing.T) {
	c := sessionCases(t).ShortStreams
	f := &fake{pages: []*halyard.Page{queuePage("1")}}
	var attempts []int
	f.stream = func(_ context.Context, frame func(*halyard.Frame) error) error {
		if len(attempts) >= c.Closes {
			return client.ErrStatic
		}
		return frame(&halyard.Frame{Position: "1", Base: "1", Patch: &halyard.Patch{}})
	}
	s := New(NewQueue(f, QueueOptions{}), "/board", Options{Backoff: func(n int) time.Duration { attempts = append(attempts, n); return 0 }})
	s.Watch(context.Background())
	if !slices.Equal(attempts, c.Attempts) {
		t.Fatalf("attempts %v", attempts)
	}
}

func TestBulkSubmitUsesTheQueue(t *testing.T) {
	c := sessionCases(t).ConcurrentEdit
	p0 := queuePage("1")
	p0.Blocks[0].V = map[string]string{"owner": c.Read}
	g := newGated(p0)
	var got halyard.Submit
	g.answer("note/", func(s *halyard.Submit) (*halyard.Outcome, error) {
		got = *s
		return &halyard.Outcome{Outcome: halyard.Stored, Frame: &halyard.Frame{Position: "5", Base: "5", Patch: &halyard.Patch{}}}, nil
	})
	s, p := loaded(t, g, QueueOptions{})
	read := s.Read()
	b := queuePage("5").Blocks[0]
	b.V = map[string]string{"owner": c.Stream}
	if err := s.Apply(context.Background(), &halyard.Frame{Position: "5", Base: "1", Patch: &halyard.Patch{Blocks: []halyard.Block{b}}}); err != nil {
		t.Fatal(err)
	}
	touching := *actionByID(p, "note")
	touching.Touches = []string{"owner"}
	if _, err := s.Submit(context.Background(), &touching, Performance{Read: read, Subjects: []string{"a", "b"}}); err != nil {
		t.Fatal(err)
	}
	if got.SubjectPreconditions["a"]["owner"] != c.Sent || got.Subject != "" || len(got.Subjects) != 2 || got.Preconditions != nil {
		t.Fatalf("bulk submit %+v", got)
	}
}

func TestZeroTimeoutGetsTheDefault(t *testing.T) {
	if q := NewQueue(&fake{}, QueueOptions{}); q.timeout != DefaultTimeout || q.limit != DefaultLimit {
		t.Fatalf("timeout %v limit %d", q.timeout, q.limit)
	}
}

func TestEveryGoneStatusDropsThePage(t *testing.T) {
	for _, status := range []int{403, 404, 410} {
		g := newGated(queuePage("1"))
		g.answer("note/a", func(*halyard.Submit) (*halyard.Outcome, error) {
			return nil, &client.ProblemError{Status: status}
		})
		s, p := loaded(t, g, QueueOptions{})
		if _, err := s.Submit(context.Background(), actionByID(p, "note"), Performance{Subject: "a"}); err == nil {
			t.Fatalf("%d: no error", status)
		}
		if g := s.Snapshot().Gone; g == nil || g.Code != halyard.CodeNotFound {
			t.Fatalf("%d: gone %+v", status, g)
		}
	}
}

func TestGoneFrameDropsUnsentSubmits(t *testing.T) {
	g := newGated(queuePage("1"))
	first := g.hold("note/a")
	defer close(first)
	s, p := loaded(t, g, QueueOptions{})
	ctx := context.Background()
	submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "a"})
	waitFor(t, func() bool { return len(g.sentKeys()) == 1 })
	c := submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "b"})
	waitFor(t, func() bool { return s.Snapshot().Pending == 2 })
	if err := s.Apply(ctx, &halyard.Frame{Position: "2", Gone: &halyard.Problem{Code: "gone_away"}}); err != nil {
		t.Fatal(err)
	}
	if r := <-c; func() bool { d, ok := errors.AsType[*Dropped](r.err); return !ok || d.Reason != DropGone }() {
		t.Fatalf("unsent submit: %v", r.err)
	}
}

func TestMalformedOutcomeIsUnknown(t *testing.T) {
	g := newGated(queuePage("1"))
	g.answer("note/a", func(*halyard.Submit) (*halyard.Outcome, error) {
		return &halyard.Outcome{Outcome: "maybe"}, nil
	})
	s, p := loaded(t, g, QueueOptions{})
	if _, err := s.Submit(context.Background(), actionByID(p, "note"), Performance{Subject: "a"}); func() bool { _, ok := errors.AsType[*Unknown](err); return !ok }() {
		t.Fatalf("want *Unknown, got %v", err)
	}
}

func TestCodelessProblemsAreLeftOut(t *testing.T) {
	g := newGated(queuePage("1"))
	g.answer("note/a", func(*halyard.Submit) (*halyard.Outcome, error) {
		return &halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{{Detail: "no code"}}}, nil
	})
	g.answer("note/b", func(*halyard.Submit) (*halyard.Outcome, error) {
		return nil, &client.ProblemError{Status: 422, Problem: halyard.Problem{Detail: "kept"}}
	})
	s, p := loaded(t, g, QueueOptions{})
	ctx := context.Background()
	_, _ = s.Submit(ctx, actionByID(p, "note"), Performance{Subject: "a"})
	if ps := s.Snapshot().Problems; len(ps) != 0 {
		t.Fatalf("codeless problem shown: %+v", ps)
	}
	out, err := s.Submit(ctx, actionByID(p, "note"), Performance{Subject: "b"})
	if err != nil || out.Refused[0].Code != halyard.CodeInvalid || out.Refused[0].Detail != "kept" {
		t.Fatalf("4xx without a code: %+v %v", out, err)
	}
}

func TestFetchTokenIsNeverUsed(t *testing.T) {
	// The page fetched while a submit waits carries another user's token "9".
	p9 := queuePage("4")
	p9.Blocks[0].V = map[string]string{"owner": "9"}
	g := newGated(queuePage("1"), p9)
	first := g.hold("note/a")
	var second halyard.Submit
	g.answer("owner/a", func(s *halyard.Submit) (*halyard.Outcome, error) {
		second = *s
		return &halyard.Outcome{Outcome: halyard.Stored, Frame: &halyard.Frame{Position: "4", Base: "4", Patch: &halyard.Patch{}}}, nil
	})
	s, p := loaded(t, g, QueueOptions{})
	ctx := context.Background()
	c1 := submitAsync(s, ctx, actionByID(p, "note"), Performance{Subject: "a"})
	waitFor(t, func() bool { return len(g.sentKeys()) == 1 })
	c2 := submitAsync(s, ctx, actionByID(p, "owner"), Performance{Subject: "a", Values: map[string]any{"value": "Bo"}})
	waitFor(t, func() bool { return s.Snapshot().Pending == 2 })
	if err := s.Load(ctx); err != nil {
		t.Fatal(err)
	}
	close(first)
	<-c1
	<-c2
	if second.Preconditions["owner"] != "1" {
		t.Fatalf("token %q taken from a fetch", second.Preconditions["owner"])
	}
}

func TestFetchesJoinTheWaitingOne(t *testing.T) {
	f := &fake{pages: []*halyard.Page{queuePage("1")}}
	s := New(NewQueue(f, QueueOptions{}), "/board", Options{})
	ctx := context.Background()
	_ = s.Load(ctx)
	gate := make(chan struct{})
	f.mu.Lock()
	f.pageGate = gate
	f.mu.Unlock()
	errs := make(chan error, 4)
	apply := func() { errs <- s.Apply(ctx, &halyard.Frame{Position: "2", Reload: true}) }
	steps := func() int { s.mu.Lock(); defer s.mu.Unlock(); return s.steps }
	// One fetch runs and holds; the other three take their places behind
	// it and then join one waiting fetch.
	go apply()
	waitFor(t, func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.loads == 2 })
	base := steps()
	for range 3 {
		go apply()
	}
	waitFor(t, func() bool { return steps() == base+3 })
	close(gate)
	for range 4 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.loads != 3 {
		t.Fatalf("%d loads, want 3: the first, one running and one joined", f.loads)
	}
}

func TestFetchAfterAnOutcomeIsBounded(t *testing.T) {
	g := newGated(queuePage("1"))
	s, p := loaded(t, g, QueueOptions{Timeout: 50 * time.Millisecond})
	g.fake.mu.Lock()
	g.fake.pageGate = make(chan struct{}) // never released
	g.fake.mu.Unlock()
	g.answer("note/a", func(*halyard.Submit) (*halyard.Outcome, error) {
		return &halyard.Outcome{Outcome: halyard.Stored}, nil // no frame: fetch
	})
	done := make(chan error, 1)
	go func() {
		_, err := s.Submit(context.Background(), actionByID(p, "note"), Performance{Subject: "a"})
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a hanging fetch held the submit")
	}
	if s.Snapshot().Err == nil || s.Snapshot().Pending != 0 {
		t.Fatalf("snapshot %+v", s.Snapshot())
	}
}

func TestLoadStopsWhenItsContextEnds(t *testing.T) {
	f := &fake{pages: []*halyard.Page{queuePage("1")}, pageGate: make(chan struct{})}
	s := New(NewQueue(f, QueueOptions{}), "/board", Options{})
	go func() { _ = s.Load(context.Background()) }() // holds the order
	waitFor(t, func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.loads == 1 })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := s.Load(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Load: %v", err)
	}
	s.Close()
}

func TestClosedSessionTakesNothing(t *testing.T) {
	g := newGated(queuePage("1"))
	s, p := loaded(t, g, QueueOptions{})
	s.Close()
	ctx := context.Background()
	if _, err := s.Submit(ctx, actionByID(p, "note"), Performance{Subject: "a"}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Submit: %v", err)
	}
	if err := s.Load(ctx); !errors.Is(err, ErrClosed) {
		t.Fatalf("Load: %v", err)
	}
	if len(g.sentKeys()) != 0 {
		t.Fatal("sent")
	}
}

func TestSharedSessionJourneys(t *testing.T) {
	var fixture struct {
		Page     *halyard.Page
		Value    string
		Stream   *halyard.Frame
		Answer   *halyard.Outcome
		Journeys [][]struct {
			Frame                             *halyard.Frame
			Event, Position, Confirmed, Shown string
			Pending                           int
			Problems                          []string
		}
	}
	path := os.Getenv("HALYARD_HISTORIES")
	if path == "" {
		path = "../../../spec/session-journeys.json"
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &fixture); err != nil || len(fixture.Journeys) == 0 {
		t.Fatal("session journeys", err)
	}
	for _, journey := range fixture.Journeys {
		g := newGated(fixture.Page)
		release := g.hold("prio/A")
		g.answer("prio/A", func(*halyard.Submit) (*halyard.Outcome, error) { return fixture.Answer, nil })
		s, p := loaded(t, g, QueueOptions{})
		submitted := submitAsync(s, t.Context(), &p.Actions[0], Performance{Subject: "A", Field: "priority", Values: map[string]any{"value": fixture.Value}})
		waitFor(t, func() bool { return len(g.sentKeys()) == 1 })
		for _, step := range journey {
			switch step.Event {
			case "submit":
				if g.sent[0].Preconditions["priority"] != "v1" {
					t.Error("wrong read token")
				}
			case "stream":
				frame := step.Frame
				if frame == nil {
					frame = fixture.Stream
				}
				if err := s.Apply(t.Context(), frame); err != nil {
					t.Error(err)
				}
			case "answer":
				close(release)
				if result := <-submitted; result.err != nil {
					t.Fatal(result.err)
				}
			default:
				t.Fatalf("unknown event %q", step.Event)
			}
			snap := s.Snapshot()
			var problems []string
			for _, p := range snap.Problems {
				problems = append(problems, p.Code)
			}
			if snap.Confirmed.Position != step.Position || owner(snap.Confirmed) != step.Confirmed || owner(snap.Page) != step.Shown || snap.Pending != step.Pending || !slices.Equal(problems, step.Problems) {
				t.Errorf("after %s: %s %s %s %d %v, want %+v", step.Event, snap.Confirmed.Position, owner(snap.Confirmed), owner(snap.Page), snap.Pending, problems, step)
			}
		}
		if len(g.sentKeys()) != 1 {
			t.Error("unexpected resend")
		}
		s.Close()
	}
}
