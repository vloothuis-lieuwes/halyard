package session

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
)

// Defaults of [QueueOptions].
const (
	DefaultTimeout = 30 * time.Second
	DefaultLimit   = 100
)

// QueueOptions tune a [Queue]. The zero value gives the defaults.
type QueueOptions struct {
	// Timeout is how long a sent submit waits for its answer (spec 7.3).
	// Zero or negative gives DefaultTimeout. NoTimeout waits forever.
	Timeout time.Duration
	// Limit is the most unsent queued submits. Zero or negative gives
	// DefaultLimit.
	Limit int
}

// NoTimeout makes a [Queue] wait forever for an answer.
const NoTimeout time.Duration = -1 << 63

// DropReason says why a submit was not sent (spec 7.3).
type DropReason string

// Drop reasons.
const (
	// DropRefused: an earlier queued submit on the same path and subject
	// was refused.
	DropRefused DropReason = "refused"
	// DropUnknown: an earlier submit's result was unknown.
	DropUnknown DropReason = "unknown"
	// DropGone: the page is gone.
	DropGone DropReason = "gone"
	// DropCancelled: the caller cancelled it, or an earlier one on the same
	// path and subject.
	DropCancelled DropReason = "cancelled"
	// DropClosed: the queue was closed.
	DropClosed DropReason = "closed"
)

// Dropped is the error of a submit that was not sent, except one the
// caller cancelled through its context, which returns the context's error.
type Dropped struct {
	Reason DropReason
	Submit halyard.Submit
}

func (e *Dropped) Error() string {
	return fmt.Sprintf("session: submit %s not sent: %s", e.Submit.Action, e.Reason)
}

// Unknown is the error of a submit whose result is unknown: a timeout, a
// network failure or a server error. The server may have stored it. It is
// never sent again.
type Unknown struct{ Err error }

func (e *Unknown) Error() string { return "session: submit result unknown: " + e.Err.Error() }
func (e *Unknown) Unwrap() error { return e.Err }

// Errors of [Queue.Add].
var (
	ErrQueueClosed = errors.New("session: queue closed")
	ErrQueueFull   = errors.New("session: queue full")
)

// ResultKind says what became of a submit.
type ResultKind int

// Result kinds.
const (
	// ResultOutcome: the server answered with an outcome.
	ResultOutcome ResultKind = iota
	// ResultGone: the server answered 403, 404 or 410.
	ResultGone
	// ResultUnknown: a timeout, network failure or server error.
	ResultUnknown
	// ResultDropped: the submit was not sent.
	ResultDropped
)

// Result is what became of a submit.
type Result struct {
	Kind    ResultKind
	Outcome *halyard.Outcome // ResultOutcome
	Status  int              // ResultGone
	Problem halyard.Problem  // ResultGone
	Err     error            // ResultUnknown
	Reason  DropReason       // ResultDropped
}

// Event is reported by [Queue.Subscribe] for every submit when its result
// is known.
type Event struct {
	Submit halyard.Submit
	Result Result
	// Detached is true when the page that made the submit was closed first.
	Detached bool
}

// Request is what [Queue.Add] needs to know about a submit.
type Request struct {
	Submit halyard.Submit
	// Touches of the action.
	Touches []string
	// Queued is false for an `any` submit, which is sent at once.
	Queued bool
	// Key is the path and subject, for dropping dependent submits.
	Key string
	// ReadSeq is a [Queue.Tick] no later than the data of the confirmed
	// page the submit was made on (spec 7.3, rule 10).
	ReadSeq uint64
	// Ctx cancels the submit while it is not sent. Nil never cancels. Once
	// sent, it is ignored.
	Ctx context.Context
}

// Entry is a submit in a [Queue].
type Entry struct {
	q    *Queue
	req  Request
	done chan struct{}
	res  Result

	// Guarded by the queue's mutex.
	sent      bool
	detached  bool
	sentSeq   uint64
	answerSeq uint64
	stop      func() bool
}

// Submit returns the submit as sent, or as it will be sent. Its
// preconditions change when it is sent (spec 7.3, rule 10).
func (e *Entry) Submit() halyard.Submit {
	e.q.mu.Lock()
	defer e.q.mu.Unlock()
	return e.req.Submit
}

// Wait returns the result once it is known.
func (e *Entry) Wait() Result {
	<-e.done
	return e.res
}

type ownAnswer struct {
	answer halyard.OwnAnswer
	seq    uint64
}

