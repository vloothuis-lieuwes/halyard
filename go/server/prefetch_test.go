package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/server"
)

type marked struct{ seen *[]halyard.PrefetchLevel }

func (m marked) Shell(context.Context) (*halyard.Shell, error) { return &halyard.Shell{}, nil }

func (m marked) Page(ctx context.Context, path string, _ manifest.Caps) (*halyard.Page, error) {
	*m.seen = append(*m.seen, server.Prefetch(ctx))
	return &halyard.Page{Halyard: halyard.Version, Path: path, Position: "1", Blocks: []halyard.Block{}}, nil
}

func (m marked) Submit(context.Context, *halyard.Submit, manifest.Caps) (*halyard.Outcome, error) {
	return nil, server.ErrNotFound
}

func TestPrefetchMarker(t *testing.T) {
	var seen []halyard.PrefetchLevel
	h, err := server.Handler(marked{&seen}, server.Options{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	path := "path=" + url.QueryEscape("/a?prefetch=visible")
	for _, q := range []string{path + "&prefetch=intent", path + "&prefetch=visible", path + "&prefetch=1", path} {
		res, err := http.Get(srv.URL + "/page?" + q)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatal(res.Status)
		}
	}
	want := []halyard.PrefetchLevel{halyard.PrefetchIntent, halyard.PrefetchVisible, "", ""}
	if !slices.Equal(seen, want) {
		t.Fatal(seen)
	}
}
