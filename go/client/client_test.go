package client_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
	"github.com/vloothuis-lieuwes/halyard/go/domain/frame"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/server"
)

const demoManifest = `{"halyardManifest": 1, "vocabulary": "demo", "blocks": {
  "card@1": {"props": {"owner": {"type": "string", "role": "core"}}}}}`

type fake struct {
	mu     sync.Mutex
	label  string
	pos    int
	auth   string
	deny   bool
	bad    bool
	reload bool
	extra  bool
	caps   []string
}

func (f *fake) Shell(ctx context.Context) (*halyard.Shell, error) {
	return &halyard.Shell{Halyard: halyard.Version, Title: "T", Nav: []halyard.NavItem{{Label: "B", Path: "/b"}}}, nil
}

func (f *fake) Page(ctx context.Context, path string, caps manifest.Caps) (*halyard.Page, error) {
	if path != "/b" {
		return nil, server.ErrNotFound
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deny {
		return nil, server.ErrForbidden
	}
	if f.reload {
		return nil, server.ErrReload
	}
	f.auth = server.Authorization(ctx)
	f.caps = caps.Names()
	return &halyard.Page{
		Halyard: halyard.Version, Path: path, Title: "B", Position: string(rune('a' + f.pos)),
		Blocks:  f.blocks(caps),
		Actions: []halyard.Action{{ID: "rename", Label: "Rename", Scope: halyard.Scope{Level: halyard.LevelBlock}, Kind: halyard.KindSubmit}},
		Classes: map[string]halyard.Class{"c": {Actions: []string{"rename"}}},
	}, nil
}

func (f *fake) blocks(caps manifest.Caps) []halyard.Block {
	out := []halyard.Block{f.block(caps)}
	if f.extra {
		out = append(out, halyard.Block{ID: "B", Type: "halyard.entry@1", Label: "extra"})
	}
	return out
}

func (f *fake) block(caps manifest.Caps) halyard.Block {
	b := halyard.Block{ID: "A", Type: "halyard.entry@1", Label: f.label, Class: "c"}
	switch {
	case f.bad:
		b.Props = halyard.Props{"text": 3}
	case caps.Has("demo.card@1"):
		b.Type, b.Props = "demo.card@1", halyard.Props{"owner": "ann"}
	}
	return b
}

func (f *fake) Submit(ctx context.Context, s *halyard.Submit, caps manifest.Caps) (*halyard.Outcome, error) {
	p, _ := f.Page(ctx, s.Path, caps)
	if _, prob := server.Check(p, s); prob != nil {
		return &halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{*prob}}, nil
	}
	f.mu.Lock()
	f.label, _ = s.Values["label"].(string)
	f.pos++
	f.mu.Unlock()
	return &halyard.Outcome{Outcome: halyard.Stored}, nil
}

func start(t *testing.T, f *fake, o server.Options) (*client.Client, context.Context) {
	t.Helper()
	h, err := server.Handler(f, o)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := client.New(srv.URL, nil, "tok")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return c, ctx
}