// Queue sends the submits of one client in the order they were made (spec
// 7.3). Make one per client and give it to every [Session] of that client.
// When the user changes, close it and make a new client and queue. Its
// methods are safe for concurrent use.
type Queue struct {
	c       Client
	timeout time.Duration
	limit   int

	mu        sync.Mutex
	waiting   []*Entry
	inFlight  *Entry
	answers   []ownAnswer
	listeners map[int]func(Event)
	nextL     int
	invalid   map[int]func()
	seq       uint64
	closed    bool
}

// NewQueue returns a queue that sends through c.
func NewQueue(c Client, opts QueueOptions) *Queue {
	q := &Queue{c: c, timeout: opts.Timeout, limit: opts.Limit, listeners: map[int]func(Event){}, invalid: map[int]func(){}}
	// A malformed option gets the default, so it cannot turn off a bound.
	if q.timeout == 0 || q.timeout < 0 && q.timeout != NoTimeout {
		q.timeout = DefaultTimeout
	}
	if q.limit <= 0 {
		q.limit = DefaultLimit
	}
	return q
}

// Client returns the queue's client.
func (q *Queue) Client() Client { return q.c }

// Pending returns the submits not sent yet, then the queued one in flight.
func (q *Queue) Pending() []halyard.Submit {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]halyard.Submit, 0, len(q.waiting)+1)
	for _, e := range q.waiting {
		out = append(out, e.req.Submit)
	}
	if q.inFlight != nil {
		out = append(out, q.inFlight.req.Submit)
	}
	return out
}

// Subscribe calls fn for every submit whose result is known; it returns an
// unsubscribe function. fn runs without locks held and must not block long.
func (q *Queue) Subscribe(fn func(Event)) func() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.nextL++
	k := q.nextL
	q.listeners[k] = fn
	return func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		delete(q.listeners, k)
	}
}

// OnInvalidate calls fn when pages fetched early may be out of date (spec
// 10.3): a submit is sent, its result is known, or [Queue.Invalidate] is
// called. fn runs without the queue's lock held. It returns a function that
// removes fn.
func (q *Queue) OnInvalidate(fn func()) func() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.nextL++
	k := q.nextL
	q.invalid[k] = fn
	return func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		delete(q.invalid, k)
	}
}

// Invalidate drops pages fetched early, for example on a user refresh.
func (q *Queue) Invalidate() {
	q.mu.Lock()
	fns := slices.Collect(maps.Values(q.invalid))
	q.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

// Tick returns a number that grows with every call, to order page installs
// and answers.
func (q *Queue) Tick() uint64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.seq++
	return q.seq
}

// Add adds a submit. A queued submit is sent when every queued submit
// before it has its answer; an `any` submit is sent at once. It fails when
// the queue is closed or full, or req.Ctx is done, so the caller shows
// nothing.
func (q *Queue) Add(req Request) (*Entry, error) {
	if req.Ctx != nil {
		if err := req.Ctx.Err(); err != nil {
			return nil, err
		}
	}
	e := &Entry{q: q, req: req, done: make(chan struct{})}
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return nil, ErrQueueClosed
	}
	if !req.Queued {
		q.markSent(e)
		q.mu.Unlock()
		go q.send(e)
		return e, nil
	}
	if len(q.waiting) >= q.limit {
		q.mu.Unlock()
		return nil, ErrQueueFull
	}
	q.waiting = append(q.waiting, e)
	if req.Ctx != nil {
		e.stop = context.AfterFunc(req.Ctx, func() {
			q.drop(func(x *Entry) bool { return x == e || x.req.Key == e.req.Key }, DropCancelled, e)
		})
	}
	next := q.next()
	q.mu.Unlock()
	if next != nil {
		go q.send(next)
	}
	return e, nil
}

// DropPath drops the unsent submits of a page path, for example when it is
// gone.
func (q *Queue) DropPath(path string, reason DropReason) {
	q.drop(func(e *Entry) bool { return e.req.Submit.Path == path }, reason, nil)
}

// Close drops every unsent submit and refuses new ones. The submit in
// flight still gets its answer.
func (q *Queue) Close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.drop(func(*Entry) bool { return true }, DropClosed, nil)
}

// detach marks entries of a closed page.
func (q *Queue) detach(es []*Entry) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, e := range es {
		e.detached = true
	}
}

func (q *Queue) isDetached(e *Entry) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return e.detached
}

func (q *Queue) seqs(e *Entry) (sent, answer uint64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return e.sentSeq, e.answerSeq
}

