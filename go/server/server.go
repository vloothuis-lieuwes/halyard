// Package server serves Halyard pages over the HTTP binding (spec 11).
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"mime"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/frame"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/server/fit"
)

// ErrNotFound makes the page endpoint answer 404 and ends a stream with a
// gone frame.
var ErrNotFound = errors.New("halyard: page not found")

// ErrForbidden makes the page endpoint answer 403 and ends a stream with a
// gone frame.
var ErrForbidden = errors.New("halyard: page forbidden")

// ErrStatic, returned by Topics, says the page has nothing live. The stream
// endpoint answers 204 No Content and the client stops streaming the page.
var ErrStatic = errors.New("halyard: page has no live updates")

// ErrReload, returned by Page while a stream builds the page, sends a reload
// frame and ends the stream. It is logged at Debug, not as a failure. The
// page endpoint treats it as any other error.
var ErrReload = errors.New("halyard: reload")

// Topics is an optional Provider extension. A stream for path is woken only
// by Hub.Notify calls naming one of its topics, or naming none. A provider
// without it, or a path with no topics, is woken by every Notify. It may
// return ErrStatic. A stored submit notifies the topics in its
// Outcome.Topics, or every stream when that is empty.
type Topics interface {
	Topics(ctx context.Context, path string) ([]string, error)
}

// Provider builds pages for the user of the request in ctx. caps are the
// types the client renders (spec 18): a page may hold only those and the
// baseline. Authorize before mapping to types; caps never change which data
// the user sees. A stored outcome without a frame gets a page frame of the
// page after the submit; a refused outcome without a frame is sent without
// one.
type Provider interface {
	Shell(ctx context.Context) (*halyard.Shell, error)
	Page(ctx context.Context, path string, caps manifest.Caps) (*halyard.Page, error)
	Submit(ctx context.Context, s *halyard.Submit, caps manifest.Caps) (*halyard.Outcome, error)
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
	// MaxUpload caps the size of an uploaded file, for a Provider that
	// implements Uploader. Zero: 10 MiB.
	MaxUpload int64
	Logger    *slog.Logger
	// Catalog is the set of manifests the server uses, served at /catalog
	// and /manifests. Nil: the baseline only.
	Catalog *manifest.Catalog
	// Validate checks every page and frame against Catalog and the
	// request's caps (spec/manifest.md 4.4). A failure is logged and
	// answered with a generic 500. For development and tests.
	Validate bool
	// Fallbacks replace the expressions of declared fallback steps
	// (spec/manifest.md 6.6). Handler fails when a step is not declared.
	Fallbacks []fit.CodeFallback
	// CapsMode says which caps lists the server stores for tokens (spec
	// 18.2.3). Zero: CapsOpen.
	CapsMode CapsMode
	// CapsCache is the size of the LRU of caps lists in CapsOpen and
	// CapsMixed. Zero: DefaultCapsCacheOpen or DefaultCapsCacheMixed.
	CapsCache int
	// CapsProfiles are the pinned profiles: caps lists, such as those of
	// the client builds, that the server never forgets. The empty list is
	// always pinned.
	CapsProfiles [][]string
}

type requestKey struct{}

type prefetchKey struct{}

// Prefetch returns the level of the prefetch the page is being built for
// (spec 10.3), or "" when the request is not a prefetch. It is a hint from
// the client for logs, metrics, priority and not extending a session. It
// grants nothing: authorize and build the page as without it.
func Prefetch(ctx context.Context) halyard.PrefetchLevel {
	v, _ := ctx.Value(prefetchKey{}).(halyard.PrefetchLevel)
	return v
}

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
	if o.MaxUpload == 0 {
		o.MaxUpload = 10 << 20
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Catalog == nil {
		o.Catalog = manifest.BaselineCatalog()
	}
	h := &handler{p: p, o: o}
	var err error
	if h.capsStore, err = newCapsStore(o); err != nil {
		return nil, err
	}
	h.fb = &fit.Fallback{Catalog: o.Catalog, Code: o.Fallbacks, Strict: o.Validate,
		Report: func(fp fit.FallbackProblem) {
			o.Logger.Warn("halyard server: fallback", "id", fp.ID, "from", fp.From, "to", fp.To, "reason", fp.Reason)
		}}
	if err := h.fb.Check(); err != nil {
		return nil, err
	}
	if err := h.docs(); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /shell", h.shell)
	mux.HandleFunc("GET /catalog", h.serveCatalog)
	mux.HandleFunc("GET /manifests", h.serveManifests)
	mux.HandleFunc("GET /page", h.page)
	mux.HandleFunc("POST /submit", h.submit)
	mux.HandleFunc("GET /stream", h.stream)
	mux.HandleFunc("POST /caps", h.postCaps)
	if up, ok := p.(Uploader); ok {
		auth, ok := p.(UploadAuthorizer)
		if !ok {
			return nil, errors.New("halyard server: an Uploader must implement UploadAuthorizer (spec 11.1)")
		}
		mux.Handle("POST /upload", &uploadHandler{up: up, auth: auth, max: o.MaxUpload, log: o.Logger})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestKey{}, r)))
	}), nil
}

