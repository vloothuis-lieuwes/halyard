package client_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
	"github.com/vloothuis-lieuwes/halyard/go/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/server"
)

const demoManifest = `{"halyardManifest": 1, "vocabulary": "demo", "blocks": {
  "card@1": {"props": {"owner": {"type": "string", "role": "core"}}}}}`

type fake struct {
	mu    sync.Mutex
	label string
	pos   int
	auth  string
	deny  bool
	bad   bool
	caps  []string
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
	f.auth = server.Authorization(ctx)
	f.caps = caps.Names()
	return &halyard.Page{
		Halyard: halyard.Version, Path: path, Title: "B", Position: string(rune('a' + f.pos)),
		Blocks:  []halyard.Block{f.block(caps)},
		Actions: []halyard.Action{{ID: "rename", Label: "Rename", Scope: halyard.Scope{Level: halyard.LevelBlock}, Submit: true}},
		Classes: map[string]halyard.Class{"c": {Actions: []string{"rename"}}},
	}, nil
}

func (f *fake) block(caps manifest.Caps) halyard.Block {
	b := halyard.Block{ID: "A", Type: "entry@1", Label: f.label, Class: "c"}
	switch {
	case f.bad:
		b.Props = halyard.Props{"text": 3}
	case caps.Has("card@1"):
		b.Type, b.Props = "card@1", halyard.Props{"owner": "ann"}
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
	if err != nil || out.Outcome != halyard.Refused || out.Refused[0].Code != halyard.CodeUnknownAction {
		t.Fatalf("unknown action: %v %+v", err, out)
	}
	out, err = c.Submit(ctx, &halyard.Submit{Path: "/b", Position: p.Position, Action: "rename", Subject: "A", Values: map[string]any{"label": "two"}})
	if err != nil || out.Outcome != halyard.Stored || out.Frame == nil || out.Frame.Page == nil {
		t.Fatalf("submit: %v %+v", err, out)
	}
	select {
	case fr := <-frames:
		np, err := halyard.ApplyFrame(p, fr)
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
	if err != nil || base.Blocks[0].Type != "entry@1" {
		t.Fatalf("baseline page: %v %+v", err, base)
	}
	caps, _ := manifest.NewCaps("card", "other@2")
	c.SetCaps(caps)
	full, err := c.Page(ctx, "/b")
	if err != nil || full.Blocks[0].Type != "card@1" || full.Blocks[0].ID != base.Blocks[0].ID {
		t.Fatalf("full page: %v %+v", err, full)
	}
	if strings.Join(f.caps, ",") != "card@1,other@2" {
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
	if !strings.Contains(strings.Join(names, ","), "block:card@1") || !strings.Contains(strings.Join(names, ","), "block:entry@1") {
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

func discard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }
