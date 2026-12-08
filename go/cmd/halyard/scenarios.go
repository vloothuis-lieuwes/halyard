package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/outline"
	"github.com/vloothuis-lieuwes/halyard/go/domain/frame"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

// The scenarios are copies of spec/scenarios; TestScenarioCopies keeps them
// equal. spec/proposals/client-scenarios.md describes the format.
//
//go:embed scenarios/*.json
var scenarioFS embed.FS

const (
	maxRuns     = 64
	maxPending  = 16
	maxBody     = 1 << 20
	maxLog      = 2_000
	maxPath     = 2048
	maxLogged   = 256
	runLifetime = 10 * time.Minute
)

type scenario struct {
	Name     string                   `json:"name"`
	Title    string                   `json:"title"`
	Covers   []string                 `json:"covers"`
	Caps     []string                 `json:"caps,omitempty"`
	Shell    *halyard.Shell           `json:"shell"`
	Pages    map[string]*halyard.Page `json:"pages"`
	Steps    []step                   `json:"steps"`
	Variants []variant                `json:"variants,omitempty"`
	Expect   expect                   `json:"expect"`
}

type variant struct {
	Name  string          `json:"name"`
	Steps map[string]step `json:"steps,omitempty"`
}

type expect struct {
	Requests []string              `json:"requests,omitempty"`
	Count    map[string]countBound `json:"count,omitempty"`
}

type countBound struct {
	Min      *int `json:"min,omitempty"`
	Max      *int `json:"max,omitempty"`
	WarnOver *int `json:"warn_over,omitempty"`
}

type step struct {
	On         string          `json:"on,omitempty"`
	To         string          `json:"to,omitempty"`
	Answer     *reply          `json:"answer,omitempty"`
	Checkpoint string          `json:"checkpoint,omitempty"`
	Do         *doAction       `json:"do,omitempty"`
	Display    []string        `json:"display,omitempty"`
	Announced  []string        `json:"announced,omitempty"`
	Gone       json.RawMessage `json:"gone,omitempty"`
	Warn       bool            `json:"warn,omitempty"`
	Never      []string        `json:"never,omitempty"`
	Note       string          `json:"note,omitempty"`
}

// doAction asks the client to perform an action of the page it shows.
type doAction struct {
	Action  string         `json:"action"`
	Subject string         `json:"subject,omitempty"`
	Target  string         `json:"target,omitempty"`
	Field   string         `json:"field,omitempty"`
	Values  map[string]any `json:"values,omitempty"`
}

type reply struct {
	Page     string           `json:"page,omitempty"`
	Status   int              `json:"status,omitempty"`
	Problem  *halyard.Problem `json:"problem,omitempty"`
	Frames   []frameEntry     `json:"frames,omitempty"`
	Then     string           `json:"then,omitempty"`
	Outcome  *halyard.Outcome `json:"outcome,omitempty"`
	Hold     bool             `json:"hold,omitempty"`
	page     *halyard.Page    // resolved Page
	frames   []*halyard.Frame // resolved Frames
	fallback bool             // a default answer, not from the script
}

type frameEntry struct {
	Page   string         `json:"page,omitempty"`
	Frame  *halyard.Frame `json:"frame,omitempty"`
	From   string         `json:"from,omitempty"`
	Gives  string         `json:"gives,omitempty"`
	Reload bool           `json:"reload,omitempty"`
}

// matcher is a request matcher: "<kind> <path-or-action>" with optional
// "position=<p>" and "caps=<c>".
type matcher struct {
	kind, target    string
	position, caps  string
	hasPos, hasCaps bool
}

var matcherRe = regexp.MustCompile(`^(page|stream|submit) [^ ]+( (position|caps)=[^ ]*)*$`)

func parseMatcher(s string) (matcher, error) {
	if !matcherRe.MatchString(s) {
		return matcher{}, fmt.Errorf("bad request matcher %q", s)
	}
	parts := strings.Split(s, " ")
	m := matcher{kind: parts[0], target: parts[1]}
	for _, p := range parts[2:] {
		k, v, _ := strings.Cut(p, "=")
		switch k {
		case "position":
			m.position, m.hasPos = v, true
		case "caps":
			m.caps, m.hasCaps = v, true
		}
	}
	return m, nil
}

func mustMatcher(s string) matcher {
	m, err := parseMatcher(s)
	if err != nil {
		panic(err)
	}
	return m
}

func (m matcher) match(r *reqInfo) bool {
	return m.kind == r.Kind && m.target == r.Target &&
		(!m.hasPos || m.position == r.Position) && (!m.hasCaps || m.caps == r.Caps)
}

// loadScenarios reads every *.json file in fsys and checks it.
func loadScenarios(fsys fs.FS) (map[string]*scenario, []string, error) {
	names, err := fs.Glob(fsys, "*.json")
	if err != nil {
		return nil, nil, err
	}
	out := map[string]*scenario{}
	var order []string
	for _, n := range names {
		b, err := fs.ReadFile(fsys, n)
		if err != nil {
			return nil, nil, err
		}
		sc, err := parseScenario(b)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", n, err)
		}
		if sc.Name+".json" != n {
			return nil, nil, fmt.Errorf("%s: name %q does not match the file name", n, sc.Name)
		}
		out[sc.Name] = sc
		order = append(order, sc.Name)
	}
	if len(order) == 0 {
		return nil, nil, errors.New("no scenarios")
	}
	return out, order, nil
}

