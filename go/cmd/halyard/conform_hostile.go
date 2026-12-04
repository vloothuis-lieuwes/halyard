package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// Checks that hold for any server, also one with real data. None of them
// stores anything: every submit names an unknown action or does not parse.

// evilOrigin is a reserved name (RFC 2606) that does not resolve.
const evilOrigin = "https://evil.example"

func (r *conformer) runHostile() {
	r.check("path: 2049 bytes on page gives 400 without echo", func() error {
		return r.checkLongPath("page")
	})
	r.check("path: 2049 bytes on stream gives 400 without echo", func() error {
		return r.checkLongPath("stream")
	})
	r.check("path: 2049 bytes in a submit gives 400 without echo", func() error {
		return r.checkLongPath("submit")
	})
	r.check("path: 2049 bytes of two-byte characters gives 400", r.checkLongWidePath)
	r.check("path: 2048 bytes is not refused as too long", r.checkMaxPath)
	for _, c := range badMediaTypes() {
		r.check("submit as "+c.name+" gives 415", func() error { return r.checkMediaType(c.value, http.StatusUnsupportedMediaType) })
	}
	r.check("submit as application/json with charset is accepted", func() error {
		return r.checkMediaType("application/json; charset=utf-8", http.StatusOK)
	})
	r.check("submit as Application/JSON is accepted", func() error {
		if err := r.checkMediaType("Application/JSON", http.StatusOK); err != nil {
			return warnf("media types are case-insensitive (RFC 9110): %v", err)
		}
		return nil
	})
	r.check("submit sent chunked is accepted", r.checkChunkedSubmit)
	for _, c := range malformedSubmits() {
		r.check("submit "+c.name+": refused without a server error", func() error { return r.checkMalformedSubmit(c.body) })
	}
	r.check("submit of 4 MiB: refused without a server error", r.checkHugeSubmit)
	r.check("submit with trailing data after the JSON: refused", r.checkTrailingData)
	r.check("submit with an unknown member: answered", r.checkUnknownMember)
	for _, c := range r.oddStacks() {
		r.check("submit with "+c.name+": answered", func() error { return r.checkOddStack(c.body) })
	}
	for _, c := range wrongMethods() {
		r.check(fmt.Sprintf("%s %s: no server error", c.name, c.query), func() error { return r.checkWrongMethod(c.name, c.query) })
	}
	for _, c := range garbageQueries() {
		for _, ep := range []string{"page", "stream"} {
			r.check(fmt.Sprintf("query %s on %s: no server error", c.name, ep), func() error { return r.checkGarbageQuery(ep, c.query) })
		}
	}
	r.check("shell still answers after hostile requests", r.checkAlive)
	r.check("stream: unknown position gives a page frame first", r.checkStalePosition)
	r.check("stream: gzip accepted still sends the first frame", r.checkGzipStream)
	r.check("page: the same blocks whatever the caps", r.checkSameBlocks)
	r.check("catalog and manifests: the same on every request", r.checkStableDocs)
	r.check("cors: no credentialed access for other origins", r.checkCORS)
	r.check("cache: answers are not stored by shared caches", r.checkCacheHeaders)
	if r.load == 0 {
		r.check("load checks", func() error { return skip("run with -load 1 or more") })
	} else {
		r.check(fmt.Sprintf("load: %d parallel page requests", 32*r.load), r.checkParallelPages)
		r.check(fmt.Sprintf("load: %d parallel streams", 16*r.load), r.checkParallelStreams)
		r.check(fmt.Sprintf("load: %d streams dropped at once", 64*r.load), r.checkDroppedStreams)
	}
}

// --- path limit (spec 11) ---

func longPath(n int) string {
	p := "/" + echoMarker + "/"
	return p + strings.Repeat("x", n-len(p))
}

func (r *conformer) checkLongPath(endpoint string) error {
	p := longPath(halyard.MaxPath + 1)
	var a *answer
	var err error
	switch endpoint {
	case "submit":
		b, _ := json.Marshal(halyard.Submit{Path: p, Position: "p", Action: unknownAction})
		a, err = r.do("POST", "/submit", b)
	default:
		a, err = r.do("GET", "/"+endpoint+"?"+query(p, "", ""), nil)
	}
	if err != nil {
		return err
	}
	return r.wantInvalid(a, http.StatusBadRequest)
}

