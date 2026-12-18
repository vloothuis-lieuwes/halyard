// Package session holds Halyard pages and keeps them fresh (spec 7.3, 9).
// A [Queue] sends the submits of one client in order; a [Session] holds one
// page on that queue. A session keeps the confirmed page and the submits
// the confirmed page does not yet reflect. The page to show is the
// confirmed page with their optimistic changes applied in the order made.
// It has no UI: a client reads a [Snapshot] after each change.
package session

import (
	"context"
	"errors"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/frame"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

// Client is what a queue and its sessions need from the server.
// [*client.Client] has it.
type Client interface {
	Page(ctx context.Context, path string) (*halyard.Page, error)
	Submit(ctx context.Context, s *halyard.Submit) (*halyard.Outcome, error)
	// StreamOpened reads frames as [client.Client.StreamOpened] does,
	// calling opened once the server accepts the stream.
	StreamOpened(ctx context.Context, path, position string, opened func(), fn func(*halyard.Frame) error) error
}

// State is the state of the stream in [Session.Watch].
type State string

// Stream states.
const (
	Idle         State = "idle"
	Connecting   State = "connecting"
	Live         State = "live"
	Reconnecting State = "reconnecting"
	// Static means the page has no live updates (a 204 on the stream).
	Static State = "static"
)

// Errors of [Session.Submit].
var (
	ErrGone     = errors.New("session: page gone")
	ErrNoPage   = errors.New("session: page not loaded")
	ErrNoSubmit = errors.New("session: action is not a submit")
	ErrClosed   = errors.New("session: closed")
)

// Options tune a session. The zero value is usable.
type Options struct {
	// Types gives the prop types of block types, for optimistic set
	// (spec 6.7). Nil knows the baseline only.
	Types PropTypes
	// Backoff returns the wait before reconnect attempt n, from 0. The
	// default doubles from 500ms up to 30s with up to 20% downward jitter.
	Backoff func(n int) time.Duration
	// OnChange is called after every change, without locks held. It must
	// not block for long.
	OnChange func()
	// OnNotice is called with the cleaned notice of a stored outcome
	// (spec 7.3 rule 19), once its frame is applied or its page fetched and
	// after its focus is set, without locks held. A UI announces it to
	// assistive technology, for example in a polite live region. Submits of
	// a closed page are not announced here: [Queue.Subscribe] reports them,
	// and [halyard.NoticeOf] gives their notice.
	OnNotice func(notice string)
}

// Performance says where an action is performed and with which values.
type Performance struct {
	Subject, Target, Field string
	Values                 halyard.SubmitValues
	// Subjects are the block ids of a bulk action, instead of Subject
	// (spec 6.8). Target goes with them for a bulk drop. Each subject's
	// preconditions are sent as SubjectPreconditions.
	Subjects []string
	// Read is the page the user's input came from, from [Session.Read] when
	// the input started. Preconditions come from it, so a stream frame that
	// arrives meanwhile lends no token (spec 6.5.4, 7.3 rule 11). Nil: the
	// confirmed page at submit.
	Read *ReadPoint
	// Stack is the client's screen stack to send with the submit, oldest
	// first, the submit's screen last (spec 7, 10.1). Nil sends none.
	Stack []halyard.Screen
}

// ReadPoint is a confirmed page and its read point (spec 7.3, rule 10).
type ReadPoint struct {
	Page *halyard.Page
	Seq  uint64
}

// Read returns the confirmed page and its read point, or nil before a page
// is loaded. Take it when the user starts an input whose tokens a later
// submit sends.
func (s *Session) Read() *ReadPoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.confirmed == nil {
		return nil
	}
	return &ReadPoint{Page: s.confirmed, Seq: s.readSeq}
}