func parseScenario(b []byte) (*scenario, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var sc scenario
	if err := dec.Decode(&sc); err != nil {
		return nil, err
	}
	if err := sc.check(); err != nil {
		return nil, err
	}
	return &sc, nil
}

var nameRe = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

func (sc *scenario) check() error {
	if !nameRe.MatchString(sc.Name) || sc.Title == "" || len(sc.Covers) == 0 || sc.Shell == nil {
		return errors.New("name, title, covers and shell are required")
	}
	if len(sc.Pages) == 0 || len(sc.Steps) == 0 {
		return errors.New("pages and steps are required")
	}
	for k, p := range sc.Pages {
		if err := page.Validate(p); err != nil {
			return fmt.Errorf("page %s: %w", k, err)
		}
	}
	for i := range sc.Steps {
		if err := sc.checkStep(i, &sc.Steps[i]); err != nil {
			return fmt.Errorf("step %d: %w", i, err)
		}
	}
	seen := map[string]bool{}
	for _, v := range sc.Variants {
		if v.Name == "" || seen[v.Name] {
			return fmt.Errorf("variant %q: empty or repeated name", v.Name)
		}
		seen[v.Name] = true
		for k, st := range v.Steps {
			i, err := strconv.Atoi(k)
			if err != nil || i < 0 || i >= len(sc.Steps) {
				return fmt.Errorf("variant %s: step %q is not a step index", v.Name, k)
			}
			if err := sc.checkStep(i, &st); err != nil {
				return fmt.Errorf("variant %s step %d: %w", v.Name, i, err)
			}
			v.Steps[k] = st
		}
	}
	for _, r := range sc.Expect.Requests {
		if _, err := parseMatcher(r); err != nil {
			return err
		}
	}
	for r := range sc.Expect.Count {
		if _, err := parseMatcher(r); err != nil {
			return err
		}
	}
	return nil
}

func (sc *scenario) page(key string) (*halyard.Page, error) {
	p, ok := sc.Pages[key]
	if !ok {
		return nil, fmt.Errorf("unknown page key %q", key)
	}
	return p, nil
}

func (sc *scenario) checkStep(i int, st *step) error {
	kinds := 0
	for _, s := range []string{st.On, st.To, st.Checkpoint} {
		if s != "" {
			kinds++
		}
	}
	if st.Do != nil {
		kinds++
		if st.Do.Action == "" || st.Answer != nil {
			return errors.New("do needs an action and has no answer")
		}
	}
	if kinds != 1 {
		return errors.New("a step has exactly one of on, to, do and checkpoint")
	}
	if st.Announced != nil && st.Checkpoint == "" {
		return errors.New("announced belongs to a checkpoint")
	}
	if st.Do == nil && (st.Checkpoint == "") != (st.Answer != nil) {
		return errors.New("on and to need an answer; a checkpoint has none")
	}
	for _, m := range append([]string{st.On, st.To}, st.Never...) {
		if m == "" {
			continue
		}
		if _, err := parseMatcher(m); err != nil {
			return err
		}
	}
	for _, k := range st.Display {
		if _, err := sc.page(k); err != nil {
			return err
		}
	}
	if st.Gone != nil {
		var g *string
		if err := json.Unmarshal(st.Gone, &g); err != nil {
			return fmt.Errorf("gone: %w", err)
		}
	}
	if st.Answer != nil {
		return sc.resolve(st.Answer)
	}
	return nil
}

// resolve fills a.page and a.frames from page keys and checks the frames
// against the pages they name.
func (sc *scenario) resolve(a *reply) error {
	set := 0
	for _, b := range []bool{a.Page != "", a.Status != 0, a.Frames != nil, a.Outcome != nil, a.Hold} {
		if b {
			set++
		}
	}
	if set != 1 {
		return errors.New("an answer has exactly one of page, status, frames, outcome and hold")
	}
	if a.Then != "" && (a.Frames == nil || (a.Then != "hold" && a.Then != "close")) {
		return errors.New(`then is "hold" or "close", with frames`)
	}
	if a.Problem != nil && a.Status < 400 {
		return errors.New("problem needs a 4xx or 5xx status")
	}
	if a.Page != "" {
		p, err := sc.page(a.Page)
		if err != nil {
			return err
		}
		a.page = p
	}
	for j, e := range a.Frames {
		f, err := sc.frame(e)
		if err != nil {
			return fmt.Errorf("frame %d: %w", j, err)
		}
		a.frames = append(a.frames, f)
	}
	return nil
}

func (sc *scenario) frame(e frameEntry) (*halyard.Frame, error) {
	if (e.Page == "") == (e.Frame == nil) {
		return nil, errors.New("a frame entry has exactly one of page and frame")
	}
	if e.Page != "" {
		p, err := sc.page(e.Page)
		if err != nil {
			return nil, err
		}
		return &halyard.Frame{Position: p.Position, Page: p}, nil
	}
	if e.From == "" {
		if e.Gives != "" || e.Reload {
			return nil, errors.New("gives and reload need from")
		}
		return e.Frame, nil
	}
	from, err := sc.page(e.From)
	if err != nil {
		return nil, err
	}
	got, err := frame.ApplyFrame(from, e.Frame)
	switch {
	case e.Reload:
		if !errors.Is(err, frame.ErrReload) {
			return nil, fmt.Errorf("applied to %s it must reload, got %v", e.From, err)
		}
	case e.Gives != "":
		want, perr := sc.page(e.Gives)
		if perr != nil {
			return nil, perr
		}
		if err != nil {
			return nil, fmt.Errorf("applied to %s: %w", e.From, err)
		}
		if !scenarioJSONEqual(got, want) {
			return nil, fmt.Errorf("applied to %s it does not give %s", e.From, e.Gives)
		}
	default:
		return nil, errors.New("from needs gives or reload")
	}
	return e.Frame, nil
}

