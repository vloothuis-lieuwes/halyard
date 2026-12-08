package server_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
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

// guarded refuses every page unless the request carries the token.
type guarded struct{ marked }

func (g guarded) Page(ctx context.Context, path string, caps manifest.Caps) (*halyard.Page, error) {
	switch {
	case server.Authorization(ctx) == "Bearer ok":
		return g.marked.Page(ctx, path, caps)
	case path == "/hidden":
		return nil, server.ErrNotFound
	}
	return nil, server.ErrForbidden
}

func TestPrefetchIsAuthorizedAsAnyRequest(t *testing.T) {
	var seen []halyard.PrefetchLevel
	h, err := server.Handler(guarded{marked{&seen}}, server.Options{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	get := func(query, token string) (int, string) {
		req, err := http.NewRequest(http.MethodGet, srv.URL+"/page?"+query, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, string(body)
	}
	for path, want := range map[string]int{"/a": http.StatusForbidden, "/hidden": http.StatusNotFound} {
		for _, token := range []string{"", "Bearer wrong"} {
			query := "path=" + url.QueryEscape(path)
			status, body := get(query, token)
			if status != want {
				t.Fatal(path, status)
			}
			for _, level := range []string{"intent", "visible"} {
				if s, b := get(query+"&prefetch="+level, token); s != status || b != body {
					t.Errorf("%s %s: %d %s, unmarked %d %s", path, level, s, b, status, body)
				}
			}
		}
	}
	if len(seen) != 0 {
		t.Error("a refused request built a page")
	}
	if s, _ := get("path=%2Fa&prefetch=intent", "Bearer ok"); s != http.StatusOK {
		t.Error(s)
	}
}