// Snapshot is the state of a session at one moment. Its pages are copies
// the caller may keep.
type Snapshot struct {
	Path string
	// Page is the page to show; nil until loaded.
	Page *halyard.Page
	// Confirmed is the page as the server last confirmed it.
	Confirmed *halyard.Page
	// Pending is the number of submits the confirmed page does not yet
	// reflect.
	Pending int
	// Problems of refused submits, per subject, until a new submit on that
	// subject (spec 7.3).
	Problems []halyard.Problem
	// Warnings of stored submits, per subject, until a new submit on that
	// subject.
	Warnings []halyard.Problem
	// Gone is set when the page is no longer available (spec 9).
	Gone *halyard.Problem
	// Focus is the id the last outcome asked to select, while it is on the
	// page. See [Session.TakeFocus].
	Focus  string
	Stream State
	// Err is the last stream or fetch error, cleared when the stream opens.
	Err error
}

// bySubject holds problems per subject, in the order the subjects came.
type bySubject []struct {
	subject  string
	problems []halyard.Problem
}

func (b *bySubject) set(subject string, ps []halyard.Problem) {
	b.del(subject)
	*b = append(*b, struct {
		subject  string
		problems []halyard.Problem
	}{subject, ps})
}

func (b *bySubject) del(subject string) {
	*b = slices.DeleteFunc(*b, func(x struct {
		subject  string
		problems []halyard.Problem
	}) bool {
		return x.subject == subject
	})
}

func (b bySubject) all() []halyard.Problem {
	var out []halyard.Problem
	for _, x := range b {
		out = append(out, x.problems...)
	}
	return out
}

// fetchWait is a fetch that waits its turn (spec 7.3, rule 15).
type fetchWait struct {
	settle  []*Entry
	forPage bool
	done    chan struct{}
	err     error
}

// Session holds one page. Its methods are safe for concurrent use.
type Session struct {
	q    *Queue
	c    Client
	path string
	opts Options
	// life ends when the session is closed; fetches run on it.
	life context.Context
	end  context.CancelFunc

	mu sync.Mutex
	// tail is closed when the last step in order is done.
	tail chan struct{}
	// steps counts the places taken in the order; tests wait on it.
	steps     int
	confirmed *halyard.Page
	page      *halyard.Page
	entries   []*Entry
	problems  bySubject
	warnings  bySubject
	gone      *halyard.Problem
	focus     string
	state     State
	err       error
	stop      context.CancelFunc
	waiting   *fetchWait
	// readSeq is a tick no later than the data of the confirmed page;
	// newestSeq the latest tick of what the confirmed page holds.
	readSeq, newestSeq uint64
	made               int
	madeOf             map[*Entry]int
	closed             bool
	// retry wakes a stream that waits in its reconnect backoff.
	retry chan struct{}
}

// New returns a session for the page at path, sending submits through q.
func New(q *Queue, path string, opts Options) *Session {
	if opts.Backoff == nil {
		opts.Backoff = func(n int) time.Duration {
			delay := min(30*time.Second, 500*time.Millisecond<<min(n, 16))
			return delay - rand.N(delay/5)
		}
	}
	life, end := context.WithCancel(context.Background())
	return &Session{q: q, c: q.Client(), path: path, opts: opts, state: Idle, madeOf: map[*Entry]int{}, life: life, end: end, retry: make(chan struct{}, 1)}
}

// Path returns the page path.
func (s *Session) Path() string { return s.path }

// Snapshot returns the current state.
func (s *Session) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := Snapshot{
		Path: s.path, Pending: len(s.entries), Problems: s.problems.all(), Warnings: s.warnings.all(),
		Focus: s.focus, Stream: s.state, Err: s.err,
	}
	if s.page != nil {
		out.Page = page.Clone(s.page)
	}
	if s.confirmed != nil {
		out.Confirmed = page.Clone(s.confirmed)
	}
	if s.gone != nil {
		g := *s.gone
		out.Gone = &g
	}
	return out
}

// TakeFocus returns the focus and clears it, so a UI selects each focus once.
func (s *Session) TakeFocus() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.focus
	s.focus = ""
	return f
}

// update runs fn under the lock, recomputes the shown page and notifies.
func (s *Session) update(fn func()) {
	s.mu.Lock()
	fn()
	if s.confirmed == nil {
		s.page = nil
	} else {
		subs := make([]halyard.Submit, len(s.entries))
		for i, e := range s.entries {
			subs[i] = e.Submit()
		}
		s.page = Display(s.confirmed, subs, s.opts.Types)
	}
	s.mu.Unlock()
	if s.opts.OnChange != nil {
		s.opts.OnChange()
	}
}