func scenarioJSONEqual(a, b any) bool {
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}

// steps returns the scenario's steps with the variant's overrides.
func (sc *scenario) steps(v string) ([]step, string, error) {
	out := slices.Clone(sc.Steps)
	if len(sc.Variants) == 0 {
		if v != "" {
			return nil, "", fmt.Errorf("scenario %s has no variants", sc.Name)
		}
		return out, "", nil
	}
	if v == "" {
		v = sc.Variants[0].Name
	}
	for _, vr := range sc.Variants {
		if vr.Name != v {
			continue
		}
		for k, st := range vr.Steps {
			i, _ := strconv.Atoi(k)
			out[i] = st
		}
		return out, v, nil
	}
	return nil, "", fmt.Errorf("scenario %s has no variant %q", sc.Name, v)
}

// reqInfo is one request a client made in a run.
type reqInfo struct {
	At          int64  `json:"at_ms"`
	Kind        string `json:"kind"`
	Target      string `json:"target,omitempty"`
	Position    string `json:"position,omitempty"`
	Caps        string `json:"caps,omitempty"`
	ContentType string `json:"content_type,omitempty"`
}

func (r reqInfo) String() string {
	s := r.Kind
	if r.Target != "" {
		s += " " + r.Target
	}
	if r.Position != "" {
		s += " position=" + r.Position
	}
	return s
}

type check struct {
	Step     *int   `json:"step,omitempty"`
	Name     string `json:"name"`
	Verdict  string `json:"verdict"`
	Expected any    `json:"expected,omitempty"`
	Got      any    `json:"got,omitempty"`
	Note     string `json:"note,omitempty"`
}

type observation struct {
	Checkpoint string           `json:"checkpoint"`
	Skip       bool             `json:"skip,omitempty"`
	Position   string           `json:"position,omitempty"`
	Outline    *string          `json:"outline,omitempty"`
	Gone       *halyard.Problem `json:"gone,omitempty"`
	Announced  []string         `json:"announced,omitempty"`
}

type pending struct {
	info  reqInfo
	ans   chan *reply
	left  chan struct{}
	held  bool
	index int // in the run's log
}

type neverRule struct {
	text  string
	m     matcher
	step  int
	since int
}

type playRun struct {
	srv     *scenarioServer
	sc      *scenario
	steps   []step
	name    string
	variant string
	backoff time.Duration
	quiet   time.Duration
	start   time.Time

	mu      sync.Mutex
	wake    chan struct{}
	log     []reqInfo
	dropped int
	queued  []*pending
	held    []*pending
	latest  map[string]*halyard.Page
	checks  []check
	nevers  []neverRule
	open    map[string]any
	obs     map[string]*observation
	stepAt  int
	active  time.Time
	done    bool
	ended   time.Time
}

type scenarioServer struct {
	scen        map[string]*scenario
	order       []string
	minQuiet    time.Duration
	stepTimeout time.Duration
	holdTimeout time.Duration
	maxRunTime  time.Duration
	loopback    bool
	catalog     []byte
	manifests   []byte

	mu   sync.Mutex
	runs map[string]*playRun
}

func newScenarioServer(fsys fs.FS) (*scenarioServer, error) {
	scen, order, err := loadScenarios(fsys)
	if err != nil {
		return nil, err
	}
	cat := manifest.BaselineCatalog()
	c, err := cat.CatalogJSON()
	if err != nil {
		return nil, err
	}
	m, err := cat.ManifestsJSON()
	if err != nil {
		return nil, err
	}
	return &scenarioServer{
		scen: scen, order: order, catalog: c, manifests: m,
		minQuiet: 3 * time.Second, stepTimeout: 10 * time.Second, holdTimeout: time.Minute, maxRunTime: 10 * time.Minute,
		loopback: true, runs: map[string]*playRun{},
	}, nil
}