// wantInvalid checks for a Problem of code invalid with status, and that
// the answer does not echo the request.
func (r *conformer) wantInvalid(a *answer, status int) error {
	if bytes.Contains(bytes.ToLower(a.body), []byte(echoMarker)) {
		return errors.New("the answer echoes the value")
	}
	var p halyard.Problem
	if err := a.json(r.schemas, status, "problem", &p); err != nil {
		return err
	}
	if p.Code != halyard.CodeInvalid {
		return fmt.Errorf("problem code %q, want %q", p.Code, halyard.CodeInvalid)
	}
	return nil
}

func (r *conformer) checkMaxPath() error {
	p := "/halyard-conform/"
	p += strings.Repeat("x", halyard.MaxPath-len(p))
	if r.fixture {
		p = fixtureEcho + "/"
		p += strings.Repeat("x", halyard.MaxPath-len(p))
	}
	a, err := r.do("GET", "/page?"+query(p, "", ""), nil)
	if err != nil {
		return err
	}
	switch {
	case a.status == http.StatusBadRequest:
		return errors.New("400 for a path of exactly 2048 bytes")
	case a.status >= 500:
		return fmt.Errorf("status %d", a.status)
	case r.fixture:
		var pg halyard.Page
		if err := a.json(r.schemas, 200, "page", &pg); err != nil {
			return err
		}
		if pg.Path != p {
			return errors.New("the echo page has another path")
		}
	}
	return nil
}

// --- submit media type (spec 11) ---

func badMediaTypes() []capsCase {
	return []capsCase{
		{"no Content-Type", ""},
		{"text/plain", "text/plain"},
		{"a form", "application/x-www-form-urlencoded"},
		{"multipart", "multipart/form-data; boundary=x"},
		{"application/jsonp", "application/jsonp"},
		{"application/merge-patch+json", "application/merge-patch+json"},
		{"application/vnd.x+json", "application/vnd.x+json"},
		{"application/json-seq", "application/json-seq"},
	}
}

func (r *conformer) unknownSubmit() []byte {
	path, _ := r.livePath()
	if path == "" {
		path = "/"
	}
	pos := "p"
	if r.page != nil {
		pos = r.page.Position
	}
	b, _ := json.Marshal(halyard.Submit{Path: path, Position: pos, Action: unknownAction})
	return b
}

func (r *conformer) checkMediaType(ct string, status int) error {
	hdr := http.Header{}
	if ct != "" {
		hdr.Set("Content-Type", ct)
	}
	a, err := r.raw("POST", "/submit", hdr, r.unknownSubmit())
	if err != nil {
		return err
	}
	if status == http.StatusOK {
		var o halyard.Outcome
		return a.json(r.schemas, 200, "outcome", &o)
	}
	return r.wantInvalid(a, status)
}

// --- malformed submits ---

type bodyCase struct {
	name string
	body []byte
}

func malformedSubmits() []bodyCase {
	deep := strings.Repeat("[", 100000) + strings.Repeat("]", 100000)
	return []bodyCase{
		{"that is not JSON", []byte("hello")},
		{"that is empty", []byte{}},
		{"of null", []byte("null")},
		{"of an array", []byte("[]")},
		{"of a string", []byte(`"submit"`)},
		{"that is cut off", []byte(`{"path": "/", "position": "p", "action": "` + unknownAction)},
		{"with invalid UTF-8", []byte("{\"path\": \"/\xff\xfe\", \"position\": \"p\", \"action\": \"" + unknownAction + "\"}")},
		{"nested 100000 deep", []byte(`{"path": "/", "position": "p", "action": "` + unknownAction + `", "values": {"a": ` + deep + `}}`)},
		{"with members of the wrong type", []byte(`{"path": 5, "position": [], "action": {}}`)},
		{"without path", []byte(`{"position": "p", "action": "` + unknownAction + `"}`)},
		{"without action", []byte(`{"path": "/", "position": "p"}`)},
		{"with a NUL in the action", []byte(`{"path": "/", "position": "p", "action": "a\u0000b"}`)},
		{"with values that are not a map", []byte(`{"path": "/", "position": "p", "action": "` + unknownAction + `", "values": [1, 2]}`)},
		{"with preconditions that are not strings", []byte(`{"path": "/", "position": "p", "action": "` + unknownAction + `", "preconditions": {"a": 1}}`)},
	}
}