// reserve takes the next place in the order of this page's steps. The step
// waits for prev, then closes done.
func (s *Session) reserve() (prev, done chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, done = s.tail, make(chan struct{})
	s.tail = done
	s.steps++
	return prev, done
}

// serial runs fn after every earlier frame, fetch and outcome of this page.
// fn must not call serial. When ctx ends first, fn does not run and serial
// returns ctx's error; the place in the order is still released only after
// the earlier steps, so the order holds.
func (s *Session) serial(ctx context.Context, fn func()) error {
	prev, done := s.reserve()
	if prev != nil {
		select {
		case <-prev:
		case <-ctx.Done():
			go func() {
				<-prev
				close(done)
			}()
			return ctx.Err()
		}
	}
	defer close(done)
	fn()
	return nil
}

// fetchCtx bounds a fetch by the session's life and the queue's timeout.
func (s *Session) fetchCtx() (context.Context, context.CancelFunc) {
	if s.q.timeout == NoTimeout {
		return context.WithCancel(s.life)
	}
	return context.WithTimeout(s.life, s.q.timeout)
}

// remove drops settled entries. Call it with mu held.
func (s *Session) remove(settle []*Entry) {
	if len(settle) > 0 {
		s.entries = slices.DeleteFunc(s.entries, func(e *Entry) bool { return slices.Contains(settle, e) })
	}
}

type source struct {
	fetched uint64 // a fetch requested at this tick
	from    *Entry // the outcome frame of this submit
}

// install installs a new confirmed page and drops the changes it confirms,
// in one step (spec 7.3, rule 16). src says where the page came from. The
// read point moves only to a tick no later than the page's data: a fetch's
// request, a submit's sending. A stream frame (zero src) may show the page
// from before an answer that arrived first, so it does not move it.
func (s *Session) install(p *halyard.Page, settle []*Entry, src source) {
	now := s.q.Tick()
	var sent, answer uint64
	if src.from != nil {
		sent, answer = s.q.seqs(src.from)
	}
	s.update(func() {
		s.confirmed = p
		switch {
		case src.from != nil:
			s.readSeq = max(s.readSeq, sent)
			s.newestSeq = max(s.newestSeq, answer)
		case src.fetched != 0:
			s.readSeq = max(s.readSeq, src.fetched)
			s.newestSeq = max(s.newestSeq, now)
		default:
			s.newestSeq = max(s.newestSeq, now)
		}
		s.remove(settle)
		ids := map[string]bool{p.Subject: true}
		for i := range p.Blocks {
			ids[p.Blocks[i].ID] = true
		}
		for i := range p.Markup {
			ids[p.Markup[i].ID] = true
		}
		for _, b := range []*bySubject{&s.problems, &s.warnings} {
			*b = slices.DeleteFunc(*b, func(x struct {
				subject  string
				problems []halyard.Problem
			}) bool {
				return !ids[x.subject]
			})
		}
	})
}

// Load fetches the page and replaces the confirmed page.
func (s *Session) Load(ctx context.Context) error {
	if s.isClosed() {
		return ErrClosed
	}
	var err error
	if serr := s.serial(ctx, func() {
		fetched := s.q.Tick()
		var p *halyard.Page
		if p, err = s.fetch(ctx); err == nil {
			s.install(p, nil, source{fetched: fetched})
		}
	}); serr != nil {
		return serr
	}
	return err
}

// fetch gets and checks the page. An answer that makes the page gone sets
// gone.
func (s *Session) fetch(ctx context.Context) (*halyard.Page, error) {
	p, err := s.c.Page(ctx, s.path)
	if err != nil {
		if pe := goneProblem(err); pe != nil {
			s.setGone(*pe)
		}
		return nil, err
	}
	if err := page.Validate(p); err != nil {
		return nil, err
	}
	return p, nil
}

// goneProblem returns the problem of an answer that makes the page gone.
func goneProblem(err error) *halyard.Problem {
	pe, ok := errors.AsType[*client.ProblemError](err)
	if !ok || client.StreamStatus(pe.Status) != client.StreamGone {
		return nil
	}
	p := pe.Problem
	if p.Code == "" {
		p.Code = halyard.CodeNotFound
	}
	return &p
}

