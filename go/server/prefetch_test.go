package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
	"github.com/vloothuis-lieuwes/halyard/go/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/server"
)

type marked struct{ seen *[]bool }

func (m marked) Shell(context.Context) (*halyard.Shell, error) { return &halyard.Shell{}, nil }

func (m marked) Page(ctx context.Context, path string, _ manifest.Caps) (*halyard.Page, error) {
	*m.seen = append(*m.seen, server.IsPrefetch(ctx))
	return &halyard.Page{Halyard: halyard.Version, Path: path, Position: "1", Blocks: []halyard.Block{}}, nil
}

func (m marked) Submit(context.Context, *halyard.Submit, manifest.Caps) (*halyard.Outcome, error) {
	return nil, server.ErrNotFound
}

func TestPrefetchMarker(t *testing.T) {
	var seen []bool
	h, err := server.Handler(marked{&seen}, server.Options{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	c, err := client.New(srv.URL, http.DefaultClient, "")
	if err != nil {
		t.Fatal(err)
	}
	p, err := c.Prefetch(t.Context(), "/a?x=1&prefetch=0")
	if err != nil || p.Path != "/a?x=1&prefetch=0" {
		t.Fatal(p, err)
	}
	if _, err := c.Page(t.Context(), "/a?prefetch=1"); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || !seen[0] || seen[1] {
		t.Fatal(seen)
	}
}