func (s *scenarioServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if s.loopback && !loopbackHost(r.Host) {
		problem(w, http.StatusForbidden, "forbidden", "Host must be 127.0.0.1, localhost or [::1].")
		return
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		problem(w, http.StatusForbidden, "forbidden", "Cross-site requests are refused.")
		return
	}
	q := r.URL.Query()
	if len(q.Get("path")) > maxPath || len(q.Get("caps")) > maxPath || len(q.Get("position")) > maxPath {
		problem(w, http.StatusBadRequest, "invalid", "A query value is longer than 2048 bytes.")
		return
	}
	if r.URL.Path == "/" {
		s.serveIndex(w)
		return
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/s/")
	parts := strings.Split(rest, "/")
	if !ok || len(parts) != 3 {
		problem(w, http.StatusNotFound, "not_found", "Use /s/<scenario>/<run>/<endpoint>.")
		return
	}
	sc := s.scen[parts[0]]
	if sc == nil || !runNameRe.MatchString(parts[1]) {
		problem(w, http.StatusNotFound, "not_found", "Unknown scenario or bad run name.")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		problem(w, http.StatusMethodNotAllowed, "invalid", "Use GET or POST.")
		return
	}
	var rn *playRun
	if parts[2] == "report" || parts[2] == "observe" {
		rn = s.existing(sc, parts[1])
		if rn == nil {
			problem(w, http.StatusNotFound, "not_found", "No such run. A request of the HTTP binding starts it.")
			return
		}
	} else {
		var status int
		var msg string
		if rn, status, msg = s.runFor(sc, parts[1], q); rn == nil {
			problem(w, status, "invalid", msg)
			return
		}
	}
	switch parts[2] {
	case "shell":
		rn.record(reqInfo{Kind: "shell"}, false)
		writeJSONBody(w, http.StatusOK, sc.Shell)
	case "catalog":
		rn.record(reqInfo{Kind: "catalog"}, false)
		writeRawJSON(w, s.catalog)
	case "manifests":
		rn.record(reqInfo{Kind: "manifests"}, false)
		writeRawJSON(w, s.manifests)
	case "page":
		rn.serve(w, r, reqInfo{Kind: "page", Target: q.Get("path"), Caps: q.Get("caps")})
	case "stream":
		rn.serve(w, r, reqInfo{Kind: "stream", Target: q.Get("path"), Position: q.Get("position"), Caps: q.Get("caps")})
	case "submit":
		rn.serveSubmit(w, r)
	case "report":
		writeJSONBody(w, http.StatusOK, rn.report())
	case "observe":
		rn.serveObserve(w, r)
	default:
		problem(w, http.StatusNotFound, "not_found", "Unknown endpoint.")
	}
}

var runNameRe = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)

func loopbackHost(host string) bool {
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		h = strings.Trim(host, "[]")
	}
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func (s *scenarioServer) serveIndex(w http.ResponseWriter) {
	type entry struct {
		Name     string   `json:"name"`
		Title    string   `json:"title"`
		Covers   []string `json:"covers"`
		Variants []string `json:"variants,omitempty"`
		Home     string   `json:"home,omitempty"`
		Caps     []string `json:"caps,omitempty"`
	}
	out := []entry{}
	for _, n := range s.order {
		sc := s.scen[n]
		e := entry{Name: n, Title: sc.Title, Covers: sc.Covers, Home: sc.Shell.Home, Caps: sc.Caps}
		for _, v := range sc.Variants {
			e.Variants = append(e.Variants, v.Name)
		}
		out = append(out, e)
	}
	writeJSONBody(w, http.StatusOK, map[string]any{"scenarios": out})
}

// runFor returns the run, starting it on the first request.
func (s *scenarioServer) existing(sc *scenario, name string) *playRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runs[sc.Name+"/"+name]
}