// requestFetch fetches the page after the steps already in order (spec
// 7.3, rule 15). At most one fetch waits: a request while one waits joins
// it. A fetch that already runs is never joined, because it may miss a
// write. settle are submits whose changes the fetched page confirms; a
// failed fetch drops them too.
func (s *Session) requestFetch(settle []*Entry) *fetchWait {
	s.mu.Lock()
	if w := s.waiting; w != nil {
		if len(settle) == 0 {
			w.forPage = true
		}
		w.settle = append(w.settle, settle...)
		s.mu.Unlock()
		return w
	}
	w := &fetchWait{settle: slices.Clone(settle), forPage: len(settle) == 0, done: make(chan struct{})}
	s.waiting = w
	prev, done := s.tail, make(chan struct{})
	s.tail = done
	s.steps++
	s.mu.Unlock()
	go func() {
		defer close(done)
		defer close(w.done)
		if prev != nil {
			<-prev
		}
		s.runFetch(w)
	}()
	return w
}

func (s *Session) runFetch(w *fetchWait) {
	s.mu.Lock()
	if s.waiting == w {
		s.waiting = nil
	}
	settle, forPage, gone := w.settle, w.forPage, s.gone != nil
	s.mu.Unlock()
	// A fetch only for the outcomes of a closed page is not made (spec 7.3).
	onlyDetached := !forPage
	for _, e := range settle {
		if !s.q.isDetached(e) {
			onlyDetached = false
		}
	}
	if gone || onlyDetached {
		s.update(func() { s.remove(settle) })
		return
	}
	fetched := s.q.Tick()
	ctx, cancel := s.fetchCtx()
	defer cancel()
	p, err := s.fetch(ctx)
	if err != nil {
		s.update(func() { s.remove(settle) })
		if goneProblem(err) == nil {
			w.err = err
		}
		return
	}
	s.install(p, settle, source{fetched: fetched})
}

