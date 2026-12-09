package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/server"
)

// fixture is the conformance fixture provider (README, "Conformance").
type fixture struct {
	race, gone atomic.Int64

	mu     sync.Mutex
	counts map[string]int // by path: each run has its own counter
	grows  map[string]int // by path: each run has its own grow page
}

// fixtureMenu is the menu page of the test fixture's shell.
const fixtureMenu = "/conform/menu"

func fixturePage(path, position, text string) *halyard.Page {
	return &halyard.Page{
		Halyard: halyard.Version, Path: path, Title: "Fixture", Position: position,
		Blocks: []halyard.Block{{ID: "b", Type: "halyard.entry@1", Label: "Fixture", Props: halyard.Props{"text": text}}},
	}
}

func counterPage(path string, n int) *halyard.Page {
	c := strconv.Itoa(n)
	return &halyard.Page{
		Halyard: halyard.Version, Path: path, Title: "Counter", Position: c,
		Blocks: []halyard.Block{{ID: "n", Type: "halyard.entry@1", Label: "Counter", Class: "counter",
			Props: halyard.Props{"fields": []any{map[string]any{"field": "count", "label": "Count", "value": c}}},
			V:     map[string]string{"count": c}},
			{ID: "locked", Type: "halyard.entry@1", Label: "Locked", V: map[string]string{"count": c}}},
		Actions: []halyard.Action{{ID: "bump", Kind: halyard.KindSubmit, Label: "Bump", Scope: halyard.Scope{Level: halyard.LevelBlock},
			Touches: []string{"count"}}},
		Classes: map[string]halyard.Class{"counter": {Actions: []string{"bump"}}},
	}
}

func bigPage() *halyard.Page {
	p := &halyard.Page{Halyard: halyard.Version, Path: fixtureBig, Title: "Big", Position: "1"}
	for i := range 10000 {
		p.Blocks = append(p.Blocks, halyard.Block{ID: fmt.Sprint("b", i), Type: "halyard.entry@1",
			Label: fmt.Sprint("Item ", i), Props: halyard.Props{"text": fmt.Sprint("Text ", i)}})
	}
	for j := range 100 {
		p.Markup = append(p.Markup, halyard.Markup{ID: fmt.Sprint("s", j), Kind: "halyard.section@1",
			Label: fmt.Sprint("Section ", j), Start: fmt.Sprint("b", j*100), End: fmt.Sprint("b", j*100+99)})
	}
	return p
}

func weirdPage() *halyard.Page {
	p := &halyard.Page{Halyard: halyard.Version, Path: fixtureWeird, Title: "Weird", Position: "1"}
	for _, w := range weirdLabels {
		p.Blocks = append(p.Blocks, halyard.Block{ID: w.ID, Type: "halyard.entry@1", Label: w.Label,
			Props: halyard.Props{"text": w.Label}})
	}
	return p
}

func growPage(path string, n int) *halyard.Page {
	p := &halyard.Page{Halyard: halyard.Version, Path: path, Title: "Grow", Position: fmt.Sprint(n)}
	for i := range growBase + n {
		p.Blocks = append(p.Blocks, halyard.Block{ID: fmt.Sprint("g", i), Type: "halyard.entry@1", Label: fmt.Sprint("Item ", i)})
	}
	p.Markup = []halyard.Markup{{ID: "all", Kind: "halyard.section@1", Label: "All", Start: "g0", End: fmt.Sprint("g", growBase+n-1)}}
	return p
}

func navPage() *halyard.Page {
	p := fixturePage(fixtureNav, "1", "")
	page := halyard.Scope{Level: halyard.LevelPage}
	p.Actions = []halyard.Action{
		{ID: "finish", Kind: halyard.KindSubmit, Label: "Finish", Scope: page},
		{ID: "close", Kind: halyard.KindDismiss, Label: "Close", Scope: page},
		{ID: "back", Kind: halyard.KindDismiss, Label: "Back", Scope: page, Until: fixtureLive},
	}
	return p
}

// menuPage is the fixture's menu page (spec 10.6): an entry per page.
func menuPage() *halyard.Page {
	p := fixturePage(fixtureMenu, "1", "")
	p.Blocks = []halyard.Block{{ID: "live", Type: "halyard.entry@1", Label: "Live"}, {ID: "static", Type: "halyard.entry@1", Label: "Static"}}
	p.Markup = nil
	p.Actions = []halyard.Action{{ID: "go", Kind: halyard.KindOpen, Label: "Open", To: "/conform/{id}", Scope: halyard.Scope{Level: halyard.LevelBlock}}}
	return p
}

// under reports whether path is prefix or a path below it.
func under(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

func (f *fixture) Shell(context.Context) (*halyard.Shell, error) {
	return &halyard.Shell{Halyard: halyard.Version, Title: "Fixture", Home: fixtureLive, Search: fixtureEcho + "/search",
		Menu: fixtureMenu}, nil
}

func (f *fixture) Page(_ context.Context, path string, _ manifest.Caps) (*halyard.Page, error) {
	switch path {
	case fixtureLive, fixtureStatic:
		return fixturePage(path, "1", ""), nil
	case fixtureForbidden:
		return nil, server.ErrForbidden
	case fixtureReload:
		return nil, server.ErrReload
	case fixtureRace:
		n := f.race.Add(1)
		return fixturePage(path, fmt.Sprint(n), fmt.Sprint("build ", n)), nil
	case fixtureGone:
		if n := f.gone.Add(1); n%2 == 1 {
			return fixturePage(path, fmt.Sprint(n), ""), nil
		}
	case fixtureNav:
		return navPage(), nil
	case fixtureMenu:
		return menuPage(), nil
	case fixtureBig:
		return bigPage(), nil
	case fixtureWeird:
		return weirdPage(), nil
	case fixtureBroken:
		return nil, errors.New("halyard-conform internal failure\ngoroutine 1 [running]:\nmain.page()\n\t/srv/app/page.go:42")
	}
	if under(path, fixtureCounter) {
		f.mu.Lock()
		defer f.mu.Unlock()
		return counterPage(path, f.counts[path]), nil
	}
	if under(path, fixtureGrow) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.grows == nil {
			f.grows = map[string]int{}
		}
		f.grows[path]++
		return growPage(path, f.grows[path]), nil
	}
	if under(path, fixtureEcho) {
		return fixturePage(path, "1", ""), nil
	}
	return nil, server.ErrNotFound
}

func (f *fixture) Topics(_ context.Context, path string) ([]string, error) {
	if path == fixtureStatic || under(path, fixtureEcho) {
		return nil, server.ErrStatic
	}
	return nil, nil
}

func (f *fixture) Submit(ctx context.Context, s *halyard.Submit, caps manifest.Caps) (*halyard.Outcome, error) {
	if under(s.Path, fixtureCounter) {
		return f.bump(s), nil
	}
	p, err := f.Page(ctx, s.Path, caps)
	if err != nil {
		return nil, err
	}
	if _, prob := server.Check(p, s); prob != nil {
		return &halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{*prob}}, nil
	}
	if s.Path == fixtureNav {
		return &halyard.Outcome{Outcome: halyard.Stored, To: fixtureLive, Intent: halyard.IntentTask, Dismiss: true}, nil
	}
	return &halyard.Outcome{Outcome: halyard.Stored}, nil
}

// bump compares the token and adds one in the same step (spec 7.1).
func (f *fixture) bump(s *halyard.Submit) *halyard.Outcome {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := counterPage(s.Path, f.counts[s.Path])
	refuse := func(ps []halyard.Problem) *halyard.Outcome {
		return &halyard.Outcome{Outcome: halyard.Refused, Refused: ps}
	}
	a, prob := server.Check(p, s)
	if prob != nil {
		return refuse([]halyard.Problem{*prob})
	}
	if ps := server.RequirePreconditions(p, a, s); ps != nil {
		return refuse(ps)
	}
	if ps := server.CheckPreconditions(p, s); ps != nil {
		return refuse(ps)
	}
	if f.counts == nil {
		f.counts = map[string]int{}
	}
	f.counts[s.Path]++
	return &halyard.Outcome{Outcome: halyard.Stored}
}

func fixtureServer(t *testing.T, wrap func(http.Handler) http.Handler) string {
	t.Helper()
	return fixtureServerWith(t, server.Options{Hub: &server.Hub{}}, wrap)
}

func fixtureServerWith(t *testing.T, o server.Options, wrap func(http.Handler) http.Handler) string {
	t.Helper()
	o.Heartbeat, o.Validate = 50*time.Millisecond, true
	h, err := server.Handler(&fixture{}, o)
	if err != nil {
		t.Fatal(err)
	}
	if wrap != nil {
		h = wrap(h)
	}
	mux := http.NewServeMux()
	mux.Handle("/halyard/", http.StripPrefix("/halyard", h))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL + "/halyard"
}

func TestConformGoServer(t *testing.T) {
	base := fixtureServer(t, nil)
	var out, errOut bytes.Buffer
	code := run([]string{"conform", "-fixture", "-load", "1", "-strict", "-timeout", "2s", base}, &out, &errOut)
	if code != 0 || strings.Contains(out.String(), "\nskip ") {
		t.Fatalf("code %d\n%s%s", code, out.String(), errOut.String())
	}
	t.Log(out.String())
}

func TestConformWithoutFixture(t *testing.T) {
	base := fixtureServer(t, nil)
	var out, errOut bytes.Buffer
	if code := run([]string{"conform", base + "/"}, &out, &errOut); code != 0 {
		t.Fatalf("code %d\n%s%s", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "skip fixture checks") {
		t.Fatalf("fixture checks not skipped:\n%s", out.String())
	}
}

// TestConformFails checks that the runner catches broken servers.
func TestConformFails(t *testing.T) {
	cases := []struct {
		name string
		wrap func(http.Handler) http.Handler
		want string
	}{
		{"echoes caps", func(h http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if c := r.URL.Query().Get("caps"); strings.Contains(c, "@0") {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(400)
					fmt.Fprintf(w, `{"code": "invalid", "detail": "bad caps %s"}`, c)
					return
				}
				h.ServeHTTP(w, r)
			})
		}, "FAIL caps major zero: page gives 400: the answer echoes the caps value"},
		{"wrong content type", func(h http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/shell" {
					w.Header().Set("Content-Type", "text/plain")
					w.Write([]byte(`{"halyard": "2.0", "title": "x"}`))
					return
				}
				h.ServeHTTP(w, r)
			})
		}, "FAIL shell: content type"},
		{"bad shell", func(h http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/shell" {
					w.Header().Set("Content-Type", "application/json")
					w.Write([]byte(`{"halyard": "2.0", "menu": 1}`))
					return
				}
				h.ServeHTTP(w, r)
			})
		}, `/: missing "title"`},
		{"bad search", on(func(r *http.Request) bool { return r.URL.Path == "/shell" }, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"halyard": "2.1", "title": "x", "search": "//evil.example/s"}`))
		}), `FAIL page: shell search: search "//evil.example/s" breaks the path rules`},
		{"search with q", on(func(r *http.Request) bool { return r.URL.Path == "/shell" }, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"halyard": "2.1", "title": "x", "search": "/s?q=x"}`))
		}), `already has the query key q`},
		{"no recheck", func(h http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/stream" && r.URL.Query().Get("path") == fixtureRace {
					w.Header().Set("Content-Type", "text/event-stream")
					w.Write([]byte("event: frame\ndata: {\"position\": \"1\", \"page\": {\"halyard\": \"2.0\", \"path\": \"/conform/race\", \"title\": \"x\", \"position\": \"1\", \"blocks\": []}}\n\n"))
					w.(http.Flusher).Flush()
					<-r.Context().Done()
					return
				}
				h.ServeHTTP(w, r)
			})
		}, "FAIL fixture: change during stream open: change during open lost: nothing within"},
	}
	cases = append(cases, brokenServers()...)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			base := fixtureServer(t, tc.wrap)
			var out, errOut bytes.Buffer
			code := run([]string{"conform", "-fixture", "-timeout", "500ms", base}, &out, &errOut)
			if code != 1 || !strings.Contains(out.String(), tc.want) {
				t.Fatalf("code %d, want a line %q\n%s", code, tc.want, out.String())
			}
		})
	}
}

// on wraps h: requests that match get fn, the rest go to h.
func on(match func(*http.Request) bool, fn http.HandlerFunc) func(http.Handler) http.Handler {
	return func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if match(r) {
				fn(w, r)
				return
			}
			h.ServeHTTP(w, r)
		})
	}
}

// rewrite wraps h and changes each request with fn first.
func rewrite(fn func(*http.Request)) func(http.Handler) http.Handler {
	return func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fn(r)
			h.ServeHTTP(w, r)
		})
	}
}

func addCap(r *http.Request, c string) {
	q := r.URL.Query()
	if q.Get("caps") == "" {
		q.Set("caps", c)
	} else {
		q.Set("caps", q.Get("caps")+","+c)
	}
	r.URL.RawQuery = q.Encode()
}

// brokenServers each break one rule the new checks cover.
func brokenServers() []struct {
	name string
	wrap func(http.Handler) http.Handler
	want string
} {
	isSubmit := func(r *http.Request) bool { return r.URL.Path == "/submit" }
	bodyHas := func(r *http.Request, sub string) bool {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		return bytes.Contains(b, []byte(sub))
	}
	return []struct {
		name string
		wrap func(http.Handler) http.Handler
		want string
	}{
		{"500 for bad JSON", on(func(r *http.Request) bool { return isSubmit(r) && bodyHas(r, "hello") }, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(500)
		}), "FAIL submit that is not JSON: refused without a server error: status 500"},
		{"takes text/plain", rewrite(func(r *http.Request) {
			if r.Header.Get("Content-Type") == "text/plain" {
				r.Header.Set("Content-Type", "application/json")
			}
		}), "FAIL submit as text/plain gives 415"},
		{"prefix media type", rewrite(func(r *http.Request) {
			if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				r.Header.Set("Content-Type", "application/json")
			}
		}), "FAIL submit as application/json-seq gives 415"},
		{"echoes a long path", on(func(r *http.Request) bool {
			return r.URL.Path == "/page" && len(r.URL.Query().Get("path")) > 2048
		}, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			fmt.Fprintf(w, `{"code": "invalid", "detail": %q}`, r.URL.Query().Get("path"))
		}), "FAIL path: 2049 bytes on page gives 400 without echo: the answer echoes the value"},
		{"counts characters", on(func(r *http.Request) bool {
			return r.URL.Path == "/page" && len(r.URL.Query().Get("path")) > 2048
		}, func(w http.ResponseWriter, r *http.Request) {
			r2 := r.Clone(r.Context())
			if utf8.RuneCountInString(r.URL.Query().Get("path")) <= 2048 {
				q := r2.URL.Query()
				q.Set("path", fixtureLive)
				r2.URL.RawQuery = q.Encode()
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(404)
			fmt.Fprint(w, `{"code": "not_found"}`)
		}), "FAIL path: 2049 bytes of two-byte characters gives 400"},
		{"decodes twice", rewrite(func(r *http.Request) {
			if r.URL.Path != "/page" {
				return
			}
			q := r.URL.Query()
			if p, err := url.PathUnescape(q.Get("path")); err == nil {
				q.Set("path", p)
				r.URL.RawQuery = q.Encode()
			}
		}), "FAIL fixture: paths reach the page decoded once"},
		{"reflects the origin", func(h http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if o := r.Header.Get("Origin"); o != "" {
					w.Header().Set("Access-Control-Allow-Origin", o)
					w.Header().Set("Access-Control-Allow-Credentials", "true")
				}
				h.ServeHTTP(w, r)
			})
		}, "FAIL cors: no credentialed access for other origins"},
		{"nav members without nav@1", rewrite(func(r *http.Request) {
			if isSubmit(r) {
				addCap(r, "nav@1")
			}
		}), "FAIL fixture: no navigation members in outcomes without nav@1"},
		{"nav actions without nav@1", rewrite(func(r *http.Request) {
			if r.URL.Path == "/page" && r.URL.Query().Get("path") == fixtureNav {
				addCap(r, "nav@1")
			}
		}), "FAIL fixture: navigation fallback for actions without nav@1"},
		{"edit frames without edit@1", rewrite(func(r *http.Request) {
			if r.URL.Path == "/stream" {
				addCap(r, "edit@1")
			}
		}), "FAIL fixture: no edit frames without edit@1"},
		{"refuses a stack it cannot use", on(func(r *http.Request) bool { return isSubmit(r) && bodyHas(r, `"stack": "x"`) }, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			fmt.Fprint(w, `{"code": "invalid"}`)
		}), "FAIL submit with a stack that is not a list: answered"},
		{"position is a lock", on(func(r *http.Request) bool { return isSubmit(r) && bodyHas(r, "halyard-conform-old-position") }, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"outcome": "refused", "refused": [{"code": "stale"}]}`)
		}), "FAIL fixture: old position with the current token is stored"},
		{"no recheck of an extra precondition", rewrite(func(r *http.Request) {
			if isSubmit(r) && bodyHas(r, `"ghost":"1"`) {
				b, _ := io.ReadAll(r.Body)
				b = bytes.Replace(b, []byte(`,"ghost":"1"`), nil, 1)
				r.Body = io.NopCloser(bytes.NewReader(b))
				r.ContentLength = int64(len(b))
			}
		}), "FAIL fixture: precondition on a field without a token refused with stale"},
		{"stream buffered under gzip", on(func(r *http.Request) bool {
			return r.URL.Path == "/stream" && r.Header.Get("Accept-Encoding") == "gzip"
		}, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Content-Encoding", "gzip")
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}), "FAIL stream: gzip accepted still sends the first frame"},
	}
}

func TestConformLostWakeUp(t *testing.T) {
	base := fixtureServerWith(t, server.Options{}, nil)
	var out, errOut bytes.Buffer
	run([]string{"conform", "-fixture", "-timeout", "500ms", base}, &out, &errOut)
	if !strings.Contains(out.String(), "FAIL fixture: a stored submit wakes the stream") {
		t.Fatalf("lost wake-up not caught:\n%s", out.String())
	}
}

// TestConformWarns checks that warnings fail the run only with -strict.
func TestConformWarns(t *testing.T) {
	strip := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/page" && r.URL.Query().Get("path") == fixtureBroken {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(500)
				fmt.Fprint(w, `{"code": "unavailable", "detail": "panic: runtime error\ngoroutine 7 [running]"}`)
				return
			}
			h.ServeHTTP(noCache{w}, r)
		})
	}
	base := fixtureServer(t, strip)
	for _, strict := range []bool{false, true} {
		args := []string{"conform", "-fixture", "-timeout", "1s"}
		if strict {
			args = append(args, "-strict")
		}
		var out, errOut bytes.Buffer
		code := run(append(args, base), &out, &errOut)
		for _, want := range []string{"warn cache:", "warn server errors: no internals in the body"} {
			if !strings.Contains(out.String(), want) {
				t.Fatalf("no line %q\n%s", want, out.String())
			}
		}
		if want := map[bool]int{false: 0, true: 1}[strict]; code != want {
			t.Fatalf("strict %v: code %d, want %d\n%s", strict, code, want, out.String())
		}
	}
}

// noCache drops Cache-Control from the answer.
type noCache struct{ http.ResponseWriter }

func (n noCache) WriteHeader(code int) {
	n.ResponseWriter.Header().Del("Cache-Control")
	n.ResponseWriter.WriteHeader(code)
}

func (n noCache) Write(b []byte) (int, error) {
	n.ResponseWriter.Header().Del("Cache-Control")
	return n.ResponseWriter.Write(b)
}

func (n noCache) Flush() { n.ResponseWriter.(http.Flusher).Flush() }

func TestConformUsage(t *testing.T) {
	for _, args := range [][]string{{"conform"}, {"conform", "ftp://x"}, {"conform", "-nope", "http://x"}, {"conform", "http://127.0.0.1:1"}} {
		var out, errOut bytes.Buffer
		if code := run(args, &out, &errOut); code != 2 {
			t.Fatalf("%v: code %d", args, code)
		}
	}
}

func TestSchemaCopies(t *testing.T) {
	copies := map[string]string{
		"halyard.schema.json":  "spec/schema/halyard.schema.json",
		"manifest.schema.json": "spec/schema/manifest.schema.json",
		"conform-weird.json":   "spec/conform/weird.json",
	}
	for name, src := range copies {
		spec, err := os.ReadFile("../../../" + src)
		if err != nil {
			t.Fatal(err)
		}
		local, err := schemaFS.ReadFile("schema/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(spec, local) {
			t.Fatalf("cmd/halyard/schema/%s differs from %s; copy it", name, src)
		}
	}
}

func TestSchemaFrame(t *testing.T) {
	s, err := loadSchemas()
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]bool{
		`{"position": "1", "reload": true}`:                                true,
		`{"position": "1", "gone": {"code": "not_found"}}`:                 true,
		`{"position": "1", "reload": true, "gone": {"code": "not_found"}}`: false,
		`{"position": "1"}`:               false,
		`{"position": 1, "reload": true}`: false,
		`{"position": "1", "patch": {"blocks": [{"id": "a", "type": "B@1"}]}}`: false,
	}
	for doc, ok := range cases {
		v, err := decodeJSON([]byte(doc))
		if err != nil {
			t.Fatal(err)
		}
		if probs := s.validate("frame", v); (len(probs) == 0) != ok {
			t.Errorf("%s: %v", doc, probs)
		}
	}
	// The manifests endpoint reaches manifest.schema.json.
	v, _ := decodeJSON([]byte(`{"manifests": [` + string(manifest.BaselineJSON()) + `]}`))
	if probs := s.validate("manifests", v); len(probs) > 0 {
		t.Fatal(probs)
	}
	v, _ = decodeJSON([]byte(`{"manifests": [{"halyardManifest": 2, "vocabulary": "x"}]}`))
	if probs := s.validate("manifests", v); len(probs) == 0 {
		t.Fatal("bad manifest passed")
	}
}

func TestTerminalSafe(t *testing.T) {
	cases := map[string]string{
		"plain \u00e9 \U0001F469": "plain \u00e9 \U0001F469",
		"a\x1b[2Jb":               "a\\u001b[2Jb",
		"line\nFAIL forged":       "line\\u000aFAIL forged",
		"a\u2028b\u0085c":         "a\\u2028b\\u0085c",
		"rtl\u202eevil":           "rtl\\u202eevil",
		"bad \xff byte":           "bad \\xff byte",
		"kept \uFFFD":             "kept \uFFFD",
	}
	for in, want := range cases {
		if got := terminalSafe(in); got != want {
			t.Errorf("terminalSafe(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestConformEscapesServerText: a server's text in a failure cannot write
// control characters to the terminal.
func TestConformEscapesServerText(t *testing.T) {
	wrap := on(func(r *http.Request) bool { return r.URL.Path == "/submit" }, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"outcome": "refused", "refused": [{"code": "x", "detail": "\u001b[2J\nFAIL forged"}]}`)
	})
	base := fixtureServer(t, wrap)
	var out, errOut bytes.Buffer
	run([]string{"conform", "-timeout", "1s", base}, &out, &errOut)
	if strings.Contains(out.String(), "\x1b") || strings.Contains(out.String(), "\nFAIL forged") {
		t.Fatalf("control characters reached the output:\n%q", out.String())
	}
}