// checkMalformedSubmit wants a 4xx, or a 200 with a valid refused outcome.
// It never accepts a 5xx: bad input is the client's fault.
func (r *conformer) checkMalformedSubmit(body []byte) error {
	a, err := r.do("POST", "/submit", body)
	if err != nil {
		return err
	}
	return r.refusedWithoutError(a)
}

func (r *conformer) refusedWithoutError(a *answer) error {
	switch {
	case a.status >= 500:
		return fmt.Errorf("status %d", a.status)
	case a.status == 200:
		var o halyard.Outcome
		if err := a.json(r.schemas, 200, "outcome", &o); err != nil {
			return err
		}
		if o.Outcome != halyard.Refused {
			return fmt.Errorf("outcome %q, want refused or a 4xx", o.Outcome)
		}
	case a.status < 400:
		return fmt.Errorf("status %d, want 4xx", a.status)
	}
	return nil
}

func (r *conformer) checkHugeSubmit() error {
	var b bytes.Buffer
	b.WriteString(`{"path": "/", "position": "p", "action": "` + unknownAction + `", "values": {"big": "`)
	b.Write(bytes.Repeat([]byte("x"), 4<<20))
	b.WriteString(`"}}`)
	a, err := r.do("POST", "/submit", b.Bytes())
	if err != nil {
		return err
	}
	if a.status == 200 {
		if err := r.refusedWithoutError(a); err != nil {
			return err
		}
		return warnf("a 4 MiB submit body is read; limit the body size")
	}
	return r.refusedWithoutError(a)
}

func (r *conformer) checkLongWidePath() error {
	p := "/" + echoMarker + "/" + strings.Repeat("\u00e9", 1100)
	p = p[:halyard.MaxPath+1]
	a, err := r.do("GET", "/page?"+query(p, "", ""), nil)
	if err != nil {
		return err
	}
	return r.wantInvalid(a, http.StatusBadRequest)
}

// chunkedReader hides the length of a body, so the client sends it chunked.
type chunkedReader struct{ r *bytes.Reader }

func (c chunkedReader) Read(p []byte) (int, error) { return c.r.Read(p) }

func (r *conformer) checkChunkedSubmit() error {
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", r.base+"/submit", chunkedReader{bytes.NewReader(r.unknownSubmit())})
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	r.auth(req)
	res, err := r.hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	return (&answer{status: res.StatusCode, header: res.Header, body: b}).json(r.schemas, 200, "outcome", nil)
}

func (r *conformer) checkTrailingData() error {
	for _, tail := range []string{`{"path": "/"}`, " junk"} {
		a, err := r.do("POST", "/submit", append(r.unknownSubmit(), tail...))
		if err != nil {
			return err
		}
		if err := r.refusedWithoutError(a); err != nil {
			return err
		}
		if a.status == 200 {
			return warnf("a body with %q after the JSON value is read; parsers that disagree on it let requests past a filter", tail)
		}
	}
	return nil
}

func (r *conformer) oddStacks() []bodyCase {
	base := r.unknownSubmit()
	sub := string(base[:len(base)-1]) + `, "stack": `
	entries := make([]string, 10000)
	for i := range entries {
		entries[i] = fmt.Sprintf(`{"path": "/s/%d", "intent": "drill"}`, i)
	}
	return []bodyCase{
		{"a stack that is not a list", []byte(sub + `"x"}`)},
		{"stack entries of the wrong type", []byte(sub + `[1, null, {"path": 5}]}`)},
		{"a stack entry with an unknown intent", []byte(sub + `[{"path": "/", "intent": "halyard-conform-future"}]}`)},
		{"a stack of 10000 entries", []byte(sub + "[" + strings.Join(entries, ",") + "]}")},
	}
}

// checkOddStack: the server ignores a stack it cannot use (spec 10.1), so
// the submit is answered as usual.
func (r *conformer) checkOddStack(body []byte) error {
	a, err := r.do("POST", "/submit", body)
	if err != nil {
		return err
	}
	switch {
	case a.status >= 500:
		return fmt.Errorf("status %d", a.status)
	case a.status != 200:
		return fmt.Errorf("status %d, want 200: a stack the server cannot use is ignored (spec 10.1)", a.status)
	}
	return a.json(r.schemas, 200, "outcome", nil)
}

func wrongMethods() []queryCase {
	return []queryCase{
		{"GET", "/submit"},
		{"POST", "/page"},
		{"PUT", "/stream"},
		{"DELETE", "/shell"},
		{"PATCH", "/catalog"},
	}
}