// Apply applies a stream frame to the confirmed page (spec 9). A frame at
// the confirmed position changes nothing. A reload frame or a frame the
// page cannot take fetches the page again; a gone frame sets gone. A frame
// that arrives while a fetch waits is covered by that fetch.
func (s *Session) Apply(ctx context.Context, f *halyard.Frame) error {
	var w *fetchWait
	if err := s.serial(ctx, func() {
		s.mu.Lock()
		conf, gone, waiting := s.confirmed, s.gone != nil || s.closed, s.waiting != nil
		s.mu.Unlock()
		switch {
		case gone:
		case conf == nil || f.Reload:
			w = s.requestFetch(nil)
		case f.Gone != nil:
			s.setGone(*f.Gone)
		case waiting || f.Position == conf.Position:
		default:
			w = s.take(conf, f, nil, nil)
		}
	}); err != nil {
		return err
	}
	if w == nil {
		return nil
	}
	select {
	case <-w.done:
		return w.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// take applies frame f to conf, or fetches when it does not apply.
func (s *Session) take(conf *halyard.Page, f *halyard.Frame, settle []*Entry, from *Entry) *fetchWait {
	next, err := frame.ApplyFrame(conf, f)
	if errors.Is(err, frame.ErrGone) {
		s.update(func() { s.remove(settle) })
		g := halyard.Problem{Code: halyard.CodeNotFound}
		if f.Gone != nil {
			g = *f.Gone
		}
		s.setGone(g)
		return nil
	}
	if err == nil {
		err = page.Validate(next)
	}
	if err != nil {
		// A frame the page cannot take, or one that makes it invalid, fetches.
		return s.requestFetch(settle)
	}
	s.install(next, settle, source{from: from})
	return nil
}

func (s *Session) setGone(p halyard.Problem) {
	s.update(func() {
		s.gone = &p
		s.focus = ""
		s.state = Idle
		if s.stop != nil {
			s.stop()
		}
	})
	s.q.DropPath(s.path, DropGone)
}

func (s *Session) setState(st State, err error, clearErr bool) {
	s.mu.Lock()
	same := s.state == st && (err == nil || s.err == err) && !clearErr
	s.mu.Unlock()
	if same {
		return
	}
	s.update(func() {
		if s.gone == nil {
			s.state = st
		}
		if err != nil || clearErr {
			s.err = err
		}
	})
}

// Watch loads the page if needed and applies stream frames until ctx ends,
// [Session.Close] is called, the page is gone or it is static. Starting a
// second watch stops the first.
func (s *Session) Watch(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	if s.stop != nil {
		s.stop()
	}
	s.stop = cancel
	s.mu.Unlock()
	defer cancel()

	if s.isClosed() {
		return
	}
	attempt := 0
	s.setState(Connecting, nil, false)
	for ctx.Err() == nil && !s.isGone() {
		var openedAt time.Time
		err := s.follow(ctx, func() {
			if openedAt.IsZero() {
				openedAt = time.Now()
			}
		})
		if !openedAt.IsZero() && time.Since(openedAt) >= 10*time.Second {
			attempt = 0
		}
		if errors.Is(err, client.ErrStatic) {
			s.setState(Static, nil, true)
			return
		}
		if ctx.Err() != nil || s.isGone() {
			break
		}
		if pe := goneProblem(err); pe != nil {
			s.setGone(*pe)
			return
		}
		// Discard retries from before this wait. Once we announce the
		// backoff, even a synchronous Retry from OnChange must wake it.
		select {
		case <-s.retry:
		default:
		}
		s.setState(Reconnecting, err, false)
		select {
		case <-ctx.Done():
		case <-s.retry:
		case <-time.After(s.opts.Backoff(attempt)):
		}
		attempt++
	}
	s.setState(Idle, nil, false)
}

// Retry ends the wait of a stream that waits to reconnect, so it
// reconnects at once (spec 11, stream status). It does nothing when the
// stream does not wait. The backoff counter is kept: a stream that fails
// again waits longer, unless it stayed open for at least 10 seconds.
func (s *Session) Retry() {
	select {
	case s.retry <- struct{}{}:
	default:
	}
}

func (s *Session) follow(ctx context.Context, opened func()) error {
	s.mu.Lock()
	cur := s.confirmed
	s.mu.Unlock()
	if cur == nil {
		if err := s.Load(ctx); err != nil {
			return err
		}
		s.mu.Lock()
		cur = s.confirmed
		s.mu.Unlock()
	}
	open := func() {
		opened()
		s.setState(Live, nil, true)
	}
	err := s.c.StreamOpened(ctx, s.path, cur.Position, open, func(f *halyard.Frame) error {
		open()
		return s.Apply(ctx, f)
	})
	if err == nil && !s.isGone() {
		// The server closed the stream: reconnect.
		return errors.New("session: stream closed")
	}
	return err
}

func (s *Session) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *Session) isGone() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gone != nil
}

// Close stops [Session.Watch] and any fetch, clears problems and warnings,
// and detaches the page from its submits. The queue still sends them and
// reports their answers (spec 7.3); their changes are no longer shown and
// their frames are not applied. A closed session takes no new submit,
// frame or load.
func (s *Session) Close() {
	s.mu.Lock()
	s.closed = true
	es := slices.Clone(s.entries)
	s.mu.Unlock()
	// Detach first, so a result that arrives now is reported as detached.
	s.q.detach(es)
	s.end()
	s.update(func() {
		if s.stop != nil {
			s.stop()
		}
		s.entries = slices.DeleteFunc(s.entries, func(e *Entry) bool { return slices.Contains(es, e) })
		s.problems, s.warnings = nil, nil
	})
}