// TestConformNoRedirects: the runner does not follow a redirect, so the
// token cannot be sent to another host.
func TestConformNoRedirects(t *testing.T) {
	var hits atomic.Int64
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	t.Cleanup(other.Close)
	wrap := on(func(r *http.Request) bool { return r.URL.Path == "/page" }, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/page", http.StatusFound)
	})
	base := fixtureServer(t, wrap)
	var out, errOut bytes.Buffer
	if code := run([]string{"conform", "-token", "secret", "-timeout", "1s", base}, &out, &errOut); code != 1 {
		t.Fatalf("code %d, want 1\n%s", code, out.String())
	}
	if hits.Load() != 0 {
		t.Fatalf("the runner followed a redirect %d times", hits.Load())
	}
}

func TestConformTokenOverPlainHTTP(t *testing.T) {
	for _, tc := range []struct {
		base string
		warn bool
	}{
		{"http://192.0.2.1:1", true},
		{"http://127.0.0.1:1", false},
		{"https://192.0.2.1:1", false},
	} {
		var out, errOut bytes.Buffer
		run([]string{"conform", "-token", "secret", "-timeout", "100ms", tc.base}, &out, &errOut)
		if got := strings.Contains(errOut.String(), "plain http"); got != tc.warn {
			t.Errorf("%s: warning %v, want %v\n%s", tc.base, got, tc.warn, errOut.String())
		}
	}
}

