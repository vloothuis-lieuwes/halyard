// Package server serves Halyard pages over the HTTP binding (spec 11).
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	halyard "github.com/sourcehaven-bv/halyard/go"
)

// ErrNotFound makes the page endpoint answer 404 and ends a stream with a
// gone frame.
var ErrNotFound = errors.New("halyard: page not found")

// ErrForbidden makes the page endpoint answer 403 and ends a stream with a
// gone frame.
var ErrForbidden = errors.New("halyard: page forbidden")

// Topics is an optional Provider extension. A stream for path is woken only
// by Hub.Notify calls naming one of its topics, or naming none. A provider
// without it, or a path with no topics, is woken by every Notify.
type Topics interface {
	Topics(ctx context.Context, path string) ([]string, error)
}

// Provider builds pages for the user of the request in ctx.
type Provider interface {
	Shell(ctx context.Context) (*halyard.Shell, error)
	Page(ctx context.Context, path string) (*halyard.Page, error)
	Submit(ctx context.Context, s *halyard.Submit) (*halyard.Outcome, error)
}

// Options configures Handler.
type Options struct {
	// Hub wakes streams. Nil: streams send the first frame and then only
	// heartbeats.
	Hub *Hub
	// Heartbeat is the interval of SSE comments. Zero: 15 seconds.
	Heartbeat time.Duration
	// MaxBody caps the submit body. Zero: 1 MiB.
	MaxBody int64
	Logger  *slog.Logger
}

type requestKey struct{}

// Authorization returns the Authorization header of the request being
// served, so a provider can forward the user's token.
func Authorization(ctx context.Context) string {
	r, _ := ctx.Value(requestKey{}).(*http.Request)
	if r == nil {
		return ""
	}
	return r.Header.Get("Authorization")
}

// Handler returns the HTTP binding. Mount it under the base URL with
// http.StripPrefix.
func Handler(p Provider, o Options) (http.Handler, error) {
	if p == nil {
		return nil, errors.New("halyard server: nil provider")
	}
	if o.Heartbeat == 0 {
		o.Heartbeat = 15 * time.Second
	}
	if o.MaxBody == 0 {
		o.MaxBody = 1 << 20
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	h := &handler{p: p, o: o}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /shell", h.shell)
	mux.HandleFunc("GET /page", h.page)
	mux.HandleFunc("POST /submit", h.submit)
	mux.HandleFunc("GET /stream", h.stream)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestKey{}, r)))
	}), nil
}

type handler struct {
	p Provider
	o Options
}

func (h *handler) fail(w http.ResponseWriter, err error) {
	if p := goneProblem(err); p != nil {
		status := http.StatusNotFound
		if p.Code == halyard.CodeForbidden {
			status = http.StatusForbidden
		}
		writeJSON(w, status, p)
		return
	}
	h.o.Logger.Error("halyard server", "err", err)
	writeJSON(w, http.StatusInternalServerError, halyard.Problem{Code: halyard.CodeUnavailable, Detail: "The server failed."})
}