// Submit sends action through the queue and shows its optimistic change
// until the server confirms or refuses it (spec 7.3). A queued submit is
// sent after every queued submit made before it, unless the action has
// order "any" and no touches. It returns the outcome once it is handled:
// its frame applied, or the page fetched again. Then focus is set when the
// outcome names an id on the page and this was the page's latest submit.
//
// It returns a [*Dropped] when the submit was not sent (ctx's error when the
// caller cancelled it), a [*Unknown] when
// its result is unknown (the page is then fetched again in the background),
// and a [*client.ProblemError] for an answer of 403, 404 or 410, which also
// makes the page gone. ctx cancels the submit, with the later queued
// submits on the same subject, while it is not sent; the call then returns
// ctx's error. Once sent, ctx is ignored.
func (s *Session) Submit(ctx context.Context, a *halyard.Action, perf Performance) (*halyard.Outcome, error) {
	if a.Kind != halyard.KindSubmit {
		return nil, ErrNoSubmit
	}
	s.mu.Lock()
	from, gone, readSeq, closed := s.confirmed, s.gone != nil, s.readSeq, s.closed
	s.mu.Unlock()
	if closed {
		return nil, ErrClosed
	}
	if gone {
		return nil, ErrGone
	}
	if from == nil {
		return nil, ErrNoPage
	}
	sub := halyard.Submit{Path: from.Path, Position: from.Position, Action: a.ID, Values: perf.Values}
	if n := len(perf.Stack); n > 0 {
		sub.Stack = halyard.Stack(slices.Clone(perf.Stack[max(0, n-halyard.MaxStack):]))
	}
	pageFrom := from
	if perf.Read != nil && perf.Read.Page != nil {
		pageFrom, readSeq = perf.Read.Page, min(readSeq, perf.Read.Seq)
	}
	if len(perf.Subjects) > 0 {
		sub.Subjects, sub.Target = slices.Clone(perf.Subjects), perf.Target
		if len(a.Touches) > 0 {
			if r, err := action.NewResolver(pageFrom); err == nil {
				for _, id := range perf.Subjects {
					if pre := r.Preconditions(a, id); len(pre) > 0 {
						if sub.SubjectPreconditions == nil {
							sub.SubjectPreconditions = map[string]map[string]string{}
						}
						sub.SubjectPreconditions[id] = pre
					}
				}
			}
		}
	}
	// A form action's subject is its form, wherever it is drawn (spec 6.5).
	if form := action.FormOf(a); form != "" && len(perf.Subjects) == 0 {
		perf.Subject = form
	}
	// A change of an autosave action touches only its input's field, and its
	// subject is the form and the input (spec 6.5.4).
	var changed []string
	touches := a.Touches
	if len(perf.Subjects) == 0 && perf.Subject != "" {
		if r, err := action.NewResolver(from); err == nil {
			if auto := r.AutosaveAction(perf.Subject); auto != nil && auto.ID == a.ID {
				changed = slices.Sorted(maps.Keys(perf.Values))
				touches = slices.DeleteFunc(slices.Clone(a.Touches), func(f string) bool { return !slices.Contains(changed, f) })
			}
		}
	}
	if len(perf.Subjects) == 0 {
		sub.Subject, sub.Target, sub.Field = perf.Subject, perf.Target, perf.Field
		if perf.Subject != "" && len(a.Touches) > 0 {
			if r, err := action.NewResolver(pageFrom); err == nil {
				if pre := r.PreconditionsFor(a, perf.Subject, changed); len(pre) > 0 {
					sub.Preconditions = pre
				}
			}
		}
	}
	// A bulk submit has no subject; it counts as having the page's (spec 7.3).
	subject := sub.Subject
	if subject == "" {
		subject = from.Subject
	}
	key := from.Path + "\n" + subject
	if changed != nil {
		key += "\n" + strings.Join(changed, "\n")
	}
	e, err := s.q.Add(Request{
		Submit: sub, Touches: touches, Queued: changed != nil || len(touches) > 0 || a.Order != "any",
		Key: key, ReadSeq: readSeq, Ctx: ctx,
	})
	if err != nil {
		return nil, err
	}
	s.update(func() {
		if s.closed {
			// Closed while this submit was being added: it belongs to no
			// open page, so it is reported as detached.
			s.q.detach([]*Entry{e})
			return
		}
		s.made++
		s.madeOf[e] = s.made
		s.entries = append(s.entries, e)
		s.problems.del(subject)
		s.warnings.del(subject)
		s.focus = ""
	})
	return s.handle(ctx, e, e.Wait(), subject)
}