func (r *conformer) checkWrongMethod(method, rel string) error {
	a, err := r.raw(method, rel, http.Header{"Content-Type": {"application/json"}}, []byte("{}"))
	if err != nil {
		return err
	}
	if a.status >= 500 {
		return fmt.Errorf("status %d", a.status)
	}
	return nil
}

func (r *conformer) checkUnknownMember() error {
	var m map[string]any
	_ = json.Unmarshal(r.unknownSubmit(), &m)
	m["halyard-conform-future"] = map[string]any{"x": []any{1, "two"}}
	b, _ := json.Marshal(m)
	a, err := r.do("POST", "/submit", b)
	if err != nil {
		return err
	}
	if a.status >= 500 {
		return fmt.Errorf("status %d", a.status)
	}
	// Spec 14 makes clients ignore unknown members; the server side is not
	// written down, so a refusal is a warning.
	var o halyard.Outcome
	if err := a.json(r.schemas, 200, "outcome", &o); err != nil {
		return warnf("a newer client's extra member is refused: %v", err)
	}
	if !slices.ContainsFunc(o.Refused, func(p halyard.Problem) bool { return p.Code == halyard.CodeUnknownAction }) {
		return warnf("refused %v, want unknown_action", o.Refused)
	}
	return nil
}

// --- garbage in queries ---

type queryCase struct{ name, query string }

func garbageQueries() []queryCase {
	q := func(path, position string) string {
		v := url.Values{"path": {path}}
		if position != "" {
			v.Set("position", position)
		}
		return v.Encode()
	}
	return []queryCase{
		{"path with NUL", q("/a\x00b", "")},
		{"path with invalid UTF-8", "path=%2F%FF%FE"},
		{"path with CR LF", q("/a\r\nSet-Cookie: halyard-conform=1", "")},
		{"path with dot segments", q("/../../../etc/passwd", "")},
		{"path to another origin", q("//evil.example/x", "")},
		{"empty path", "path="},
		{"no path", ""},
		{"bad percent escape", "path=%2Fa%ZZ"},
		{"position of 32 KiB", q("/", strings.Repeat("p", 32<<10))},
		{"two paths", "path=%2Fa&path=%2Fb"},
	}
}

func (r *conformer) checkGarbageQuery(endpoint, q string) error {
	if endpoint == "stream" {
		s, err := r.openStreamRel("/stream?"+q, nil)
		if err != nil {
			return err
		}
		defer s.close()
		if s.res.StatusCode >= 500 {
			return fmt.Errorf("status %d", s.res.StatusCode)
		}
		return nil
	}
	a, err := r.do("GET", "/page?"+q, nil)
	if err != nil {
		return err
	}
	switch {
	case a.status >= 500:
		return fmt.Errorf("status %d", a.status)
	case a.status == 200:
		return a.json(r.schemas, 200, "page", nil)
	}
	return nil
}

func (r *conformer) checkAlive() error {
	a, err := r.do("GET", "/shell", nil)
	if err != nil {
		return err
	}
	return a.json(r.schemas, 200, "shell", nil)
}

// --- streams ---

func (r *conformer) checkStalePosition() error {
	path, err := r.livePath()
	if err != nil {
		return err
	}
	s, err := r.openStream(path, "halyard-conform-stale-position")
	if err != nil {
		return err
	}
	defer s.close()
	if s.res.StatusCode == http.StatusNoContent {
		return skip(path + " is static (204)")
	}
	if err := s.frames(); err != nil {
		return err
	}
	f, err := s.frame()
	if err != nil {
		return err
	}
	if f.Page == nil && !f.Reload {
		return errors.New("first frame is neither a page frame nor a reload frame")
	}
	return nil
}

func (r *conformer) checkGzipStream() error {
	path, err := r.livePath()
	if err != nil {
		return err
	}
	s, err := r.openStreamRel("/stream?"+query(path, "", ""), http.Header{"Accept-Encoding": {"gzip"}})
	if err != nil {
		return err
	}
	defer s.close()
	if s.res.StatusCode == http.StatusNoContent {
		return skip(path + " is static (204)")
	}
	if err := s.frames(); err != nil {
		return err
	}
	if _, err := s.frame(); err != nil {
		return fmt.Errorf("content encoding %q: %v", s.res.Header.Get("Content-Encoding"), err)
	}
	return nil
}

// --- caps never change the data (spec 15) ---

func blockIDs(p *halyard.Page) []string {
	ids := make([]string, len(p.Blocks))
	for i, b := range p.Blocks {
		ids[i] = b.ID
	}
	sort.Strings(ids)
	return ids
}

