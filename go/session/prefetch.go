package session

import (
	"context"
	"errors"
	"sync"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
)

// Limits of a [Prefetcher] (spec 10.3).
const (
	// HoldFor is how long a page may be held, from when it was asked for.
	HoldFor = 30 * time.Second
	// maxInFlight and maxHeld bound the requests and the memory.
	maxInFlight = 2
	maxHeld     = 8
	// pause is the wait after a 429 or 503 without Retry-After, and maxPause
	// the longest wait taken from it.
	pause    = 30 * time.Second
	maxPause = 5 * time.Minute
)

// PrefetchClient fetches pages early. [*client.Client] has it.
type PrefetchClient interface {
	Prefetch(ctx context.Context, path string) (*halyard.Page, error)
}

type prefetched struct {
	sent   time.Time
	page   *halyard.Page // nil while in flight
	cancel context.CancelFunc
}

// Prefetcher fetches pages before the user chooses them and holds them in
// memory (spec 10.3). Which paths may be prefetched is the caller's check:
// see [halyard.Resolver.PrefetchPaths]. It drops everything when its queue
// is invalidated and on a 401. Make one per client and queue. Its methods
// are safe for concurrent use.
type Prefetcher struct {
	c     PrefetchClient
	now   func() time.Time
	unsub []func()

	mu      sync.Mutex
	pages   map[string]*prefetched
	blocked time.Time
	closed  bool
}

// NewPrefetcher returns a prefetcher for the client of q.
func NewPrefetcher(q *Queue, c PrefetchClient) *Prefetcher {
	p := &Prefetcher{c: c, now: time.Now, pages: map[string]*prefetched{}}
	p.unsub = append(p.unsub, q.OnInvalidate(p.Drop))
	if u, ok := c.(interface{ OnUnauthorized(func()) func() }); ok {
		p.unsub = append(p.unsub, u.OnUnauthorized(p.Drop))
	}
	return p
}

// Prefetch asks for path in the background. It does nothing for a path a
// client may not follow, one already held or asked for, while too many
// requests are in flight, or after the server asked to back off.
func (p *Prefetcher) Prefetch(path string) {
	if !halyard.ValidPath(path) {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	inFlight := 0
	for k, e := range p.pages {
		switch {
		case now.Sub(e.sent) >= HoldFor:
			e.cancel()
			delete(p.pages, k)
		case e.page == nil:
			inFlight++
		}
	}
	if p.closed || p.pages[path] != nil || inFlight >= maxInFlight || len(p.pages) >= maxHeld || now.Before(p.blocked) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), HoldFor)
	e := &prefetched{sent: now, cancel: cancel}
	p.pages[path] = e
	go p.fetch(ctx, path, e)
}

func (p *Prefetcher) fetch(ctx context.Context, path string, e *prefetched) {
	defer e.cancel()
	page, err := p.c.Prefetch(ctx, path)
	if err == nil {
		err = halyard.Validate(page)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if pe, ok := errors.AsType[*client.ProblemError](err); ok && (pe.Status == 429 || pe.Status == 503) {
		wait := pe.RetryAfter
		if wait <= 0 {
			wait = pause
		}
		p.blocked = p.now().Add(min(wait, maxPause))
	}
	// A request that was cancelled or dropped is no longer in the map: its
	// late answer is discarded.
	if p.pages[path] != e {
		return
	}
	if err != nil {
		delete(p.pages, path)
		return
	}
	e.page = page
}

// Cancel cancels the request for path while it is in flight, for example
// when the user moved away. A page already held stays.
func (p *Prefetcher) Cancel(path string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e := p.pages[path]; e != nil && e.page == nil {
		e.cancel()
		delete(p.pages, path)
	}
}

// Take returns the held page of path, or nil, and forgets it. A request
// still in flight is cancelled: the caller fetches the page now. Give the
// page to [Session.Hold].
func (p *Prefetcher) Take(path string) *halyard.Page {
	p.mu.Lock()
	defer p.mu.Unlock()
	e := p.pages[path]
	if e == nil {
		return nil
	}
	delete(p.pages, path)
	if e.page == nil {
		e.cancel()
		return nil
	}
	if p.now().Sub(e.sent) >= HoldFor {
		return nil
	}
	return e.page
}

// Drop forgets every held page and cancels the requests in flight. Call it
// on a user refresh and when the credentials change.
func (p *Prefetcher) Drop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, e := range p.pages {
		e.cancel()
	}
	clear(p.pages)
}

// Close drops everything and stops listening.
func (p *Prefetcher) Close() {
	for _, f := range p.unsub {
		f()
	}
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	p.Drop()
}