// handle handles a submit's result (spec 7.3).
func (s *Session) handle(ctx context.Context, e *Entry, r Result, subject string) (*halyard.Outcome, error) {
	defer s.update(func() { delete(s.madeOf, e) })
	detached := s.q.isDetached(e)
	switch r.Kind {
	case ResultDropped:
		s.update(func() { s.remove([]*Entry{e}) })
		if r.Reason == DropCancelled && ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &Dropped{Reason: r.Reason, Submit: e.Submit()}
	case ResultGone:
		s.update(func() { s.remove([]*Entry{e}) })
		if !detached && !s.isGone() {
			s.setGone(goneOf(r.Problem))
		}
		return nil, &client.ProblemError{Status: r.Status, Problem: r.Problem}
	case ResultUnknown:
		if detached {
			s.update(func() { s.remove([]*Entry{e}) })
		} else {
			w := s.requestFetch([]*Entry{e})
			go func() {
				<-w.done
				if w.err != nil {
					s.update(func() { s.err = w.err })
				}
			}()
		}
		return nil, &Unknown{Err: r.Err}
	}
	out := r.Outcome
	if detached {
		return out, nil
	}
	// An outcome comes from the server: keep only problems with a code.
	warnings, refused := withCode(out.Warnings), withCode(out.Refused)
	s.update(func() {
		if out.Outcome == halyard.Stored {
			if len(warnings) > 0 {
				s.warnings.set(subject, warnings)
			}
		} else if _, ask := action.NeedsInput(out); !ask && len(refused) > 0 {
			// A needs_input refusal is not an error: the caller opens its
			// to as a task (spec 7.2).
			s.problems.set(subject, refused)
		}
	})
	f := out.Frame
	if f == nil && out.Outcome == halyard.Stored {
		f = &halyard.Frame{Position: e.Submit().Position, Reload: true}
	}
	if f == nil {
		s.update(func() { s.remove([]*Entry{e}) })
	} else {
		var w *fetchWait
		sent, _ := s.q.seqs(e)
		// On the session's life: a closed page applies no frame.
		_ = s.serial(s.life, func() {
			s.mu.Lock()
			conf, gone, waiting, newest := s.confirmed, s.gone != nil, s.waiting != nil, s.newestSeq
			s.mu.Unlock()
			switch {
			case gone || s.isClosed() || s.q.isDetached(e):
				s.update(func() { s.remove([]*Entry{e}) })
			case conf == nil || f.Reload:
				w = s.requestFetch([]*Entry{e})
			case f.Gone != nil:
				s.update(func() { s.remove([]*Entry{e}) })
				s.setGone(*f.Gone)
			case f.Position == conf.Position:
				s.update(func() { s.remove([]*Entry{e}) })
			case waiting || newest > sent:
				// The frame may be older than the page: the page took a stream
				// frame, a fetch or a later answer after this submit was sent.
				w = s.requestFetch([]*Entry{e})
			default:
				w = s.take(conf, f, []*Entry{e}, e)
			}
		})
		if w != nil {
			// The write is stored even when the fetch after it fails; keep the
			// error where stream errors go, so a caller does not send it again.
			<-w.done
			if w.err != nil {
				s.update(func() { s.err = w.err })
			}
		}
	}
	if out.Focus != "" {
		s.update(func() {
			if s.gone == nil && !s.q.isDetached(e) && s.madeOf[e] == s.made && s.page != nil && onPage(s.page, out.Focus) {
				s.focus = out.Focus
			}
		})
	}
	if n := halyard.NoticeOf(out); n != "" && s.opts.OnNotice != nil && !s.q.isDetached(e) {
		s.opts.OnNotice(n)
	}
	return out, nil
}

func goneOf(p halyard.Problem) halyard.Problem {
	if p.Code == "" {
		p.Code = halyard.CodeNotFound
	}
	return p
}

func withCode(ps []halyard.Problem) []halyard.Problem {
	return slices.DeleteFunc(slices.Clone(ps), func(p halyard.Problem) bool { return p.Code == "" })
}

func onPage(p *halyard.Page, id string) bool {
	return slices.ContainsFunc(p.Blocks, func(b halyard.Block) bool { return b.ID == id }) ||
		slices.ContainsFunc(p.Markup, func(m halyard.Markup) bool { return m.ID == id })
}