func (h *handler) shell(w http.ResponseWriter, r *http.Request) {
	s, err := h.p.Shell(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

func (h *handler) page(w http.ResponseWriter, r *http.Request) {
	p, err := h.p.Page(r.Context(), r.URL.Query().Get("path"))
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *handler) submit(w http.ResponseWriter, r *http.Request) {
	var s halyard.Submit
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, h.o.MaxBody))
	if err := dec.Decode(&s); err != nil || s.Path == "" || s.Action == "" {
		writeJSON(w, http.StatusBadRequest, halyard.Problem{Code: halyard.CodeInvalid, Detail: "Malformed submit."})
		return
	}
	out, err := h.p.Submit(r.Context(), &s)
	if err != nil {
		h.fail(w, err)
		return
	}
	if out.Frame == nil {
		if p, err := h.p.Page(r.Context(), s.Path); err == nil {
			out.Frame = &halyard.Frame{Position: p.Position, Page: p}
		} else {
			out.Frame = &halyard.Frame{Reload: true}
		}
	}
	if out.Outcome == halyard.Stored && h.o.Hub != nil {
		h.o.Hub.Notify()
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *handler) stream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	ctx := r.Context()
	path, pos := r.URL.Query().Get("path"), r.URL.Query().Get("position")
	last, err := h.p.Page(ctx, path)
	if err != nil {
		h.fail(w, err)
		return
	}
	var wake <-chan struct{}
	if h.o.Hub != nil {
		var topics []string
		if tp, ok := h.p.(Topics); ok {
			if topics, err = tp.Topics(ctx, path); err != nil {
				h.fail(w, err)
				return
			}
		}
		ch, cancel := h.o.Hub.Subscribe(topics...)
		defer cancel()
		wake = ch
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	send := func(f *halyard.Frame) bool {
		b, err := json.Marshal(f)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "event: frame\ndata: %s\n\n", b); err != nil {
			return false
		}
		fl.Flush()
		return true
	}
	if pos != last.Position && !send(&halyard.Frame{Position: last.Position, Page: last}) {
		return
	}
	tick := time.NewTicker(h.o.Heartbeat)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if _, err := fmt.Fprint(w, ": hb\n\n"); err != nil {
				return
			}
			fl.Flush()
		case <-wake:
			next, err := h.p.Page(ctx, path)
			if p := goneProblem(err); p != nil {
				send(&halyard.Frame{Position: last.Position, Gone: p})
				return
			}
			if err != nil {
				h.o.Logger.Error("halyard stream", "err", err)
				send(&halyard.Frame{Position: last.Position, Reload: true})
				return
			}
			if next.Position == last.Position {
				continue
			}
			if !send(halyard.Diff(last, next)) {
				return
			}
			last = next
		}
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// Hub wakes streams when something changed. Wake-ups coalesce: a stream
// that is busy gets one pending wake-up, not a queue.
type Hub struct {
	mu   sync.Mutex
	subs map[chan struct{}][]string
}

// Subscribe returns a wake-up channel for topics and its cancel function.
// With no topics the channel is woken by every Notify.
func (h *Hub) Subscribe(topics ...string) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	h.mu.Lock()
	if h.subs == nil {
		h.subs = map[chan struct{}][]string{}
	}
	h.subs[ch] = topics
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs, ch)
		h.mu.Unlock()
	}
}

// Notify wakes the subscribers of any of topics. With no topics it wakes
// every subscriber.
func (h *Hub) Notify(topics ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch, subTopics := range h.subs {
		if len(topics) > 0 && len(subTopics) > 0 && !overlaps(topics, subTopics) {
			continue
		}
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func overlaps(a, b []string) bool {
	for _, x := range a {
		if slices.Contains(b, x) {
			return true
		}
	}
	return false
}

func goneProblem(err error) *halyard.Problem {
	switch {
	case errors.Is(err, ErrNotFound):
		return &halyard.Problem{Code: halyard.CodeNotFound, Detail: "No such page."}
	case errors.Is(err, ErrForbidden):
		return &halyard.Problem{Code: halyard.CodeForbidden, Detail: "You do not have access to this page."}
	}
	return nil
}

// Check re-resolves a submit against the page as the server now builds it
// (spec 7.1, rules 1 and 2). It returns the action, or a refusal. It does
// not check preconditions; those belong to the data source.
func Check(p *halyard.Page, s *halyard.Submit) (*halyard.Action, *halyard.Problem) {
	r, err := halyard.NewResolver(p)
	if err != nil {
		return nil, &halyard.Problem{Code: halyard.CodeInvalid, Detail: "The page is invalid."}
	}
	unknown := &halyard.Problem{Code: halyard.CodeUnknownAction, Subject: s.Subject, Detail: "This action is not available."}
	var candidates []*halyard.Action
	switch {
	case s.Target != "":
		if slices.Contains(r.DropTargets(s.Action, s.Subject), s.Target) {
			for i := range p.Actions {
				if p.Actions[i].ID == s.Action {
					candidates = []*halyard.Action{&p.Actions[i]}
				}
			}
		}
	case s.Field != "":
		candidates = r.FieldActions(s.Subject, s.Field)
	default:
		candidates = append(r.BlockActions(s.Subject), r.MarkupActions(s.Subject)...)
		if s.Subject == "" || s.Subject == p.Subject {
			candidates = append(candidates, r.PageActions()...)
		}
	}
	for _, a := range candidates {
		if a.ID == s.Action && a.Submit {
			return a, nil
		}
	}
	return nil, unknown
}
