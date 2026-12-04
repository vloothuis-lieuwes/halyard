// Package session holds one Halyard page and keeps it fresh (spec 7.3, 9).
// It keeps the confirmed page and the submits that have no outcome yet. The
// page to show is the confirmed page with their optimistic changes applied
// in order. It has no UI: a client reads a [Snapshot] after each change.
package session

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
)

// Client is what a session needs from the server. [*client.Client] has it.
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
)

// Options tune a session. The zero value is usable.
type Options struct {
	// Types gives the prop types of block types, for optimistic set
	// (spec 6.7). Nil knows the baseline only.
	Types halyard.PropTypes
	// Backoff returns the wait before reconnect attempt n, from 0. The
	// default doubles from 500ms up to 30s.
	Backoff func(n int) time.Duration
	// OnChange is called after every change, without locks held. It must
	// not block for long.
	OnChange func()
}

// Performance says where an action is performed and with which values.
type Performance struct {
	Subject, Target, Field string
	Values                 map[string]any
}

// Snapshot is the state of a session at one moment. Its pages are copies
// the caller may keep.
type Snapshot struct {
	Path string
	// Page is the page to show; nil until loaded.
	Page *halyard.Page
	// Confirmed is the page as the server last confirmed it.
	Confirmed *halyard.Page
	// Pending is the number of submits without an outcome.
	Pending int
	// Problems of the last refused submit.
	Problems []halyard.Problem
	// Warnings of the last stored submit.
	Warnings []halyard.Problem
	// Gone is set when the page is no longer available (spec 9).
	Gone *halyard.Problem
	// Focus is the id the last outcome asked to select, while it is on the
	// page. See [Session.TakeFocus].
	Focus  string
	Stream State
	// Err is the last stream or reload error, cleared when the stream opens.
	Err error
}

type pending struct {
	key int
	s   halyard.Submit
}

// Session holds one page. Its methods are safe for concurrent use.
type Session struct {
	c    Client
	path string
	opts Options

	// seq runs the changes of the confirmed page one at a time, in order.
	seq sync.Mutex

	mu        sync.Mutex
	confirmed *halyard.Page
	page      *halyard.Page
	sent      []pending
	nextKey   int
	problems  []halyard.Problem
	warnings  []halyard.Problem
	gone      *halyard.Problem
	focus     string
	state     State
	err       error
	stop      context.CancelFunc
}

// New returns a session for the page at path.
func New(c Client, path string, opts Options) *Session {
	if opts.Backoff == nil {
		opts.Backoff = func(n int) time.Duration {
			return min(30*time.Second, 500*time.Millisecond<<min(n, 16))
		}
	}
	return &Session{c: c, path: path, opts: opts, state: Idle}
}

// Path returns the page path.
func (s *Session) Path() string { return s.path }

// Snapshot returns the current state.
func (s *Session) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := Snapshot{
		Path: s.path, Pending: len(s.sent), Problems: slices.Clone(s.problems), Warnings: slices.Clone(s.warnings),
		Focus: s.focus, Stream: s.state, Err: s.err,
	}
	if s.page != nil {
		out.Page = halyard.Clone(s.page)
	}
	if s.confirmed != nil {
		out.Confirmed = halyard.Clone(s.confirmed)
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
		subs := make([]halyard.Submit, len(s.sent))
		for i, p := range s.sent {
			subs[i] = p.s
		}
		s.page = halyard.Display(s.confirmed, subs, s.opts.Types)
	}
	s.mu.Unlock()
	if s.opts.OnChange != nil {
		s.opts.OnChange()
	}
}

// Load fetches the page and replaces the confirmed page.
func (s *Session) Load(ctx context.Context) error {
	s.seq.Lock()
	defer s.seq.Unlock()
	return s.fetch(ctx)
}

func (s *Session) fetch(ctx context.Context) error {
	p, err := s.c.Page(ctx, s.path)
	if err != nil {
		if pe := goneProblem(err); pe != nil {
			s.setGone(*pe)
		}
		return err
	}
	if err := halyard.Validate(p); err != nil {
		return err
	}
	s.update(func() { s.confirmed = p })
	return nil
}

// goneProblem returns the problem of an answer that makes the page gone.
func goneProblem(err error) *halyard.Problem {
	var pe *client.ProblemError
	if !errors.As(err, &pe) || halyard.StreamStatus(pe.Status) != halyard.StreamGone {
		return nil
	}
	p := pe.Problem
	if p.Code == "" {
		p.Code = halyard.CodeNotFound
	}
	return &p
}