func (s *scenarioServer) runFor(sc *scenario, name string, q map[string][]string) (*playRun, int, string) {
	key := sc.Name + "/" + name
	s.mu.Lock()
	defer s.mu.Unlock()
	if rn := s.runs[key]; rn != nil {
		return rn, 0, ""
	}
	first := func(k string) string {
		if v := q[k]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	steps, v, err := sc.steps(first("variant"))
	if err != nil {
		return nil, http.StatusBadRequest, "Unknown variant."
	}
	backoff := 3 * time.Second
	if b := first("backoff"); b != "" {
		ms, err := strconv.Atoi(b)
		if err != nil || ms < 0 || ms > 600_000 {
			return nil, http.StatusBadRequest, "backoff is a number of milliseconds up to 600000."
		}
		backoff = time.Duration(ms) * time.Millisecond
	}
	s.evict()
	if len(s.runs) >= maxRuns {
		return nil, http.StatusServiceUnavailable, "Too many runs."
	}
	now := time.Now()
	rn := &playRun{
		srv: s, sc: sc, steps: steps, name: name, variant: v, backoff: backoff,
		quiet: max(2*backoff, s.minQuiet), start: now, active: now,
		wake: make(chan struct{}, 1), latest: map[string]*halyard.Page{}, obs: map[string]*observation{},
	}
	s.runs[key] = rn
	go rn.play()
	return rn, 0, ""
}

// evict drops runs that ended over runLifetime ago and, when full, the run
// that ended first. Callers hold s.mu.
func (s *scenarioServer) evict() {
	var oldest string
	var oldestAt time.Time
	for k, rn := range s.runs {
		rn.mu.Lock()
		done, ended := rn.done, rn.ended
		rn.mu.Unlock()
		if !done {
			continue
		}
		if time.Since(ended) > runLifetime {
			delete(s.runs, k)
			continue
		}
		if oldest == "" || ended.Before(oldestAt) {
			oldest, oldestAt = k, ended
		}
	}
	if len(s.runs) >= maxRuns && oldest != "" {
		delete(s.runs, oldest)
	}
}

func (rn *playRun) signal() {
	select {
	case rn.wake <- struct{}{}:
	default:
	}
}

// record logs a request. Requests of the binding that change what the
// client sees count as activity for the quiet period.
func (rn *playRun) record(info reqInfo, active bool) int {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	return rn.recordLocked(info, active)
}

func (rn *playRun) recordLocked(info reqInfo, active bool) int {
	info.At = time.Since(rn.start).Milliseconds()
	info.Target, info.Position = truncate(info.Target), truncate(info.Position)
	info.Caps, info.ContentType = truncate(info.Caps), truncate(info.ContentType)
	if len(rn.log) >= maxLog {
		rn.dropped++
		return len(rn.log)
	}
	rn.log = append(rn.log, info)
	if active {
		rn.active = time.Now()
	}
	return len(rn.log) - 1
}

// truncate shortens a value for the log, which only reports.
func truncate(v string) string {
	if len(v) <= maxLogged {
		return v
	}
	return v[:maxLogged] + "..."
}

// overTime reports whether the run has reached the server's run time
// limit, so a client that never goes quiet cannot keep it open.
func (rn *playRun) overTime() bool {
	return time.Since(rn.start) >= rn.srv.maxRunTime
}

func (rn *playRun) serveSubmit(w http.ResponseWriter, r *http.Request) {
	info := reqInfo{Kind: "submit", Caps: r.URL.Query().Get("caps"), ContentType: r.Header.Get("Content-Type")}
	var s halyard.Submit
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err == nil && len(body) <= maxBody {
		err = json.Unmarshal(body, &s)
	} else if err == nil {
		err = errors.New("too large")
	}
	if err != nil {
		rn.record(info, true)
		problem(w, http.StatusBadRequest, "invalid", "The submit does not decode.")
		return
	}
	if len(s.Action) > maxPath || len(s.Position) > maxPath || len(s.Path) > maxPath {
		rn.record(info, true)
		problem(w, http.StatusBadRequest, "invalid", "A submit value is longer than 2048 bytes.")
		return
	}
	info.Target = s.Action
	info.Position = s.Position
	rn.serve(w, r, info)
}

// serve answers a page, stream or submit request: from the script when a
// step now or later waits for it, else with a default answer.
func (rn *playRun) serve(w http.ResponseWriter, r *http.Request, info reqInfo) {
	p := &pending{info: info, ans: make(chan *reply, 8), left: make(chan struct{})}
	defer close(p.left)
	rn.mu.Lock()
	p.index = rn.recordLocked(info, true)
	switch {
	case rn.done:
		rn.mu.Unlock()
		problem(w, http.StatusServiceUnavailable, "unavailable", "The run has ended.")
		return
	case rn.futureStep(&p.info):
		if rn.full() {
			rn.mu.Unlock()
			problem(w, http.StatusServiceUnavailable, "unavailable", "Too many requests held.")
			return
		}
		rn.queued = append(rn.queued, p)
		rn.signal()
	default:
		a := rn.fallback(p)
		if a.Hold {
			if rn.full() {
				rn.mu.Unlock()
				problem(w, http.StatusServiceUnavailable, "unavailable", "Too many requests held.")
				return
			}
			p.held = true
			rn.held = append(rn.held, p)
		}
		p.ans <- a
	}
	rn.mu.Unlock()
	rn.respond(w, r, p)
}

// full prunes requests whose client has left and reports whether the run
// holds maxPending requests. Callers hold rn.mu.
func (rn *playRun) full() bool {
	live := func(ps []*pending) []*pending {
		out := ps[:0]
		for _, p := range ps {
			select {
			case <-p.left:
			default:
				out = append(out, p)
			}
		}
		return out
	}
	rn.queued, rn.held = live(rn.queued), live(rn.held)
	return len(rn.queued)+len(rn.held) >= maxPending
}

// futureStep reports whether the current step or a later one waits for
// such a request. Callers hold rn.mu.
func (rn *playRun) futureStep(info *reqInfo) bool {
	for _, st := range rn.steps[rn.stepAt:] {
		if st.On != "" && mustMatcher(st.On).match(info) {
			return true
		}
	}
	return false
}

// fallback is the answer to a request outside the script. Callers hold rn.mu.
func (rn *playRun) fallback(p *pending) *reply {
	switch p.info.Kind {
	case "page":
		if pg := rn.latest[p.info.Target]; pg != nil {
			return &reply{page: pg, fallback: true}
		}
		return &reply{Status: http.StatusNotFound, fallback: true}
	case "stream":
		return &reply{Hold: true, fallback: true}
	}
	return &reply{Outcome: &halyard.Outcome{Outcome: "refused", Refused: []halyard.Problem{{Code: "unknown_action", Detail: "This scenario offers no such action now."}}}, fallback: true}
}

// respond writes the answers sent to p until one ends the request.
func (rn *playRun) respond(w http.ResponseWriter, r *http.Request, p *pending) {
	timeout := time.NewTimer(rn.srv.holdTimeout)
	defer timeout.Stop()
	stream := p.info.Kind == "stream"
	started := false
	start := func() {
		if started {
			return
		}
		started = true
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		flush(w)
	}
	for {
		var a *reply
		select {
		case a = <-p.ans:
		case <-r.Context().Done():
			return
		case <-timeout.C:
			if !started {
				problem(w, http.StatusServiceUnavailable, "unavailable", "Held too long.")
			}
			return
		}
		switch {
		case a == nil:
			if !started {
				problem(w, http.StatusServiceUnavailable, "unavailable", "The run has ended.")
			}
			return
		case a.Status != 0:
			if started {
				return
			}
			if a.Status == http.StatusNoContent || a.Status < 400 {
				w.WriteHeader(a.Status)
				return
			}
			pr := a.Problem
			if pr == nil {
				pr = &halyard.Problem{Code: codeFor(a.Status)}
			}
			writeJSONBody(w, a.Status, pr)
			return
		case a.page != nil && !stream:
			rn.served(p.info.Target, a.page)
			writeJSONBody(w, http.StatusOK, a.page)
			return
		case a.Outcome != nil && !stream:
			writeJSONBody(w, http.StatusOK, a.Outcome)
			return
		case a.Hold:
			if stream {
				start()
			}
		case a.frames != nil && stream:
			start()
			for _, f := range a.frames {
				if f.Page != nil {
					rn.served(f.Page.Path, f.Page)
				}
				b, err := json.Marshal(f)
				if err != nil {
					return
				}
				if _, err := fmt.Fprintf(w, "event: frame\ndata: %s\n\n", b); err != nil {
					return
				}
			}
			flush(w)
			if a.Then == "close" {
				return
			}
		default:
			if !started {
				problem(w, http.StatusInternalServerError, "unavailable", "The script answers this request with the wrong kind of answer.")
			}
			return
		}
	}
}

func (rn *playRun) served(path string, p *halyard.Page) {
	rn.mu.Lock()
	rn.latest[path] = p
	rn.mu.Unlock()
}

func codeFor(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "invalid"
	case http.StatusForbidden:
		return "forbidden"
	case http.StatusNotFound, http.StatusGone:
		return "not_found"
	case http.StatusConflict:
		return "conflict"
	}
	return "unavailable"
}

