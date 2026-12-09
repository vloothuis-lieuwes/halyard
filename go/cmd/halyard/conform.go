package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/shell"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/server"
)

// Fixture paths (README, "Conformance"). A server run with -fixture serves
// them with a provider that behaves as documented there.
const (
	fixtureLive      = "/conform/live"
	fixtureStatic    = "/conform/static"
	fixtureForbidden = "/conform/forbidden"
	fixtureMissing   = "/conform/missing"
	fixtureRace      = "/conform/race"
	fixtureReload    = "/conform/reload"
	fixtureGone      = "/conform/gone"
	fixtureEcho      = "/conform/echo"
	fixtureCounter   = "/conform/counter"
	fixtureNav       = "/conform/nav"
	fixtureBig       = "/conform/big"
	fixtureWeird     = "/conform/weird"
	fixtureGrow      = "/conform/grow"
	fixtureBroken    = "/conform/broken"
)

// maxEvent bounds a stream line and event, so a hostile server cannot
// exhaust the runner's memory.
const maxEvent = 32 << 20

// echoMarker is in every bad caps value; an answer must not contain it.
const echoMarker = "conform-echo"

// unknownAction is an action id no server offers.
const unknownAction = "halyard-conform-no-such-action"

func runConform(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("conform", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("path", "", "a page to test; default: the shell's home, else its first menu entry")
	fixture := fs.Bool("fixture", false, "the server serves the conformance fixture under /conform/")
	token := fs.String("token", "", "bearer token sent in Authorization")
	timeout := fs.Duration("timeout", 5*time.Second, "how long to wait for each answer and frame")
	strict := fs.Bool("strict", false, "warnings fail the run")
	load := fs.Int("load", 0, "run the load checks, with this many times the base number of parallel requests; 0: skip them")
	budget := fs.Duration("budget", time.Second, "p95 latency above this is a warning")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *load < 0 || *load > 100 {
		fmt.Fprintf(stderr, "halyard conform: -load must be 0 to 100\n")
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	base, err := url.Parse(fs.Arg(0))
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		fmt.Fprintf(stderr, "halyard conform: base URL must be http or https\n")
		return 2
	}
	if *token != "" && base.Scheme == "http" && !loopback(base.Hostname()) {
		fmt.Fprintf(stderr, "halyard conform: warning: sending the token over plain http\n")
	}
	sc, err := loadSchemas()
	if err != nil {
		fmt.Fprintf(stderr, "halyard conform: %v\n", err)
		return 2
	}
	r := &conformer{
		base: strings.TrimSuffix(base.String(), "/"),
		hc: &http.Client{
			// A redirect is never a valid answer, and following one could
			// send the token elsewhere.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		runID:   randomID(),
		token:   *token,
		timeout: *timeout,
		fixture: *fixture,
		path:    *path,
		schemas: sc,
		out:     stdout,
		load:    *load,
		budget:  *budget,
	}
	if _, err := r.do("GET", "/shell", nil); err != nil {
		fmt.Fprintf(stderr, "halyard conform: %v\n", err)
		return 2
	}
	r.run()
	fmt.Fprintf(stdout, "%d passed, %d failed, %d warnings, %d skipped\n", r.passed, r.failed, r.warned, r.skipped)
	if r.failed > 0 || *strict && r.warned > 0 {
		return 1
	}
	return 0
}

type conformer struct {
	base    string
	hc      *http.Client
	token   string
	timeout time.Duration
	fixture bool
	path    string
	runID   string // this run's id, for fixture state
	schemas *schemas
	out     io.Writer
	load    int
	budget  time.Duration

	passed, failed, warned, skipped int

	mu    sync.Mutex
	leaks []string // 5xx answers that show internals

	shell   *halyard.Shell
	catalog *manifest.Catalog
	page    *halyard.Page
}

type skip string

func (s skip) Error() string { return string(s) }

// warning is a broken SHOULD, or a production concern the spec does not
// fix. It fails the run only with -strict.
type warning string

func (w warning) Error() string { return string(w) }

func warnf(format string, args ...any) error { return warning(fmt.Sprintf(format, args...)) }

func (r *conformer) check(name string, fn func() error) bool {
	err := fn()
	var s skip
	var w warning
	switch {
	case err == nil:
		r.passed++
		fmt.Fprintf(r.out, "ok   %s\n", name)
		return true
	case errors.As(err, &s):
		r.skipped++
		fmt.Fprintf(r.out, "skip %s: %s\n", name, terminalSafe(s.Error()))
	case errors.As(err, &w):
		r.warned++
		fmt.Fprintf(r.out, "warn %s: %s\n", name, terminalSafe(w.Error()))
	default:
		r.failed++
		fmt.Fprintf(r.out, "FAIL %s: %s\n", name, terminalSafe(err.Error()))
	}
	return false
}

// terminalSafe escapes control characters, line separators and invalid
// UTF-8 in a message, which may hold text from the server under test, so
// that text cannot move the cursor, rewrite earlier lines or forge a line.
func terminalSafe(msg string) string {
	var b strings.Builder
	for i, c := range msg {
		switch {
		case c == utf8.RuneError && !strings.HasPrefix(msg[i:], "\uFFFD"):
			fmt.Fprintf(&b, "\\x%02x", msg[i])
		case unicode.IsControl(c) || c == '\u2028' || c == '\u2029' || unicode.Is(unicode.Bidi_Control, c):
			fmt.Fprintf(&b, "\\u%04x", c)
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

func (r *conformer) run() {
	r.check("shell", r.checkShell)
	r.check("catalog and manifests", r.checkCatalog)
	r.check("page", r.checkPage)
	r.check("page: menu and its entries", r.checkMenu)
	r.check("page: shell search", r.checkSearch)
	r.check("page: 404 with not_found", r.checkMissing)
	for _, c := range badCaps() {
		for _, ep := range []string{"page", "submit", "stream"} {
			r.check(fmt.Sprintf("caps %s: %s gives 400", c.name, ep), func() error { return r.checkBadCaps(ep, c.value) })
		}
	}
	for _, c := range goodCaps() {
		r.check("caps "+c.name+": accepted", func() error { return r.checkGoodCaps(c.value) })
	}
	r.check("caps: token flow with POST /caps", r.checkCapsToken)
	r.check("submit: unknown action refused with unknown_action", r.checkUnknownAction)
	r.check("stream: first frame", r.checkStream)
	r.check("stream: 404 for a missing page", func() error {
		return r.checkStreamStatus(r.missingPath(), http.StatusNotFound)
	})
	r.runHostile()
	defer r.check("server errors: no internals in the body", r.checkLeaks)
	if !r.fixture {
		r.check("fixture checks", func() error { return skip("run with -fixture against a fixture server") })
		return
	}
	r.check("fixture: static page", func() error { _, err := r.getPage(fixtureStatic, ""); return err })
	r.check("fixture: stream 204 for a static page", func() error {
		return r.checkStreamStatus(fixtureStatic, http.StatusNoContent)
	})
	r.check("fixture: page 403 with forbidden", func() error {
		return r.checkProblemStatus("/page?"+query(fixtureForbidden, "", ""), http.StatusForbidden, halyard.CodeForbidden)
	})
	r.check("fixture: stream 403", func() error { return r.checkStreamStatus(fixtureForbidden, http.StatusForbidden) })
	r.check("fixture: change during stream open", r.checkRace)
	r.check("fixture: reload frame ends the stream", r.checkReload)
	r.check("fixture: gone frame ends the stream", r.checkGone)
	r.runFixture()
}

// --- plain JSON endpoints ---

type answer struct {
	status int
	header http.Header
	body   []byte
}

func (r *conformer) do(method, rel string, body []byte) (*answer, error) {
	var hdr http.Header
	if body != nil {
		hdr = http.Header{"Content-Type": {"application/json"}}
	}
	return r.raw(method, rel, hdr, body)
}

// raw sends a request with exactly the headers in hdr, plus the token.
func (r *conformer) raw(method, rel string, hdr http.Header, body []byte) (*answer, error) {
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, r.base+rel, rd)
	if err != nil {
		return nil, err
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	r.auth(req)
	res, err := r.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 500 {
		if s := leaksInternals(b); s != "" {
			r.mu.Lock()
			r.leaks = append(r.leaks, fmt.Sprintf("%s %s: %d holds %q", method, strings.SplitN(rel, "?", 2)[0], res.StatusCode, s))
			r.mu.Unlock()
		}
	}
	return &answer{status: res.StatusCode, header: res.Header, body: b}, nil
}

func (r *conformer) auth(req *http.Request) {
	if r.token != "" {
		req.Header.Set("Authorization", "Bearer "+r.token)
	}
}

// json checks the status, the content type and the schema definition def,
// then decodes the body into out when out is not nil.
func (a *answer) json(s *schemas, status int, def string, out any) error {
	if a.status != status {
		return fmt.Errorf("status %d, want %d", a.status, status)
	}
	if err := jsonType(a.header.Get("Content-Type")); err != nil {
		return err
	}
	v, err := decodeJSON(a.body)
	if err != nil {
		return fmt.Errorf("body: %v", err)
	}
	if probs := s.validate(def, v); len(probs) > 0 {
		return fmt.Errorf("not a valid %s: %s", def, strings.Join(probs, "; "))
	}
	if out != nil {
		if err := json.Unmarshal(a.body, out); err != nil {
			return fmt.Errorf("body: %v", err)
		}
	}
	return nil
}

func jsonType(ct string) error {
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil || mt != "application/json" {
		return fmt.Errorf("content type %q, want application/json", ct)
	}
	if cs, ok := params["charset"]; ok && !strings.EqualFold(cs, "utf-8") {
		return fmt.Errorf("content type %q, want UTF-8", ct)
	}
	return nil
}

func query(path, position, caps string) string {
	q := url.Values{}
	q.Set("path", path)
	if position != "" {
		q.Set("position", position)
	}
	if caps != "" {
		q.Set("caps", caps)
	}
	return q.Encode()
}

func (r *conformer) checkShell() error {
	a, err := r.do("GET", "/shell", nil)
	if err != nil {
		return err
	}
	var s halyard.Shell
	if err := a.json(r.schemas, 200, "shell", &s); err != nil {
		return err
	}
	r.shell = &s
	return nil
}

func (r *conformer) checkCatalog() error {
	a, err := r.do("GET", "/manifests", nil)
	if err != nil {
		return err
	}
	var docs struct {
		Manifests []json.RawMessage `json:"manifests"`
	}
	if err := a.json(r.schemas, 200, "manifests", &docs); err != nil {
		return fmt.Errorf("manifests: %v", err)
	}
	var ms []*manifest.Manifest
	for i, raw := range docs.Manifests {
		m, err := manifest.Parse(raw)
		if err != nil {
			return fmt.Errorf("manifest %d: %v", i, err)
		}
		ms = append(ms, m)
	}
	if len(ms) == 0 || ms[0].Vocabulary != manifest.Baseline().Vocabulary {
		return errors.New("manifests: the baseline is not first")
	}
	cat, err := manifest.NewCatalog(ms[1:]...)
	if err != nil {
		return fmt.Errorf("manifests: %v", err)
	}
	if a, err = r.do("GET", "/catalog", nil); err != nil {
		return err
	}
	var got struct {
		Types []manifest.TypeRef `json:"types"`
	}
	if err := a.json(r.schemas, 200, "catalog", &got); err != nil {
		return fmt.Errorf("catalog: %v", err)
	}
	if want := cat.Types(); !slices.Equal(got.Types, want) {
		return fmt.Errorf("catalog lists %v, the manifests give %v", got.Types, want)
	}
	r.catalog = cat
	return nil
}

// livePath is the page the general checks use.
func (r *conformer) livePath() (string, error) {
	switch {
	case r.path != "":
		return r.path, nil
	case r.fixture && (r.shell == nil || r.shell.Home == ""):
		return fixtureLive, nil
	case r.shell == nil:
		return "", skip("no shell")
	case r.shell.Home != "":
		return r.shell.Home, nil
	}
	if es, err := r.menuEntries(); err == nil && len(es) > 0 {
		return es[0].Path, nil
	}
	return "", skip("the shell has no home and no menu entries; pass -path")
}

// menuEntries fetches the shell's menu page and returns its entries (spec
// 10.6). A shell without a menu gives none.
func (r *conformer) menuEntries() ([]action.MenuEntry, error) {
	if r.shell == nil || r.shell.Menu == "" {
		return nil, nil
	}
	if !halyard.ValidPath(r.shell.Menu) {
		return nil, fmt.Errorf("menu %q breaks the path rules of 10.1", r.shell.Menu)
	}
	p, err := r.getPage(r.shell.Menu, "")
	if err != nil {
		return nil, fmt.Errorf("%s: %v", r.shell.Menu, err)
	}
	if probs := server.CheckMenu(p); len(probs) > 0 {
		return nil, fmt.Errorf("%s: %s", r.shell.Menu, strings.Join(probs, "; "))
	}
	res, err := action.NewResolver(p)
	if err != nil {
		return nil, fmt.Errorf("%s: %v", r.shell.Menu, err)
	}
	return res.MenuEntries(), nil
}

// getPage fetches a page and checks it against the schema and, with the
// catalog, against the caps (spec 18.3).
func (r *conformer) getPage(path, caps string) (*halyard.Page, error) {
	a, err := r.do("GET", "/page?"+query(path, "", caps), nil)
	if err != nil {
		return nil, err
	}
	var p halyard.Page
	if err := a.json(r.schemas, 200, "page", &p); err != nil {
		return nil, err
	}
	if err := r.typesOK(caps, &halyard.Frame{Page: &p}); err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *conformer) typesOK(caps string, f *halyard.Frame) error {
	if r.catalog == nil {
		return nil
	}
	v, err := manifest.ParseCapsValue(caps)
	if err != nil {
		return err
	}
	if v.Token != "" {
		// What a token stands for is the server's choice: a subset of
		// the posted list, which this check does not know.
		return nil
	}
	c := v.List
	if probs := server.CheckFrame(r.catalog, c, f); len(probs) > 0 {
		return fmt.Errorf("with caps %q: %s", caps, strings.Join(probs, "; "))
	}
	return nil
}

func (r *conformer) checkPage() error {
	path, err := r.livePath()
	if err != nil {
		return err
	}
	p, err := r.getPage(path, "")
	if err != nil {
		return err
	}
	r.page = p
	if r.catalog == nil {
		return nil
	}
	// Every type the server knows, so the page may use them all.
	var names []string
	for _, t := range r.catalog.Types() {
		names = append(names, t.Name)
	}
	if all := strings.Join(names, ","); len(names) <= 256 && len(all) <= 4096 {
		_, err = r.getPage(path, all)
	}
	return err
}

// checkMenu fetches the shell's menu page and the pages of its entries
// (spec 10.6).
func (r *conformer) checkMenu() error {
	if r.shell == nil || r.shell.Menu == "" {
		return skip("no menu")
	}
	es, err := r.menuEntries()
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	if r.page != nil {
		seen[r.page.Path] = true
	}
	for _, n := range es {
		if seen[n.Path] || len(seen) > 20 {
			continue
		}
		seen[n.Path] = true
		if _, err := r.getPage(n.Path, ""); err != nil {
			return fmt.Errorf("%s: %v", n.Path, err)
		}
	}
	return nil
}

// checkSearch fetches the shell's search page for a query (spec 10.5).
func (r *conformer) checkSearch() error {
	if r.shell == nil || r.shell.Search == "" {
		return skip("no search")
	}
	if !halyard.ValidPath(r.shell.Search) || strings.Contains(r.shell.Search, "#") {
		return fmt.Errorf("search %q breaks the path rules of 10.1 or holds #", r.shell.Search)
	}
	for _, kv := range action.ParseQuery(r.shell.Search) {
		if kv[0] == "q" {
			return fmt.Errorf("search %q already has the query key q", r.shell.Search)
		}
	}
	path, ok := shell.SearchPath(r.shell, "a")
	if !ok {
		return fmt.Errorf("search %q gives no path a client may fetch", r.shell.Search)
	}
	if _, err := r.getPage(path, ""); err != nil {
		return fmt.Errorf("%s: %v", path, err)
	}
	return nil
}

func randomID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (r *conformer) missingPath() string {
	if r.fixture {
		return fixtureMissing
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "/halyard-conform/missing-" + hex.EncodeToString(b)
}

func (r *conformer) checkProblemStatus(rel string, status int, code string) error {
	a, err := r.do("GET", rel, nil)
	if err != nil {
		return err
	}
	var p halyard.Problem
	if err := a.json(r.schemas, status, "problem", &p); err != nil {
		return err
	}
	if p.Code != code {
		return fmt.Errorf("problem code %q, want %q", p.Code, code)
	}
	return nil
}

func (r *conformer) checkMissing() error {
	return r.checkProblemStatus("/page?"+query(r.missingPath(), "", ""), http.StatusNotFound, halyard.CodeNotFound)
}

// --- caps (spec 18.2) ---

type capsCase struct{ name, value string }

// names returns n type names joined by commas, each size bytes long and
// the last one last bytes long.
func names(n, size int, last int) string {
	parts := make([]string, n)
	for i := range parts {
		l := size
		if i == n-1 {
			l = last
		}
		head := "x." + echoMarker
		if l < len(head)+3 {
			head = "x.e"
		}
		parts[i] = head + strings.Repeat("x", l-len(head)-2) + "@1"
	}
	return strings.Join(parts, ",")
}

func badCaps() []capsCase {
	return []capsCase{
		{"upper case", "x.Conform-Echo@1"},
		{"leading zero", "x." + echoMarker + "@01"},
		{"major zero", "x." + echoMarker + "@0"},
		{"major of 10 digits", "x." + echoMarker + "@1234567890"},
		{"empty major", "x." + echoMarker + "@"},
		{"two dots", "a.b." + echoMarker + "@1"},
		{"empty vocabulary", "." + echoMarker + "@1"},
		{"no major", "x." + echoMarker + ",halyard.entry@1"},
		{"empty name", echoMarker + ",,halyard.entry@1"},
		{"trailing comma", echoMarker + ",halyard.entry@1,"},
		{"white space", echoMarker + ", halyard.entry@1"},
		{"4097 bytes", names(128, 31, 33)},
		{"257 names", names(257, 14, 14)},
		{"bad token", echoMarker + "/x"},
		{"token of 65 characters", echoMarker + strings.Repeat("x", 65-len(echoMarker))},
	}
}

func goodCaps() []capsCase {
	return []capsCase{
		{"absent", ""},
		{"unknown core cap", "halyard-conform-later@1,halyard.entry@1"},
		{"duplicates", "halyard.entry@1,halyard.entry@1"},
		{"unknown names", "halyard-conform.unknown@7,halyard.entry@1"},
		{"4096 bytes", names(128, 31, 32)},
		{"256 names", names(256, 14, 14)},
		{"empty profile token", manifest.CapsHash(nil)},
	}
}

// checkCapsToken checks the token flow (spec 18.2.2): an unknown token
// gives 409 caps-unknown, and the token POST {base}/caps returns is
// accepted.
func (r *conformer) checkCapsToken() error {
	path, err := r.livePath()
	if err != nil {
		return err
	}
	list := []string{"halyard-conform.token@1", "nav@1"}
	if err := r.checkProblemStatus("/page?"+query(path, "", "h:halyard-conform-unknown-token"), http.StatusConflict, halyard.CodeCapsUnknown); err != nil {
		return err
	}
	body, _ := json.Marshal(map[string][]string{"caps": list})
	a, err := r.do("POST", "/caps", body)
	if err != nil {
		return err
	}
	if a.status != http.StatusOK {
		return fmt.Errorf("POST /caps: status %d, want 200", a.status)
	}
	var out struct {
		Caps string `json:"caps"`
	}
	if err := json.Unmarshal(a.body, &out); err != nil {
		return fmt.Errorf("POST /caps: %v", err)
	}
	if v, err := manifest.ParseCapsValue(out.Caps); err != nil || v.Token == "" {
		return fmt.Errorf("POST /caps: bad token %q", out.Caps)
	}
	_, err = r.getPage(path, out.Caps)
	return err
}

func (r *conformer) checkBadCaps(endpoint, caps string) error {
	path, err := r.livePath()
	if err != nil {
		return err
	}
	q := query(path, "", caps)
	var a *answer
	switch endpoint {
	case "submit":
		b, _ := json.Marshal(halyard.Submit{Path: path, Position: "p", Action: unknownAction})
		a, err = r.do("POST", "/submit?"+url.Values{"caps": {caps}}.Encode(), b)
	default:
		a, err = r.do("GET", "/"+endpoint+"?"+q, nil)
	}
	if err != nil {
		return err
	}
	if bytes.Contains(bytes.ToLower(a.body), []byte(echoMarker)) {
		return errors.New("the answer echoes the caps value")
	}
	var p halyard.Problem
	if err := a.json(r.schemas, http.StatusBadRequest, "problem", &p); err != nil {
		return err
	}
	if p.Code != halyard.CodeInvalid {
		return fmt.Errorf("problem code %q, want %q", p.Code, halyard.CodeInvalid)
	}
	return nil
}

func (r *conformer) checkGoodCaps(caps string) error {
	path, err := r.livePath()
	if err != nil {
		return err
	}
	_, err = r.getPage(path, caps)
	return err
}

// --- submit ---

func (r *conformer) checkUnknownAction() error {
	path, err := r.livePath()
	if err != nil {
		return err
	}
	pos := "p"
	if r.page != nil {
		pos = r.page.Position
	}
	b, _ := json.Marshal(halyard.Submit{Path: path, Position: pos, Action: unknownAction})
	a, err := r.do("POST", "/submit", b)
	if err != nil {
		return err
	}
	var o halyard.Outcome
	if err := a.json(r.schemas, 200, "outcome", &o); err != nil {
		return err
	}
	if o.Outcome != halyard.Refused {
		return fmt.Errorf("outcome %q, want refused", o.Outcome)
	}
	if !slices.ContainsFunc(o.Refused, func(p halyard.Problem) bool { return p.Code == halyard.CodeUnknownAction }) {
		return fmt.Errorf("refused %v, want unknown_action", o.Refused)
	}
	return r.typesOK("", o.Frame)
}

// --- streams ---

type stream struct {
	r      *conformer
	cancel context.CancelFunc
	res    *http.Response
	items  chan sseItem
}

// sseItem is a frame event or a comment. Data is nil at the end of the
// stream.
type sseItem struct {
	comment bool
	data    []byte
	err     error
}

func (r *conformer) openStream(path, position string) (*stream, error) {
	return r.openStreamRel("/stream?"+query(path, position, ""), nil)
}

// openStreamRel opens a stream at rel with the extra headers in hdr. With
// Accept-Encoding set it decompresses gzip itself.
func (r *conformer) openStreamRel(rel string, hdr http.Header) (*stream, error) {
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, "GET", r.base+rel, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	r.auth(req)
	timer := time.AfterFunc(r.timeout, cancel)
	res, err := r.hc.Do(req)
	timer.Stop()
	if err != nil {
		cancel()
		return nil, err
	}
	s := &stream{r: r, cancel: cancel, res: res, items: make(chan sseItem)}
	go func() {
		var body io.Reader = res.Body
		if strings.EqualFold(res.Header.Get("Content-Encoding"), "gzip") {
			zr, err := gzip.NewReader(res.Body)
			if err != nil {
				select {
				case s.items <- sseItem{err: fmt.Errorf("gzip: %v", err)}:
				case <-ctx.Done():
				}
				close(s.items)
				return
			}
			body = zr
		}
		readSSE(ctx, body, s.items)
	}()
	return s, nil
}

func (s *stream) close() {
	s.cancel()
	s.res.Body.Close()
}

// readSSE parses an event stream as spec 11 says and sends each frame event
// and comment. It closes items at the end of the stream, and stops when ctx
// ends.
func readSSE(ctx context.Context, body io.Reader, items chan<- sseItem) {
	defer close(items)
	send := func(it sseItem) bool {
		select {
		case items <- it:
			return true
		case <-ctx.Done():
			return false
		}
	}
	br := bufio.NewReader(body)
	var line []byte
	var event string
	var data [][]byte
	size := 0
	lastCR := false
	for {
		c, err := br.ReadByte()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				send(sseItem{err: err})
			}
			return
		}
		if lastCR {
			lastCR = false
			if c == '\n' {
				continue
			}
		}
		if c != '\r' && c != '\n' {
			if len(line) >= maxEvent {
				send(sseItem{err: fmt.Errorf("a stream line over %d bytes", maxEvent)})
				return
			}
			line = append(line, c)
			continue
		}
		lastCR = c == '\r'
		switch {
		case len(line) == 0:
			if event == "frame" && len(data) > 0 {
				if joined := bytes.Join(data, []byte("\n")); len(joined) > 0 && !send(sseItem{data: joined}) {
					return
				}
			}
			event, data, size = "", nil, 0
		case line[0] == ':':
			if !send(sseItem{comment: true}) {
				return
			}
		default:
			name, value, _ := bytes.Cut(line, []byte(":"))
			value = bytes.TrimPrefix(value, []byte(" "))
			switch string(name) {
			case "event":
				event = string(value)
			case "data":
				size += len(value)
				if size > maxEvent {
					send(sseItem{err: fmt.Errorf("a stream event over %d bytes", maxEvent)})
					return
				}
				data = append(data, slices.Clone(value))
			}
		}
		line = line[:0]
	}
}

func (s *stream) frames() error {
	if s.res.StatusCode != 200 {
		return fmt.Errorf("status %d, want 200", s.res.StatusCode)
	}
	ct := s.res.Header.Get("Content-Type")
	if mt, _, err := mime.ParseMediaType(ct); err != nil || mt != "text/event-stream" {
		return fmt.Errorf("content type %q, want text/event-stream", ct)
	}
	return nil
}

var errEnd = errors.New("the stream ended")

// next returns the next item: a frame, or with comments set, a comment.
func (s *stream) next(comments bool) (*halyard.Frame, error) {
	timeout := time.After(s.r.timeout)
	for {
		select {
		case it, ok := <-s.items:
			switch {
			case !ok:
				return nil, errEnd
			case it.err != nil:
				return nil, it.err
			case it.comment && comments:
				return nil, nil
			case it.comment:
				continue
			}
			v, err := decodeJSON(it.data)
			if err != nil {
				return nil, fmt.Errorf("frame: %v", err)
			}
			if probs := s.r.schemas.validate("frame", v); len(probs) > 0 {
				return nil, fmt.Errorf("not a valid frame: %s", strings.Join(probs, "; "))
			}
			var f halyard.Frame
			if err := json.Unmarshal(it.data, &f); err != nil {
				return nil, fmt.Errorf("frame: %v", err)
			}
			return &f, s.r.typesOK("", &f)
		case <-timeout:
			return nil, fmt.Errorf("nothing within %v", s.r.timeout)
		}
	}
}

func (s *stream) frame() (*halyard.Frame, error) { return s.next(false) }

// end waits for the stream to close, ignoring comments.
func (s *stream) end() error {
	f, err := s.frame()
	switch {
	case errors.Is(err, errEnd):
		return nil
	case err != nil:
		return fmt.Errorf("want the stream to end: %v", err)
	}
	return fmt.Errorf("frame %+v after the last frame", f)
}

func (r *conformer) checkStream() error {
	path, err := r.livePath()
	if err != nil {
		return err
	}
	s, err := r.openStream(path, "")
	if err != nil {
		return err
	}
	defer s.close()
	if s.res.StatusCode == http.StatusNoContent {
		return skip(path + " is static (204); use -path for a live page or -fixture")
	}
	if err := s.frames(); err != nil {
		return err
	}
	f, err := s.frame()
	if err != nil {
		return err
	}
	if f.Page == nil {
		return errors.New("first frame without position is not a page frame")
	}
	return nil
}

func (r *conformer) checkStreamStatus(path string, status int) error {
	s, err := r.openStream(path, "")
	if err != nil {
		return err
	}
	defer s.close()
	if s.res.StatusCode != status {
		return fmt.Errorf("status %d, want %d", s.res.StatusCode, status)
	}
	if status == http.StatusNoContent {
		if err := s.end(); err != nil {
			return fmt.Errorf("204 with a body: %v", err)
		}
	}
	return nil
}

// checkRace: every build of the race page has a new position, so the
// rebuild right after subscribing must send a second frame (spec 11). The
// stream then idles and should send a heartbeat comment; the spec does not
// require one, so a missing heartbeat is a warning.
func (r *conformer) checkRace() error {
	s, err := r.openStream(fixtureRace, "")
	if err != nil {
		return err
	}
	defer s.close()
	if err := s.frames(); err != nil {
		return err
	}
	first, err := s.frame()
	if err != nil {
		return err
	}
	if first.Page == nil {
		return errors.New("first frame is not a page frame")
	}
	second, err := s.frame()
	if err != nil {
		return fmt.Errorf("change during open lost: %v", err)
	}
	switch {
	case second.Position == first.Position:
		return errors.New("second frame has the first frame's position")
	case second.Patch != nil && second.Base != first.Position:
		return fmt.Errorf("patch base %q, want %q", second.Base, first.Position)
	case second.Page == nil && second.Patch == nil:
		return errors.New("second frame is neither page nor patch")
	}
	for {
		f, err := s.next(true)
		if err != nil {
			return warnf("no heartbeat comment within %v: %v; proxies may close an idle stream", r.timeout, err)
		}
		if f == nil {
			return nil
		}
	}
}

func (r *conformer) checkReload() error {
	s, err := r.openStream(fixtureReload, "")
	if err != nil {
		return err
	}
	defer s.close()
	if err := s.frames(); err != nil {
		return err
	}
	f, err := s.frame()
	if err != nil {
		return err
	}
	if !f.Reload {
		return errors.New("first frame is not a reload frame")
	}
	return s.end()
}

func (r *conformer) checkGone() error {
	s, err := r.openStream(fixtureGone, "")
	if err != nil {
		return err
	}
	defer s.close()
	if err := s.frames(); err != nil {
		return err
	}
	f, err := s.frame()
	if err != nil {
		return err
	}
	if f.Page == nil {
		return errors.New("first frame is not a page frame")
	}
	if f, err = s.frame(); err != nil {
		return err
	}
	if f.Gone == nil || f.Gone.Code != halyard.CodeNotFound {
		return fmt.Errorf("frame %+v, want gone with not_found", f)
	}
	return s.end()
}