func demoCatalog(t *testing.T) *manifest.Catalog {
	t.Helper()
	m, err := manifest.Parse([]byte(demoManifest))
	if err != nil {
		t.Fatal(err)
	}
	cat, err := manifest.NewCatalog(m)
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

func TestRoundTrip(t *testing.T) {
	f := &fake{label: "one"}
	hub := &server.Hub{}
	c, ctx := start(t, f, server.Options{Hub: hub, Validate: true})

	if _, err := c.Page(ctx, "/nope"); err == nil {
		t.Fatal("want 404")
	}
	p, err := c.Page(ctx, "/b")
	if err != nil || p.Blocks[0].Label != "one" {
		t.Fatalf("page: %v %+v", err, p)
	}
	if f.auth != "Bearer tok" {
		t.Fatalf("token not forwarded: %q", f.auth)
	}

	frames := make(chan *halyard.Frame, 4)
	go func() {
		_ = c.Stream(ctx, "/b", p.Position, func(fr *halyard.Frame) error { frames <- fr; return nil })
	}()
	time.Sleep(100 * time.Millisecond)

	out, err := c.Submit(ctx, &halyard.Submit{Path: "/b", Position: p.Position, Action: "nope", Subject: "A"})
	if err != nil || out.Outcome != halyard.Refused || out.Refused[0].Code != halyard.CodeUnknownAction || out.Frame != nil {
		t.Fatalf("unknown action: %v %+v", err, out)
	}
	out, err = c.Submit(ctx, &halyard.Submit{Path: "/b", Position: p.Position, Action: "rename", Subject: "A", Values: map[string]any{"label": "two"}})
	if err != nil || out.Outcome != halyard.Stored || out.Frame == nil || out.Frame.Page == nil {
		t.Fatalf("submit: %v %+v", err, out)
	}
	select {
	case fr := <-frames:
		np, err := frame.ApplyFrame(p, fr)
		if err != nil || np.Blocks[0].Label != "two" {
			t.Fatalf("frame: %v %+v", err, fr)
		}
	case <-ctx.Done():
		t.Fatal("no frame")
	}
}

func TestStreamEndsWithGone(t *testing.T) {
	f := &fake{label: "one"}
	hub := &server.Hub{}
	c, ctx := start(t, f, server.Options{Hub: hub})
	p, err := c.Page(ctx, "/b")
	if err != nil {
		t.Fatal(err)
	}
	var got []*halyard.Frame
	done := make(chan error, 1)
	go func() {
		done <- c.Stream(ctx, "/b", p.Position, func(fr *halyard.Frame) error { got = append(got, fr); return nil })
	}()
	time.Sleep(100 * time.Millisecond)
	f.mu.Lock()
	f.deny = true
	f.mu.Unlock()
	hub.Notify()
	if err := <-done; err != nil {
		t.Fatalf("stream: %v", err)
	}
	if len(got) != 1 || got[0].Gone == nil || got[0].Gone.Code != halyard.CodeForbidden {
		t.Fatalf("want one gone frame, got %+v", got)
	}
	if _, err := c.Page(ctx, "/b"); err == nil {
		t.Fatal("want 403")
	}
}

func TestCapsChooseTypes(t *testing.T) {
	f := &fake{label: "one"}
	c, ctx := start(t, f, server.Options{Catalog: demoCatalog(t), Validate: true})
	base, err := c.Page(ctx, "/b")
	if err != nil || base.Blocks[0].Type != "halyard.entry@1" {
		t.Fatalf("baseline page: %v %+v", err, base)
	}
	caps, _ := manifest.NewCaps("demo.card@1", "demo.other@2")
	c.SetCaps(caps)
	full, err := c.Page(ctx, "/b")
	if err != nil || full.Blocks[0].Type != "demo.card@1" || full.Blocks[0].ID != base.Blocks[0].ID {
		t.Fatalf("full page: %v %+v", err, full)
	}
	if strings.Join(f.caps, ",") != "demo.card@1" {
		t.Fatalf("caps: %v", f.caps)
	}
}

func TestCatalogAndManifests(t *testing.T) {
	c, ctx := start(t, &fake{}, server.Options{Catalog: demoCatalog(t)})
	types, err := c.Catalog(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, ty := range types {
		names = append(names, string(ty.Kind)+":"+ty.Name)
	}
	if !strings.Contains(strings.Join(names, ","), "block:demo.card@1") || !strings.Contains(strings.Join(names, ","), "block:halyard.entry@1") {
		t.Fatalf("catalog: %v", names)
	}
	ms, err := c.Manifests(ctx)
	if err != nil || len(ms) != 2 || ms[0].Vocabulary != "halyard" || ms[1].Vocabulary != "demo" {
		t.Fatalf("manifests: %v %+v", err, ms)
	}
}

func TestValidateAnswersGeneric500(t *testing.T) {
	c, ctx := start(t, &fake{bad: true}, server.Options{Validate: true, Logger: discard()})
	_, err := c.Page(ctx, "/b")
	pe, ok := err.(*client.ProblemError)
	if !ok || pe.Status != http.StatusInternalServerError || pe.Problem.Detail != "The server failed." {
		t.Fatalf("want generic 500, got %v", err)
	}
}

func TestBadCaps(t *testing.T) {
	h, err := server.Handler(&fake{}, server.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"caps=Bad%3Cx%3E", "caps=a&caps=b", "caps=" + strings.Repeat("a,", 300), "caps=a,,b"} {
		for _, path := range []string{"/page?path=/b&", "/stream?path=/b&", "/submit?"} {
			method := http.MethodGet
			if path == "/submit?" {
				method = http.MethodPost
			}
			req := httptest.NewRequest(method, path+q, strings.NewReader(`{"path":"/b","action":"rename"}`))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			body, _ := io.ReadAll(rec.Body)
			if rec.Code != http.StatusBadRequest || strings.Contains(string(body), "Bad") {
				t.Fatalf("%s%s: %d %s", path, q, rec.Code, body)
			}
		}
	}
}

func TestLongPath(t *testing.T) {
	h, err := server.Handler(&fake{}, server.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, ep := range []string{"/page", "/stream"} {
		for path, want := range map[string]bool{
			"/b?q=" + strings.Repeat("x", halyard.MaxPath-5): false,
			"/b?q=" + strings.Repeat("x", halyard.MaxPath-4): true,
			"/b?q=" + strings.Repeat("é", 1022):              true,
		} {
			n := len(path)
			req := httptest.NewRequest(http.MethodGet, ep+"?path="+url.QueryEscape(path), nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			body, _ := io.ReadAll(rec.Body)
			if got := rec.Code == http.StatusBadRequest; got != want || strings.Contains(string(body), "xxx") || strings.Contains(string(body), "é") {
				t.Fatalf("%s %d bytes: %d %s", ep, n, rec.Code, body)
			}
		}
	}
}

func TestLongSubmitPath(t *testing.T) {
	h, err := server.Handler(&fake{}, server.Options{})
	if err != nil {
		t.Fatal(err)
	}
	body := `{"path":"/b?q=` + strings.Repeat("x", halyard.MaxPath) + `","action":"rename"}`
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/submit", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "xxx") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestSubmitContentType(t *testing.T) {
	h, err := server.Handler(&fake{}, server.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		ct   string
		want int
	}{
		{"", http.StatusUnsupportedMediaType},
		{"text/plain", http.StatusUnsupportedMediaType},
		{"application/x-www-form-urlencoded", http.StatusUnsupportedMediaType},
		{"application/json; charset=utf-8", http.StatusOK},
	} {
		req := httptest.NewRequest(http.MethodPost, "/submit", strings.NewReader(`{"path":"/b","action":"rename","values":{"label":"x"}}`))
		if c.ct != "" {
			req.Header.Set("Content-Type", c.ct)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		body, _ := io.ReadAll(rec.Body)
		if rec.Code != c.want {
			t.Fatalf("%q: %d %s", c.ct, rec.Code, body)
		}
		if c.want == http.StatusUnsupportedMediaType && !strings.Contains(string(body), `"code":"invalid"`) {
			t.Fatalf("%q: %s", c.ct, body)
		}
	}
}

// topical adds Topics to fake.
type topical struct {
	*fake
	topics func() ([]string, error)
}

func (t topical) Topics(ctx context.Context, path string) ([]string, error) { return t.topics() }

func (f *fake) change(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn()
}

func collect(ctx context.Context, c *client.Client, position string) (chan *halyard.Frame, chan error) {
	frames := make(chan *halyard.Frame, 4)
	done := make(chan error, 1)
	go func() {
		done <- c.Stream(ctx, "/b", position, func(fr *halyard.Frame) error { frames <- fr; return nil })
		close(frames)
	}()
	return frames, done
}

func TestStreamSendsChangeBeforeSubscribe(t *testing.T) {
	f := &fake{label: "one"}
	p := topical{fake: f, topics: func() ([]string, error) {
		f.change(func() { f.label, f.pos = "two", f.pos+1 })
		return []string{"b"}, nil
	}}
	h, err := server.Handler(p, server.Options{Hub: &server.Hub{}})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, _ := client.New(srv.URL, nil, "")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	first, err := c.Page(ctx, "/b")
	if err != nil {
		t.Fatal(err)
	}
	f.change(func() { f.label, f.pos = "one", 0 })
	frames, _ := collect(ctx, c, first.Position)
	select {
	case fr := <-frames:
		np, err := frame.ApplyFrame(first, fr)
		if err != nil || np.Blocks[0].Label != "two" {
			t.Fatalf("frame: %v %+v", err, fr)
		}
	case <-ctx.Done():
		t.Fatal("change before subscribe was lost")
	}
}

func TestStreamSendsEditsOnlyWithEditCap(t *testing.T) {
	for _, edits := range []bool{false, true} {
		f := &fake{label: "one"}
		p := topical{fake: f, topics: func() ([]string, error) {
			f.change(func() { f.extra, f.pos = true, f.pos+1 })
			return []string{"b"}, nil
		}}
		h, err := server.Handler(p, server.Options{Hub: &server.Hub{}, Validate: true})
		if err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(h)
		c, _ := client.New(srv.URL, nil, "")
		if edits {
			caps, _ := manifest.NewCaps(halyard.EditCap)
			c.SetCaps(caps)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		first, err := c.Page(ctx, "/b")
		if err != nil {
			t.Fatal(err)
		}
		frames, _ := collect(ctx, c, first.Position)
		select {
		case fr := <-frames:
			if (fr.Edit != nil) != edits || (fr.Page != nil) == edits {
				t.Fatalf("edits %v: got frame %+v", edits, fr)
			}
			np, err := frame.ApplyFrame(first, fr)
			if err != nil || len(np.Blocks) != 2 {
				t.Fatalf("edits %v: %v %+v", edits, err, np)
			}
		case <-ctx.Done():
			t.Fatal("no frame")
		}
		cancel()
		srv.Close()
	}
}

func TestStreamStatic(t *testing.T) {
	hub := &server.Hub{}
	p := topical{fake: &fake{}, topics: func() ([]string, error) { return nil, server.ErrStatic }}
	h, err := server.Handler(p, server.Options{Hub: hub})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	res, err := http.Get(srv.URL + "/stream?path=/b&position=x")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent || len(body) != 0 {
		t.Fatalf("want empty 204, got %d %q", res.StatusCode, body)
	}
	c, _ := client.New(srv.URL, nil, "")
	called := false
	err = c.Stream(context.Background(), "/b", "x", func(*halyard.Frame) error { called = true; return nil })
	if !errors.Is(err, client.ErrStatic) || called {
		t.Fatalf("want ErrStatic and no frames, got %v %v", err, called)
	}
	if _, err := c.Page(context.Background(), "/b"); err != nil {
		t.Fatalf("page after 204: %v", err)
	}
}

// levels records the level of every log record.
type levels struct {
	mu  sync.Mutex
	got []slog.Level
}

func (l *levels) Enabled(context.Context, slog.Level) bool { return true }
func (l *levels) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.got = append(l.got, r.Level)
	return nil
}
func (l *levels) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l *levels) WithGroup(string) slog.Handler      { return l }

func (l *levels) errors() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, lv := range l.got {
		if lv >= slog.LevelError {
			n++
		}
	}
	return n
}

func TestStreamReload(t *testing.T) {
	for _, tc := range []struct {
		name    string
		initial bool
	}{{"first page", true}, {"wake", false}} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fake{label: "one"}
			hub := &server.Hub{}
			log := &levels{}
			c, ctx := start(t, f, server.Options{Hub: hub, Logger: slog.New(log)})
			p, err := c.Page(ctx, "/b")
			if err != nil {
				t.Fatal(err)
			}
			if tc.initial {
				f.change(func() { f.reload = true })
			}
			frames, done := collect(ctx, c, p.Position)
			if !tc.initial {
				time.Sleep(100 * time.Millisecond)
				f.change(func() { f.reload = true })
				hub.Notify()
			}
			if err := <-done; err != nil {
				t.Fatalf("stream: %v", err)
			}
			var got []*halyard.Frame
			for fr := range frames {
				got = append(got, fr)
			}
			if len(got) != 1 || !got[0].Reload {
				t.Fatalf("want one reload frame, got %+v", got)
			}
			if n := log.errors(); n != 0 {
				t.Fatalf("logged %d errors", n)
			}
		})
	}
}

func discard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestStreamOpensBeforeFirstFrame(t *testing.T) {
	h, err := server.Handler(&fake{label: "one"}, server.Options{Hub: &server.Hub{}, Heartbeat: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/stream?path=/b&position=a", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("stream did not open before the first frame: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d", res.StatusCode)
	}
}

func TestBodyLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"halyard":"2.1","title":"`))
		w.Write([]byte(strings.Repeat("x", client.MaxBody)))
		w.Write([]byte(`","nav":[]}`))
	}))
	defer srv.Close()
	c, _ := client.New(srv.URL, nil, "")
	if _, err := c.Shell(context.Background()); err == nil {
		t.Fatal("body over client.MaxBody accepted")
	}
}