func flush(w http.ResponseWriter) {
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

func (rn *playRun) serveObserve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		problem(w, http.StatusMethodNotAllowed, "invalid", "Use POST.")
		return
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		problem(w, http.StatusUnsupportedMediaType, "invalid", "Send application/json.")
		return
	}
	if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
		problem(w, http.StatusForbidden, "forbidden", "Cross-origin observations are refused.")
		return
	}
	var o observation
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBody))
	if err := dec.Decode(&o); err != nil {
		problem(w, http.StatusBadRequest, "invalid", "The observation does not decode.")
		return
	}
	rn.mu.Lock()
	open, _ := rn.open["checkpoint"].(string)
	if open == "" || o.Checkpoint != open || rn.obs[open] != nil {
		rn.mu.Unlock()
		problem(w, http.StatusConflict, "conflict", "That checkpoint is not open.")
		return
	}
	rn.obs[open] = &o
	rn.mu.Unlock()
	rn.signal()
	w.WriteHeader(http.StatusNoContent)
}

// play runs the script, waits for the quiet period and judges the run.
func (rn *playRun) play() {
	for i, st := range rn.steps {
		rn.mu.Lock()
		rn.stepAt = i
		rn.mu.Unlock()
		var ok bool
		var since int
		switch {
		case st.On != "":
			ok, since = rn.playOn(i, st)
		case st.To != "":
			ok = rn.playTo(i, st)
			since = rn.logLen()
		case st.Do != nil:
			ok = rn.playDo(i, st)
			since = rn.logLen()
		default:
			ok = rn.playCheckpoint(i, st)
			since = rn.logLen()
		}
		if !ok {
			break
		}
		rn.mu.Lock()
		for _, n := range st.Never {
			rn.nevers = append(rn.nevers, neverRule{text: n, m: mustMatcher(n), step: i, since: since})
		}
		rn.mu.Unlock()
	}
	rn.mu.Lock()
	rn.stepAt = len(rn.steps)
	rn.open = map[string]any{"quiet_ms": rn.quiet.Milliseconds()}
	rn.mu.Unlock()
	for {
		rn.mu.Lock()
		idle := time.Since(rn.active)
		rn.mu.Unlock()
		if idle >= rn.quiet {
			break
		}
		if rn.overTime() {
			rn.add(check{Name: "run time", Verdict: "fail", Expected: "quiet for " + rn.quiet.String(), Got: "requests until the limit of " + rn.srv.maxRunTime.String()})
			break
		}
		time.Sleep(min(rn.quiet-idle, time.Until(rn.start.Add(rn.srv.maxRunTime))+time.Millisecond))
	}
	rn.finish()
}

func (rn *playRun) logLen() int {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	return len(rn.log)
}

func (rn *playRun) add(c check) {
	rn.mu.Lock()
	rn.checks = append(rn.checks, c)
	rn.mu.Unlock()
}

func intp(i int) *int { return &i }

func (rn *playRun) playOn(i int, st step) (bool, int) {
	m := mustMatcher(st.On)
	deadline := time.NewTimer(rn.srv.stepTimeout)
	defer deadline.Stop()
	for {
		rn.mu.Lock()
		rn.open = map[string]any{"step": i, "on": st.On, "note": st.Note}
		var got *pending
		live := rn.queued[:0]
		for _, p := range rn.queued {
			select {
			case <-p.left:
				continue
			default:
			}
			if got == nil && m.match(&p.info) {
				got = p
				continue
			}
			live = append(live, p)
		}
		rn.queued = live
		if got != nil {
			a := st.Answer
			if a.Hold || (got.info.Kind == "stream" && a.Status == 0 && a.Then != "close") {
				got.held = true
				rn.held = append(rn.held, got)
			}
			got.ans <- a
			rn.checks = append(rn.checks, check{Step: intp(i), Name: "on " + st.On, Verdict: "pass", Got: got.info.String(), Note: st.Note})
			rn.mu.Unlock()
			return true, got.index + 1
		}
		rn.mu.Unlock()
		select {
		case <-rn.wake:
		case <-deadline.C:
			rn.add(check{Step: intp(i), Name: "on " + st.On, Verdict: "fail", Expected: st.On, Got: "no matching request within " + rn.srv.stepTimeout.String(), Note: st.Note})
			return false, 0
		}
	}
}

