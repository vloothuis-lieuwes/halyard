package client_test

import (
	"context"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	halyard "github.com/sourcehaven-bv/halyard/go"
	"github.com/sourcehaven-bv/halyard/go/client"
	"github.com/sourcehaven-bv/halyard/go/server"
)

type fake struct {
	mu    sync.Mutex
	title string
	pos   int
	auth  string
	deny  bool
}

func (f *fake) Shell(ctx context.Context) (*halyard.Shell, error) {
	return &halyard.Shell{Halyard: halyard.Version, Title: "T", Nav: []halyard.NavItem{{Label: "B", Path: "/b"}}}, nil
}

func (f *fake) Page(ctx context.Context, path string) (*halyard.Page, error) {
	if path != "/b" {
		return nil, server.ErrNotFound
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deny {
		return nil, server.ErrForbidden
	}
	f.auth = server.Authorization(ctx)
	return &halyard.Page{
		Halyard: halyard.Version, Path: path, Title: "B", Position: string(rune('a' + f.pos)),
		Blocks:  []halyard.Block{{ID: "A", Type: "card", Class: "c", Props: halyard.Props{"title": f.title}}},
		Actions: []halyard.Action{{ID: "rename", Label: "Rename", Scope: halyard.Scope{Level: halyard.LevelBlock}, Submit: true}},
		Classes: map[string]halyard.Class{"c": {Actions: []string{"rename"}}},
	}, nil
}

func (f *fake) Submit(ctx context.Context, s *halyard.Submit) (*halyard.Outcome, error) {
	p, _ := f.Page(ctx, s.Path)
	if _, prob := server.Check(p, s); prob != nil {
		return &halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{*prob}}, nil
	}
	f.mu.Lock()
	f.title, _ = s.Values["title"].(string)
	f.pos++
	f.mu.Unlock()
	return &halyard.Outcome{Outcome: halyard.Stored}, nil
}

func TestRoundTrip(t *testing.T) {
	f := &fake{title: "one"}
	hub := &server.Hub{}
	h, err := server.Handler(f, server.Options{Hub: hub})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	c, _ := client.New(srv.URL, nil, "tok")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := c.Page(ctx, "/nope"); err == nil {
		t.Fatal("want 404")
	}
	p, err := c.Page(ctx, "/b")
	if err != nil || p.Blocks[0].Props.Title() != "one" {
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
	out, err = c.Submit(ctx, &halyard.Submit{Path: "/b", Position: p.Position, Action: "rename", Subject: "A", Values: map[string]any{"title": "two"}})
	if err != nil || out.Outcome != halyard.Stored || out.Frame == nil || out.Frame.Page == nil {
		t.Fatalf("submit: %v %+v", err, out)
	}
	select {
	case fr := <-frames:
		np, err := halyard.ApplyFrame(p, fr)
		if err != nil || np.Blocks[0].Props.Title() != "two" || fr.Patch == nil {
			t.Fatalf("frame: %v %+v", err, fr)
		}
	case <-ctx.Done():
		t.Fatal("no frame")
	}
}

func TestStreamEndsWithGone(t *testing.T) {
	f := &fake{title: "one"}
	hub := &server.Hub{}
	h, _ := server.Handler(f, server.Options{Hub: hub})
	srv := httptest.NewServer(h)
	defer srv.Close()
	c, _ := client.New(srv.URL, nil, "")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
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