// Every bound keyword the schemas use is checked, so none is reported as
// unsupported.
func TestSchemaBounds(t *testing.T) {
	s, err := loadSchemas()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		schema, value string
		ok            bool
	}{
		{`{"maxItems": 2}`, `[1, 2]`, true},
		{`{"maxItems": 2}`, `[1, 2, 3]`, false},
		{`{"maxLength": 2}`, `"ab"`, true},
		{`{"maxLength": 2}`, `"abc"`, false},
		{`{"minimum": 0, "maximum": 1.5}`, `1.5`, true},
		{`{"minimum": 0, "maximum": 1.5}`, `-1`, false},
		{`{"minimum": 0, "maximum": 1.5}`, `2`, false},
		{`{"maximum": 1}`, `1e999999999`, false},
		{`{"minimum": 0}`, `-1e999999999`, false},
		{`{"minProperties": 1}`, `{"a": 1}`, true},
		{`{"minProperties": 1}`, `{}`, false},
	}
	for _, c := range cases {
		schema, _ := decodeJSON([]byte(c.schema))
		v, _ := decodeJSON([]byte(c.value))
		var out []string
		s.check("halyard.schema.json", schema, v, "", &out)
		if (len(out) == 0) != c.ok {
			t.Errorf("%s against %s: %v", c.value, c.schema, out)
		}
	}
	// A manifest with fallbacks, which manifest.schema.json bounds.
	v, _ := decodeJSON([]byte(`{"manifests": [{"halyardManifest": 1, "vocabulary": "x", "blocks": {"a@1": {"fallback": [{"to": "halyard.text@1"}]}}}]}`))
	for _, p := range s.validate("manifests", v) {
		if strings.Contains(p, "not supported") {
			t.Error(p)
		}
	}
}