// playDo opens a do step and waits until the client sends a submit of
// that action. A later on step answers it.
func (rn *playRun) playDo(i int, st step) bool {
	rn.mu.Lock()
	from := len(rn.log)
	rn.open = map[string]any{"step": i, "do": st.Do, "note": st.Note}
	rn.mu.Unlock()
	name := "do " + st.Do.Action
	deadline := time.NewTimer(rn.srv.stepTimeout)
	defer deadline.Stop()
	for {
		rn.mu.Lock()
		for _, r := range rn.log[min(from, len(rn.log)):] {
			if r.Kind == "submit" && r.Target == st.Do.Action {
				rn.checks = append(rn.checks, check{Step: intp(i), Name: name, Verdict: "pass", Note: st.Note})
				rn.mu.Unlock()
				return true
			}
		}
		rn.mu.Unlock()
		select {
		case <-rn.wake:
		case <-deadline.C:
			rn.add(check{Step: intp(i), Name: name, Verdict: "fail", Expected: "submit " + st.Do.Action, Got: "no submit within " + rn.srv.stepTimeout.String(), Note: st.Note})
			return false
		}
	}
}

func (rn *playRun) playTo(i int, st step) bool {
	m := mustMatcher(st.To)
	rn.mu.Lock()
	defer rn.mu.Unlock()
	for j := len(rn.held) - 1; j >= 0; j-- {
		p := rn.held[j]
		select {
		case <-p.left:
			continue
		default:
		}
		if !m.match(&p.info) {
			continue
		}
		p.ans <- st.Answer
		if p.info.Kind != "stream" && !st.Answer.Hold {
			rn.held = slices.Delete(rn.held, j, j+1)
		}
		rn.checks = append(rn.checks, check{Step: intp(i), Name: "to " + st.To, Verdict: "pass", Note: st.Note})
		return true
	}
	rn.checks = append(rn.checks, check{Step: intp(i), Name: "to " + st.To, Verdict: "fail", Expected: st.To, Got: "no such request is held open", Note: st.Note})
	return false
}

func (rn *playRun) playCheckpoint(i int, st step) bool {
	exp := map[string]any{}
	var outlines []string
	for _, k := range st.Display {
		o, err := outline.Outline(rn.sc.Pages[k])
		if err != nil {
			o = ""
		}
		outlines = append(outlines, o)
	}
	if outlines != nil {
		exp["outline"] = outlines
	}
	if st.Gone != nil {
		exp["gone"] = st.Gone
	}
	if st.Announced != nil {
		exp["announced"] = st.Announced
	}
	open := map[string]any{"step": i, "checkpoint": st.Checkpoint, "note": st.Note, "expect": exp}
	if len(st.Display) > 0 {
		open["position"] = rn.sc.Pages[st.Display[0]].Position
	}
	rn.mu.Lock()
	rn.open = open
	rn.mu.Unlock()
	deadline := time.NewTimer(rn.srv.stepTimeout)
	defer deadline.Stop()
	for {
		rn.mu.Lock()
		o := rn.obs[st.Checkpoint]
		rn.mu.Unlock()
		if o != nil {
			rn.judge(i, st, o, outlines)
			return true
		}
		select {
		case <-rn.wake:
		case <-deadline.C:
			rn.add(check{Step: intp(i), Name: "checkpoint " + st.Checkpoint, Verdict: "skip", Got: "no observation", Note: st.Note})
			return true
		}
	}
}

func (rn *playRun) judge(i int, st step, o *observation, outlines []string) {
	name := "checkpoint " + st.Checkpoint
	if o.Skip {
		rn.add(check{Step: intp(i), Name: name, Verdict: "skip", Got: "skipped", Note: st.Note})
		return
	}
	bad := "fail"
	if st.Warn {
		bad = "warn"
	}
	if outlines != nil {
		v := bad
		var got any
		if o.Outline != nil {
			got = *o.Outline
			if slices.Contains(outlines, *o.Outline) {
				v = "pass"
			}
		}
		rn.add(check{Step: intp(i), Name: name + " outline", Verdict: v, Expected: outlines, Got: got, Note: st.Note})
	}
	if st.Gone != nil {
		var want *string
		_ = json.Unmarshal(st.Gone, &want)
		v := bad
		switch {
		case want == nil && o.Gone == nil:
			v = "pass"
		case want != nil && o.Gone != nil && o.Gone.Code == *want:
			v = "pass"
		}
		rn.add(check{Step: intp(i), Name: name + " gone", Verdict: v, Expected: st.Gone, Got: o.Gone, Note: st.Note})
	}
	if st.Announced != nil {
		v := bad
		if o.Announced != nil && slices.Equal(o.Announced, st.Announced) {
			v = "pass"
		}
		rn.add(check{Step: intp(i), Name: name + " announced", Verdict: v, Expected: st.Announced, Got: o.Announced, Note: st.Note})
	}
}