func (r *conformer) checkSameBlocks() error {
	path, err := r.livePath()
	if err != nil {
		return err
	}
	if r.catalog == nil {
		return skip("no catalog")
	}
	var names []string
	for _, t := range r.catalog.Types() {
		names = append(names, t.Name)
	}
	all := strings.Join(append(names, halyard.EditCap, halyard.NavCap), ",")
	if len(names) > 250 || len(all) > 4096 {
		return skip("too many types for one caps value")
	}
	// A live page may change between the two requests; try twice.
	var diff error
	for range 2 {
		a, err := r.getPage(path, "")
		if err != nil {
			return err
		}
		b, err := r.getPage(path, all)
		if err != nil {
			return err
		}
		if slices.Equal(blockIDs(a), blockIDs(b)) {
			return nil
		}
		diff = fmt.Errorf("%d blocks without caps, %d with every type", len(a.Blocks), len(b.Blocks))
	}
	return diff
}

func (r *conformer) checkStableDocs() error {
	for _, rel := range []string{"/catalog", "/manifests"} {
		a, err := r.do("GET", rel, nil)
		if err != nil {
			return err
		}
		b, err := r.do("GET", rel, nil)
		if err != nil {
			return err
		}
		if !sameJSON(a.body, b.body) {
			return fmt.Errorf("%s changed between two requests", rel)
		}
		if r.token == "" {
			continue
		}
		saved := r.token
		r.token = ""
		c, err := r.do("GET", rel, nil)
		r.token = saved
		if err != nil {
			return err
		}
		if c.status == 200 && !sameJSON(a.body, c.body) {
			return fmt.Errorf("%s differs without the token", rel)
		}
	}
	return nil
}

func sameJSON(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	xb, _ := json.Marshal(x)
	yb, _ := json.Marshal(y)
	return bytes.Equal(xb, yb)
}

// --- headers ---

func (r *conformer) checkCORS() error {
	path, err := r.livePath()
	if err != nil {
		return err
	}
	type req struct {
		method, rel string
		hdr         http.Header
	}
	var reqs []req
	for _, origin := range []string{evilOrigin, "null"} {
		reqs = append(reqs,
			req{"OPTIONS", "/submit", http.Header{
				"Origin":                         {origin},
				"Access-Control-Request-Method":  {"POST"},
				"Access-Control-Request-Headers": {"content-type, authorization"},
			}},
			req{"GET", "/page?" + query(path, "", ""), http.Header{"Origin": {origin}}},
			req{"POST", "/submit", http.Header{"Origin": {origin}, "Content-Type": {"application/json"}}},
		)
	}
	wildcard := false
	for _, q := range reqs {
		var body []byte
		if q.method == "POST" {
			body = r.unknownSubmit()
		}
		a, err := r.raw(q.method, q.rel, q.hdr, body)
		if err != nil {
			return err
		}
		allow := a.header.Get("Access-Control-Allow-Origin")
		creds := strings.EqualFold(a.header.Get("Access-Control-Allow-Credentials"), "true")
		if creds && allow == q.hdr.Get("Origin") {
			return fmt.Errorf("%s %s from Origin %s allows credentials for that origin", q.method, q.rel, q.hdr.Get("Origin"))
		}
		wildcard = wildcard || creds && allow == "*"
	}
	if wildcard {
		return warnf("Access-Control-Allow-Origin * with credentials; browsers refuse it, but it shows a CORS policy that trusts every origin")
	}
	return nil
}

func privateCache(h http.Header) bool {
	cc := strings.ToLower(strings.Join(h.Values("Cache-Control"), ","))
	return strings.Contains(cc, "no-store") || strings.Contains(cc, "private")
}

func (r *conformer) checkCacheHeaders() error {
	path, err := r.livePath()
	if err != nil {
		return err
	}
	var missing []string
	for _, rel := range []string{"/shell", "/page?" + query(path, "", "")} {
		a, err := r.do("GET", rel, nil)
		if err != nil {
			return err
		}
		if !privateCache(a.header) {
			missing = append(missing, strings.SplitN(rel, "?", 2)[0])
		}
	}
	a, err := r.do("POST", "/submit", r.unknownSubmit())
	if err != nil {
		return err
	}
	if !privateCache(a.header) {
		missing = append(missing, "/submit")
	}
	s, err := r.openStream(path, "")
	if err != nil {
		return err
	}
	s.close()
	if s.res.StatusCode == 200 && !privateCache(s.res.Header) {
		missing = append(missing, "/stream")
	}
	if len(missing) > 0 {
		return warnf("no Cache-Control with no-store or private on %s; a shared cache may serve one user's page to another", strings.Join(missing, ", "))
	}
	return nil
}