// Apply applies a frame to the confirmed page. Frames apply one at a time,
// in the order given.
func (s *Session) Apply(ctx context.Context, f *halyard.Frame) error {
	s.seq.Lock()
	defer s.seq.Unlock()
	return s.apply(ctx, f)
}

func (s *Session) apply(ctx context.Context, f *halyard.Frame) error {
	s.mu.Lock()
	cur, gone := s.confirmed, s.gone != nil
	s.mu.Unlock()
	if gone {
		return nil
	}
	if f.Gone != nil {
		s.setGone(*f.Gone)
		return nil
	}
	if cur == nil {
		return s.fetch(ctx)
	}
	next, err := halyard.ApplyFrame(cur, f)
	if err == nil {
		err = halyard.Validate(next)
	}
	if err != nil {
		// A frame the page cannot take, or one that makes it invalid, reloads.
		return s.fetch(ctx)
	}
	s.update(func() { s.confirmed = next })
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

	attempt := 0
	s.setState(Connecting, nil, false)
	for ctx.Err() == nil && !s.isGone() {
		err := s.follow(ctx, func() { attempt = 0 })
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
		s.setState(Reconnecting, err, false)
		select {
		case <-ctx.Done():
		case <-time.After(s.opts.Backoff(attempt)):
		}
		attempt++
	}
	s.setState(Idle, nil, false)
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

func (s *Session) isGone() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gone != nil
}

// Close stops [Session.Watch].
func (s *Session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop != nil {
		s.stop()
	}
}

// Submit sends action and shows its optimistic change while it is pending
// (spec 7.3). A failed request drops the change and returns the error.
// The submit runs on its own context derived from ctx without its
// cancellation, so a UI that moves on does not cancel a submit in flight.
func (s *Session) Submit(ctx context.Context, a *halyard.Action, perf Performance) (*halyard.Outcome, error) {
	if a.Kind != halyard.KindSubmit {
		return nil, ErrNoSubmit
	}
	s.mu.Lock()
	from, gone := s.confirmed, s.gone != nil
	s.mu.Unlock()
	if gone {
		return nil, ErrGone
	}
	if from == nil {
		return nil, ErrNoPage
	}
	sub := halyard.Submit{
		Path: from.Path, Position: from.Position, Action: a.ID,
		Subject: perf.Subject, Target: perf.Target, Field: perf.Field, Values: perf.Values,
	}
	if perf.Subject != "" && len(a.Touches) > 0 {
		if r, err := halyard.NewResolver(from); err == nil {
			if pre := r.Preconditions(a, perf.Subject); len(pre) > 0 {
				sub.Preconditions = pre
			}
		}
	}
	var key int
	s.update(func() {
		s.nextKey++
		key = s.nextKey
		s.sent = append(s.sent, pending{key, sub})
		s.problems = nil
		s.focus = ""
	})
	drop := func() {
		s.sent = slices.DeleteFunc(s.sent, func(p pending) bool { return p.key == key })
	}
	out, err := s.c.Submit(context.WithoutCancel(ctx), &sub)
	if err != nil {
		s.update(drop)
		return nil, err
	}

	s.seq.Lock()
	defer s.seq.Unlock()
	frame := out.Frame
	s.update(func() {
		drop()
		if out.Outcome == halyard.Stored {
			s.warnings = out.Warnings
		} else {
			s.problems = out.Refused
			s.warnings = nil
		}
	})
	if out.Outcome == halyard.Stored && frame == nil {
		frame = &halyard.Frame{Position: from.Position, Reload: true}
	}
	if frame != nil {
		if err := s.apply(context.WithoutCancel(ctx), frame); err != nil && !s.isGone() {
			return out, err
		}
	}
	if out.Focus != "" {
		s.update(func() {
			if s.gone == nil && s.page != nil && onPage(s.page, out.Focus) {
				s.focus = out.Focus
			}
		})
	}
	return out, nil
}

func onPage(p *halyard.Page, id string) bool {
	return slices.ContainsFunc(p.Blocks, func(b halyard.Block) bool { return b.ID == id }) ||
		slices.ContainsFunc(p.Markup, func(m halyard.Markup) bool { return m.ID == id })
}