// finish judges the never rules and expectations and ends every request
// still open.
func (rn *playRun) finish() {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	for _, n := range rn.nevers {
		var bad []string
		for _, r := range rn.log[min(n.since, len(rn.log)):] {
			if n.m.match(&r) {
				bad = append(bad, fmt.Sprintf("%s at %d ms", r, r.At))
			}
		}
		c := check{Step: intp(n.step), Name: "never " + n.text, Verdict: "pass"}
		if bad != nil {
			c.Verdict, c.Got = "fail", bad
		}
		rn.checks = append(rn.checks, c)
	}
	if want := rn.sc.Expect.Requests; len(want) > 0 {
		j := 0
		for _, r := range rn.log {
			if j < len(want) && mustMatcher(want[j]).match(&r) {
				j++
			}
		}
		c := check{Name: "requests in order", Verdict: "pass", Expected: want}
		if j < len(want) {
			c.Verdict, c.Got = "fail", "missing from "+want[j]
		}
		rn.checks = append(rn.checks, c)
	}
	keys := make([]string, 0, len(rn.sc.Expect.Count))
	for k := range rn.sc.Expect.Count {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		b := rn.sc.Expect.Count[k]
		m := mustMatcher(k)
		n := 0
		for _, r := range rn.log {
			if m.match(&r) {
				n++
			}
		}
		v := "pass"
		switch {
		case b.Min != nil && n < *b.Min, b.Max != nil && n > *b.Max:
			v = "fail"
		case b.WarnOver != nil && n > *b.WarnOver:
			v = "warn"
		}
		rn.checks = append(rn.checks, check{Name: "count " + k, Verdict: v, Expected: b, Got: n})
	}
	for _, p := range append(rn.queued, rn.held...) {
		select {
		case p.ans <- nil:
		default:
		}
	}
	rn.queued, rn.held = nil, nil
	rn.open = nil
	rn.done = true
	rn.ended = time.Now()
}

type runReport struct {
	Scenario  string    `json:"scenario"`
	Title     string    `json:"title"`
	Covers    []string  `json:"covers"`
	Variant   string    `json:"variant,omitempty"`
	Run       string    `json:"run"`
	State     string    `json:"state"`
	Verdict   string    `json:"verdict,omitempty"`
	BackoffMS int64     `json:"backoff_ms"`
	QuietMS   int64     `json:"quiet_ms"`
	Open      any       `json:"open,omitempty"`
	Dropped   int       `json:"dropped_requests,omitempty"`
	Checks    []check   `json:"checks"`
	Requests  []reqInfo `json:"requests"`
}

func (rn *playRun) report() runReport {
	rn.mu.Lock()
	defer rn.mu.Unlock()
	r := runReport{
		Scenario: rn.sc.Name, Title: rn.sc.Title, Covers: rn.sc.Covers, Variant: rn.variant, Run: rn.name,
		State: "running", BackoffMS: rn.backoff.Milliseconds(), QuietMS: rn.quiet.Milliseconds(),
		Checks: slices.Clone(rn.checks), Requests: slices.Clone(rn.log), Dropped: rn.dropped,
	}
	if r.Checks == nil {
		r.Checks = []check{}
	}
	if rn.open != nil {
		r.Open = rn.open
	}
	if rn.done {
		r.State = "done"
		r.Verdict = "pass"
		for _, c := range rn.checks {
			if c.Verdict == "fail" {
				r.Verdict = "fail"
				break
			}
			if c.Verdict == "warn" {
				r.Verdict = "warn"
			}
		}
	}
	return r
}

func problem(w http.ResponseWriter, status int, code, detail string) {
	writeJSONBody(w, status, halyard.Problem{Code: code, Detail: detail})
}

func writeJSONBody(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeRawJSON(w http.ResponseWriter, b []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(b)
}

func runScenarios(args []string, stdout, stderr io.Writer) int {
	fl := flag.NewFlagSet("scenarios", flag.ContinueOnError)
	fl.SetOutput(stderr)
	addr := fl.String("addr", "127.0.0.1:8790", "address to listen on")
	dir := fl.String("dir", "", "read scenarios from this directory instead of the built-in copy")
	quiet := fl.Duration("quiet", 3*time.Second, "the shortest quiet period at the end of a run")
	stepTimeout := fl.Duration("step-timeout", 10*time.Second, "how long a step waits for a request or an observation")
	if err := fl.Parse(args); err != nil {
		return 2
	}
	if fl.NArg() != 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	var fsys fs.FS
	if *dir != "" {
		fsys = os.DirFS(filepath.Clean(*dir))
	} else {
		sub, err := fs.Sub(scenarioFS, "scenarios")
		if err != nil {
			fmt.Fprintf(stderr, "halyard scenarios: %v\n", err)
			return 1
		}
		fsys = sub
	}
	s, err := newScenarioServer(fsys)
	if err != nil {
		fmt.Fprintf(stderr, "halyard scenarios: %v\n", err)
		return 1
	}
	s.minQuiet, s.stepTimeout = *quiet, *stepTimeout
	host, _, err := net.SplitHostPort(*addr)
	if err != nil {
		fmt.Fprintf(stderr, "halyard scenarios: bad -addr: %v\n", err)
		return 2
	}
	ip := net.ParseIP(host)
	s.loopback = host == "localhost" || (ip != nil && ip.IsLoopback())
	if !s.loopback {
		fmt.Fprintf(stderr, "halyard scenarios: warning: listening on %s, not only on this machine\n", *addr)
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintf(stderr, "halyard scenarios: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "halyard scenarios: http://%s/ (%d scenarios)\n", ln.Addr(), len(s.order))
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	if err := srv.Serve(ln); err != nil {
		fmt.Fprintf(stderr, "halyard scenarios: %v\n", err)
		return 1
	}
	return 0
}