// drop drops the unsent submits that pred matches; with from, only from
// that submit on.
func (q *Queue) drop(pred func(*Entry) bool, reason DropReason, from *Entry) {
	q.mu.Lock()
	start := 0
	if from != nil {
		start = -1
		for i, e := range q.waiting {
			if e == from {
				start = i
				break
			}
		}
		if start < 0 {
			q.mu.Unlock()
			return
		}
	}
	var out []*Entry
	kept := q.waiting[:start:start]
	for _, e := range q.waiting[start:] {
		if pred(e) {
			out = append(out, e)
		} else {
			kept = append(kept, e)
		}
	}
	q.waiting = kept
	q.mu.Unlock()
	for _, e := range out {
		q.finish(e, Result{Kind: ResultDropped, Reason: reason})
	}
}

// next takes the first waiting submit when none is in flight and marks it
// sent, with its preconditions refreshed (spec 7.3, rule 10). Call it with
// mu held.
func (q *Queue) next() *Entry {
	if q.inFlight != nil || q.closed || len(q.waiting) == 0 {
		return nil
	}
	e := q.waiting[0]
	q.waiting = q.waiting[1:]
	q.inFlight = e
	var own []halyard.OwnAnswer
	for _, a := range q.answers {
		if a.seq > e.req.ReadSeq {
			own = append(own, a.answer)
		}
	}
	if len(e.req.Submit.Preconditions) > 0 {
		e.req.Submit.Preconditions = halyard.RefreshPreconditions(&e.req.Submit, own)
	}
	q.markSent(e)
	return e
}

// markSent records that e is sent. Call it with mu held.
func (q *Queue) markSent(e *Entry) {
	if e.stop != nil {
		e.stop()
	}
	e.sent = true
	q.seq++
	e.sentSeq = q.seq
}

func (q *Queue) send(e *Entry) {
	q.Invalidate()
	r := q.request(e.req.Submit)
	q.Invalidate()
	s := e.req.Submit
	q.mu.Lock()
	q.seq++
	e.answerSeq = q.seq
	if e.req.Queued {
		if q.inFlight == e {
			q.inFlight = nil
		}
		if r.Kind == ResultOutcome && r.Outcome.Outcome == halyard.Stored {
			q.answers = append(q.answers, ownAnswer{halyard.OwnAnswer{Submit: s, Touches: e.req.Touches, Outcome: *r.Outcome}, e.answerSeq})
			if len(q.answers) > q.limit {
				q.answers = q.answers[1:]
			}
		}
	}
	q.mu.Unlock()
	if e.req.Queued && r.Kind == ResultOutcome && r.Outcome.Outcome == halyard.Refused {
		q.drop(func(x *Entry) bool { return x.req.Key == e.req.Key }, DropRefused, nil)
	}
	if r.Kind == ResultUnknown {
		q.drop(func(*Entry) bool { return true }, DropUnknown, nil)
	}
	if r.Kind == ResultGone {
		q.DropPath(s.Path, DropGone)
	}
	// The next submit goes out before this result is handled or reported,
	// so neither holds up the queue (spec 7.3, rule 3).
	if e.req.Queued {
		q.mu.Lock()
		next := q.next()
		q.mu.Unlock()
		if next != nil {
			go q.send(next)
		}
	}
	q.finish(e, r)
}

// request sends one submit and sorts its answer (spec 7.3). A sent submit
// cannot be cancelled, so it runs on its own context with the timeout.
func (q *Queue) request(s halyard.Submit) Result {
	ctx := context.Background()
	if q.timeout != NoTimeout {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, q.timeout)
		defer cancel()
	}
	out, err := q.c.Submit(ctx, &s)
	if err == nil {
		if out == nil || out.Outcome != halyard.Stored && out.Outcome != halyard.Refused {
			return Result{Kind: ResultUnknown, Err: errors.New("session: malformed outcome")}
		}
		return Result{Kind: ResultOutcome, Outcome: out}
	}
	if pe, ok := errors.AsType[*client.ProblemError](err); ok && pe.Status >= 400 && pe.Status < 500 {
		if halyard.StreamStatus(pe.Status) == halyard.StreamGone {
			return Result{Kind: ResultGone, Status: pe.Status, Problem: pe.Problem}
		}
		p := pe.Problem
		if p.Code == "" {
			p.Code = halyard.CodeInvalid
		}
		return Result{Kind: ResultOutcome, Outcome: &halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{p}}}
	}
	return Result{Kind: ResultUnknown, Err: err}
}

func (q *Queue) finish(e *Entry, r Result) {
	q.mu.Lock()
	if e.stop != nil {
		e.stop()
	}
	e.res = r
	ev := Event{Submit: e.req.Submit, Result: r, Detached: e.detached}
	ls := make([]func(Event), 0, len(q.listeners))
	for _, fn := range q.listeners {
		ls = append(ls, fn)
	}
	q.mu.Unlock()
	close(e.done)
	for _, fn := range ls {
		fn(ev)
	}
}