type handler struct {
	p         Provider
	o         Options
	fb        *fit.Fallback
	catalog   []byte
	manifests []byte
	capsStore *capsStore
}

func (h *handler) docs() error {
	var err error
	if h.catalog, err = h.o.Catalog.CatalogJSON(); err != nil {
		return err
	}
	h.manifests, err = h.o.Catalog.ManifestsJSON()
	return err
}

func (h *handler) serveCatalog(w http.ResponseWriter, _ *http.Request) {
	writeRaw(w, h.catalog)
}

func (h *handler) serveManifests(w http.ResponseWriter, _ *http.Request) {
	writeRaw(w, h.manifests)
}

// caps parses the caps query parameter, a list or a token (spec 18.2). On
// bad input it answers 400, and on an unknown token 409 caps-unknown,
// without echoing the value.
func (h *handler) caps(w http.ResponseWriter, r *http.Request) (manifest.Caps, bool) {
	values := r.URL.Query()["caps"]
	var raw string
	if len(values) > 0 {
		raw = values[0]
	}
	v, err := manifest.ParseCapsValue(raw)
	if err != nil || len(values) > 1 {
		writeJSON(w, http.StatusBadRequest, halyard.Problem{Code: halyard.CodeInvalid, Detail: "Malformed caps."})
		return manifest.Caps{}, false
	}
	if v.Token == "" {
		return v.List, true
	}
	c, ok := h.capsStore.lookup(v.Token)
	if !ok {
		writeJSON(w, http.StatusConflict, halyard.Problem{Code: halyard.CodeCapsUnknown, Detail: "Unknown caps token; post the caps."})
		return manifest.Caps{}, false
	}
	return c, true
}

// path reads the path query parameter. A path over halyard.MaxPath bytes
// gives 400 without echoing the value (spec 11).
func (h *handler) path(w http.ResponseWriter, r *http.Request) (string, bool) {
	path := r.URL.Query().Get("path")
	if len(path) > halyard.MaxPath {
		writeJSON(w, http.StatusBadRequest, halyard.Problem{Code: halyard.CodeInvalid, Detail: "Path too long."})
		return "", false
	}
	return path, true
}

// invalid logs problems and reports whether there are any.
func (h *handler) invalid(problems []string) bool {
	if len(problems) == 0 {
		return false
	}
	h.o.Logger.Error("halyard server: invalid page", "problems", problems)
	return true
}

func (h *handler) checkPage(p *halyard.Page, caps manifest.Caps) bool {
	return h.o.Validate && h.invalid(CheckPage(h.o.Catalog, caps, p))
}

// checkMenu checks page p at path with CheckMenu when path is the shell's
// menu, by the part before "?" (spec 10.6). It builds the shell once for
// the request. A menu that only a page names is not checked.
func (h *handler) checkMenu(ctx context.Context, path string, p *halyard.Page) bool {
	if !h.o.Validate {
		return false
	}
	s, err := h.p.Shell(ctx)
	if err != nil || s == nil {
		h.o.Logger.Warn("halyard server: no shell for the menu check", "err", err)
		return false
	}
	if s.Menu == "" || !samePage(s.Menu, path) {
		return false
	}
	return h.invalid(CheckMenu(p))
}

// samePage reports whether paths a and b have the same part before "?".
func samePage(a, b string) bool {
	pa, _, _ := strings.Cut(a, "?")
	pb, _, _ := strings.Cut(b, "?")
	return pa == pb
}

func (h *handler) checkFrame(f *halyard.Frame, caps manifest.Caps) bool {
	return h.o.Validate && h.invalid(CheckFrame(h.o.Catalog, caps, f))
}