// --- load ---

func percentile(ds []time.Duration, p float64) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	s := slices.Clone(ds)
	slices.Sort(s)
	return s[min(len(s)-1, int(float64(len(s))*p))]
}

// parallel runs fn n times at once and returns the durations and the first
// error.
func parallel(n int, fn func(i int) error) ([]time.Duration, error) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	var first error
	ds := make([]time.Duration, 0, n)
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			t := time.Now()
			err := fn(i)
			d := time.Since(t)
			mu.Lock()
			defer mu.Unlock()
			ds = append(ds, d)
			if err != nil && first == nil {
				first = err
			}
		}()
	}
	close(start)
	wg.Wait()
	return ds, first
}

func (r *conformer) latency(what string, ds []time.Duration) error {
	p50, p95 := percentile(ds, 0.5), percentile(ds, 0.95)
	fmt.Fprintf(r.out, "     %s: p50 %v, p95 %v\n", what, p50.Round(time.Millisecond), p95.Round(time.Millisecond))
	if p95 > r.budget {
		return warnf("p95 %v is over the budget of %v", p95.Round(time.Millisecond), r.budget)
	}
	return nil
}

func (r *conformer) checkParallelPages() error {
	path, err := r.livePath()
	if err != nil {
		return err
	}
	ds, err := parallel(32*r.load, func(int) error {
		_, err := r.getPage(path, "")
		return err
	})
	if err != nil {
		return err
	}
	return r.latency("page", ds)
}

func (r *conformer) checkParallelStreams() error {
	path, err := r.livePath()
	if err != nil {
		return err
	}
	static := false
	var mu sync.Mutex
	ds, err := parallel(16*r.load, func(int) error {
		s, err := r.openStream(path, "")
		if err != nil {
			return err
		}
		defer s.close()
		if s.res.StatusCode == http.StatusNoContent {
			mu.Lock()
			static = true
			mu.Unlock()
			return nil
		}
		if err := s.frames(); err != nil {
			return err
		}
		_, err = s.frame()
		return err
	})
	switch {
	case err != nil:
		return err
	case static:
		return skip(path + " is static (204)")
	}
	return r.latency("first frame", ds)
}

// checkDroppedStreams opens many streams, drops them without reading, and
// checks that the server still serves streams and pages.
func (r *conformer) checkDroppedStreams() error {
	path, err := r.livePath()
	if err != nil {
		return err
	}
	var mu sync.Mutex
	var open []*stream
	_, err = parallel(64*r.load, func(int) error {
		s, err := r.openStream(path, "")
		if err != nil {
			return err
		}
		mu.Lock()
		open = append(open, s)
		mu.Unlock()
		return nil
	})
	for _, s := range open {
		s.close()
	}
	if err != nil {
		return err
	}
	if err := r.checkAlive(); err != nil {
		return fmt.Errorf("after the drop: %v", err)
	}
	s, err := r.openStream(path, "")
	if err != nil {
		return fmt.Errorf("after the drop: %v", err)
	}
	defer s.close()
	if s.res.StatusCode == http.StatusNoContent {
		return nil
	}
	if err := s.frames(); err != nil {
		return fmt.Errorf("after the drop: %v", err)
	}
	if _, err := s.frame(); err != nil {
		return fmt.Errorf("after the drop: %v", err)
	}
	return nil
}

// --- server errors ---

// internals are signs of a stack trace or exception text in a body.
var internals = []string{
	"goroutine ", "panic:", "runtime error", "traceback (most recent call last)",
	"exception", "stacktrace", "stack trace", "\tat ", "** (", ".go:", ".ex:", ".exs:",
	".py\"", ".java:", ".rb:", ".js:", "node_modules",
}

func leaksInternals(body []byte) string {
	lower := bytes.ToLower(body)
	for _, s := range internals {
		if bytes.Contains(lower, []byte(s)) {
			return s
		}
	}
	return ""
}

func (r *conformer) checkLeaks() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.leaks) > 0 {
		return warnf("%s", strings.Join(r.leaks, "; "))
	}
	return nil
}