func (h *handler) failInvalid(w http.ResponseWriter) {
	writeJSON(w, http.StatusInternalServerError, halyard.Problem{Code: halyard.CodeUnavailable, Detail: "The server failed."})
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
	caps, ok := h.caps(w, r)
	if !ok {
		return
	}
	s, err := h.p.Shell(r.Context())
	if err == nil {
		s, err = h.fb.Shell(r.Context(), caps, s)
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	s = fit.CapsFallbackShell(s, caps)
	if h.o.Validate && h.invalid(CheckShell(h.o.Catalog, caps, s)) {
		h.failInvalid(w)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

func (h *handler) page(w http.ResponseWriter, r *http.Request) {
	caps, ok := h.caps(w, r)
	if !ok {
		return
	}
	path, ok := h.path(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if l := halyard.PrefetchLevel(r.URL.Query().Get("prefetch")); l == halyard.PrefetchIntent || l == halyard.PrefetchVisible {
		ctx = context.WithValue(ctx, prefetchKey{}, l)
	}
	p, err := h.build(ctx, path, caps)
	if err != nil {
		h.fail(w, err)
		return
	}
	if h.checkPage(p, caps) || h.checkMenu(ctx, path, p) {
		h.failInvalid(w)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *handler) submit(w http.ResponseWriter, r *http.Request) {
	caps, ok := h.caps(w, r)
	if !ok {
		return
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, halyard.Problem{Code: halyard.CodeInvalid, Detail: "Submit needs application/json."})
		return
	}
	var s halyard.Submit
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, h.o.MaxBody))
	err := dec.Decode(&s)
	if err == nil {
		// Only white space may follow the value.
		var rest json.RawMessage
		if dec.Decode(&rest) != io.EOF {
			err = errors.New("data after the submit")
		}
	}
	if err != nil || s.Path == "" || s.Action == "" || len(s.Path) > halyard.MaxPath {
		writeJSON(w, http.StatusBadRequest, halyard.Problem{Code: halyard.CodeInvalid, Detail: "Malformed submit."})
		return
	}
	out, err := h.p.Submit(r.Context(), &s, caps)
	if err == nil && out != nil && out.Frame != nil && out.Frame.Page != nil {
		if e := halyard.CheckFactsBudget(out.Frame.Page.Facts); e != nil {
			err = fmt.Errorf("submit %s: page frame: %w", s.Path, e)
		}
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	// A notice belongs to stored outcomes only, cleaned and cut (spec 7.2).
	out.Notice = halyard.NoticeOf(out)
	if out.Frame, err = h.fb.Frame(r.Context(), caps, out.Frame); err != nil {
		h.fail(w, err)
		return
	}
	out.Frame = fit.FitFrame(out.Frame, caps)
	if !caps.Has(halyard.NavCap) {
		out = fit.NavFallbackOutcome(out)
	}
	out.Frame = fit.CapsFallbackFrame(out.Frame, caps)
	if out.Frame == nil && out.Outcome == halyard.Stored {
		out.Frame = h.frameAfter(r.Context(), s.Path, caps)
	}
	if out.Outcome == halyard.Stored && h.o.Hub != nil {
		h.o.Hub.Notify(out.Topics...)
	}
	if h.checkFrame(out.Frame, caps) {
		h.failInvalid(w)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// build gets a page from the provider, applies the type fallback
// (spec/manifest.md 6) and then the caps fallback: it leaves out what the
// caps do not allow, such as vocabulary action kinds (18.3), navigation
// (10.1), region types (10.2), bulk actions (6.8) and file inputs (6.5.2).
// It refuses a page whose facts are over the server budget (17) with an
// error wrapping halyard.ErrFactsBudget.
func (h *handler) build(ctx context.Context, path string, caps manifest.Caps) (*halyard.Page, error) {
	p, err := h.p.Page(ctx, path, caps)
	if err != nil {
		return p, err
	}
	if p != nil {
		if err := halyard.CheckFactsBudget(p.Facts); err != nil {
			return nil, fmt.Errorf("page %s: %w", path, err)
		}
	}
	if p, err = h.fb.Page(ctx, caps, p); err != nil {
		return p, err
	}
	p = fit.FitKinds(p, caps)
	return fit.CapsFallbackPage(p, caps), nil
}

func (h *handler) frameAfter(ctx context.Context, path string, caps manifest.Caps) *halyard.Frame {
	p, err := h.build(ctx, path, caps)
	if err != nil {
		return &halyard.Frame{Reload: true}
	}
	return &halyard.Frame{Position: p.Position, Page: p}
}

func (h *handler) stream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	caps, ok := h.caps(w, r)
	if !ok {
		return
	}
	path, ok := h.path(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	pos := r.URL.Query().Get("position")
	s := &streamer{h: h, w: w, fl: fl, ctx: ctx, path: path, caps: caps}
	last, err := h.build(ctx, path, caps)
	if errors.Is(err, ErrReload) {
		h.o.Logger.Debug("halyard stream: reload")
		s.open()
		s.send(&halyard.Frame{Position: pos, Reload: true})
		return
	}
	if err != nil {
		h.fail(w, err)
		return
	}
	if h.checkPage(last, caps) {
		h.failInvalid(w)
		return
	}
	s.last = last
	var topics []string
	if tp, ok := h.p.(Topics); ok {
		topics, err = tp.Topics(ctx, path)
		if errors.Is(err, ErrStatic) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if err != nil {
			h.fail(w, err)
			return
		}
	}
	var wake <-chan struct{}
	if h.o.Hub != nil {
		ch, cancel := h.o.Hub.Subscribe(topics...)
		defer cancel()
		wake = ch
	}
	s.open()
	if pos != last.Position && !s.send(&halyard.Frame{Position: last.Position, Page: last}) {
		return
	}
	if wake != nil && !s.wake() {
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
			if !s.wake() {
				return
			}
		}
	}
}

// streamer is one open stream.
type streamer struct {
	h    *handler
	w    http.ResponseWriter
	fl   http.Flusher
	ctx  context.Context
	path string
	caps manifest.Caps
	last *halyard.Page
}

func (s *streamer) open() {
	s.w.Header().Set("Content-Type", "text/event-stream")
	s.w.WriteHeader(http.StatusOK)
	s.fl.Flush()
}

func (s *streamer) send(f *halyard.Frame) bool {
	b, err := json.Marshal(f)
	if err != nil {
		return false
	}
	if _, err := fmt.Fprintf(s.w, "event: frame\ndata: %s\n\n", b); err != nil {
		return false
	}
	s.fl.Flush()
	return true
}

// wake builds the page again and sends what changed since the last frame.
// It runs on every wake-up and once right after subscribing, so a change
// made before the subscription is not lost. It reports whether the stream
// goes on.
func (s *streamer) wake() bool {
	next, err := s.h.build(s.ctx, s.path, s.caps)
	if p := goneProblem(err); p != nil {
		s.send(&halyard.Frame{Position: s.last.Position, Gone: p})
		return false
	}
	switch {
	case errors.Is(err, ErrReload):
		s.h.o.Logger.Debug("halyard stream: reload")
	case err != nil:
		s.h.o.Logger.Error("halyard stream", "err", err)
	}
	if err != nil || s.h.checkPage(next, s.caps) {
		s.send(&halyard.Frame{Position: s.last.Position, Reload: true})
		return false
	}
	if next.Position == s.last.Position {
		return true
	}
	diff := frame.Diff
	if s.caps.Has(halyard.EditCap) {
		diff = frame.DiffEdit
	}
	if !s.send(diff(s.last, next)) {
		return false
	}
	s.last = next
	return true
}

func writeRaw(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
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
// not check preconditions: see CheckPreconditions and RequirePreconditions,
// and compare them again in the data source's write.
//
// A submit with Subjects is a bulk submit (spec 6.8). Check refuses it
// in the order of spec 6.8: invalid when it breaks the shape rules, then
// unknown_action when the action is not a bulk action, when target is
// present on a bulk action that is not a drop or absent on a bulk drop,
// or naming the first subject the action does not apply to. Authorize
// each subject in the data source as well.
//
// A subject may be a mark (spec 3.1); authorize what the mark stands for.
// A quote submit (spec 6.4) with values outside the bounds is refused
// as invalid; the server still has to find the quote in the block's text.
func Check(p *halyard.Page, s *halyard.Submit) (*halyard.Action, *halyard.Problem) {
	r, err := action.NewResolver(p)
	if err != nil {
		return nil, &halyard.Problem{Code: halyard.CodeInvalid, Detail: "The page is invalid."}
	}
	if len(s.Subjects) > 0 {
		return checkBulk(r, p, s)
	}
	if len(s.SubjectPreconditions) > 0 {
		return nil, &halyard.Problem{Code: halyard.CodeInvalid, Detail: "Subject preconditions go with subjects."}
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
		candidates = slices.Concat(r.BlockActions(s.Subject), r.MarkupActions(s.Subject), r.MarkActions(s.Subject))
		if s.Subject == "" || s.Subject == p.Subject {
			candidates = append(candidates, r.PageActions()...)
		}
		// A form action's subject is its form, wherever it is drawn (spec
		// 6.5): only the form's actions match it.
		candidates = slices.DeleteFunc(candidates, func(a *halyard.Action) bool { return action.IsFormAction(a) })
		candidates = append(candidates, r.FormActions(s.Subject)...)
	}
	for _, a := range candidates {
		if a.ID == s.Action && a.Kind == halyard.KindSubmit {
			if bad := checkChange(r, a, s); bad != nil {
				return nil, bad
			}
			if action.IsQuote(a) {
				if path := action.QuoteProblem(s.Values); path != "" {
					return nil, &halyard.Problem{Code: halyard.CodeInvalid, Path: path, Subject: s.Subject, Detail: "The quote is not valid."}
				}
			}
			return a, nil
		}
	}
	return nil, unknown
}

// checkChange refuses a submit of a form action with a value whose name is
// not an input of the form, naming the first such name in code-point order
// (spec 6.5), and a change of an autosave action with no values (spec
// 6.5.4). A client that does not know commit sends the whole form, so
// several inputs and readonly inputs pass; the data source never writes a
// readonly input. It returns nil for any other submit.
func checkChange(r *action.Resolver, a *halyard.Action, s *halyard.Submit) *halyard.Problem {
	form := action.FormOf(a)
	if form == "" {
		return nil
	}
	if auto := r.AutosaveAction(form); auto != nil && auto.ID == a.ID && len(s.Values) == 0 {
		return &halyard.Problem{Code: halyard.CodeInvalid, Subject: s.Subject, Detail: "A change sends an input."}
	}
	inputs, _ := r.Form(form)
	for _, name := range slices.Sorted(maps.Keys(s.Values)) {
		if !slices.ContainsFunc(inputs, func(fi action.FormInput) bool { return fi.In.Name == name }) {
			path := "/values/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(name)
			return &halyard.Problem{Code: halyard.CodeInvalid, Path: path, Subject: s.Subject, Detail: "This form has no such input."}
		}
	}
	return nil
}

func checkBulk(r *action.Resolver, p *halyard.Page, s *halyard.Submit) (*halyard.Action, *halyard.Problem) {
	if bad := bulkShape(s); bad != "" {
		return nil, &halyard.Problem{Code: halyard.CodeInvalid, Detail: bad}
	}
	unknown := func(id string) *halyard.Problem {
		return &halyard.Problem{Code: halyard.CodeUnknownAction, Subject: id, Detail: "This action is not available."}
	}
	var act *halyard.Action
	for i := range p.Actions {
		if p.Actions[i].ID == s.Action && action.IsBulk(&p.Actions[i]) {
			act = &p.Actions[i]
		}
	}
	if act == nil || action.IsBulkDrop(act) != (s.Target != "") {
		return nil, unknown(s.Subjects[0])
	}
	for _, id := range s.Subjects {
		if len(r.ApplicableSubjects(act, []string{id}, s.Target)) == 0 {
			return nil, unknown(id)
		}
	}
	return act, nil
}

// bulkShape returns why the subjects of s break the rules of spec 6.8, or
// "" when they do not.
func bulkShape(s *halyard.Submit) string {
	switch {
	case len(s.Subjects) > halyard.MaxSubjects:
		return "Too many subjects."
	case s.Subject != "" || s.Field != "" || len(s.Preconditions) > 0:
		return "Subjects go without subject, field and preconditions."
	}
	seen := make(map[string]bool, len(s.Subjects))
	for _, id := range s.Subjects {
		if id == "" || seen[id] {
			return "Subjects must be distinct block ids."
		}
		seen[id] = true
	}
	for id := range s.SubjectPreconditions {
		if !seen[id] {
			return "Subject preconditions name a subject that is not sent."
		}
	}
	return ""
}
