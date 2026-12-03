package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/server"
)

// fixture is the conformance fixture provider (README, "Conformance").
type fixture struct {
	race, gone atomic.Int64
}

func fixturePage(path, position, text string) *halyard.Page {
	return &halyard.Page{
		Halyard: halyard.Version, Path: path, Title: "Fixture", Position: position,
		Blocks: []halyard.Block{{ID: "b", Type: "entry@1", Label: "Fixture", Props: halyard.Props{"text": text}}},
	}
}

func (f *fixture) Shell(context.Context) (*halyard.Shell, error) {
	return &halyard.Shell{Halyard: halyard.Version, Title: "Fixture", Home: fixtureLive,
		Nav: []halyard.NavItem{{Label: "Live", Path: fixtureLive}, {Label: "Static", Path: fixtureStatic}}}, nil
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
	}
	return nil, server.ErrNotFound
}

func (f *fixture) Topics(_ context.Context, path string) ([]string, error) {
	if path == fixtureStatic {
		return nil, server.ErrStatic
	}
	return nil, nil
}

func (f *fixture) Submit(ctx context.Context, s *halyard.Submit, caps manifest.Caps) (*halyard.Outcome, error) {
	p, err := f.Page(ctx, s.Path, caps)
	if err != nil {
		return nil, err
	}
	if _, prob := server.Check(p, s); prob != nil {
		return &halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{*prob}}, nil
	}
	return &halyard.Outcome{Outcome: halyard.Stored}, nil
}

func fixtureServer(t *testing.T, wrap func(http.Handler) http.Handler) string {
	t.Helper()
	h, err := server.Handler(&fixture{}, server.Options{Hub: &server.Hub{}, Heartbeat: 50 * time.Millisecond, Validate: true})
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
	code := run([]string{"conform", "-fixture", "-timeout", "2s", base}, &out, &errOut)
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
					w.Write([]byte(`{"halyard": "2.0", "title": "x", "nav": []}`))
					return
				}
				h.ServeHTTP(w, r)
			})
		}, "FAIL shell: content type"},
		{"bad shell", func(h http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/shell" {
					w.Header().Set("Content-Type", "application/json")
					w.Write([]byte(`{"halyard": "2.0", "nav": [{"label": 1}]}`))
					return
				}
				h.ServeHTTP(w, r)
			})
		}, `/: missing "title"`},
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
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := fixtureServer(t, tc.wrap)
			var out, errOut bytes.Buffer
			code := run([]string{"conform", "-fixture", "-timeout", "500ms", base}, &out, &errOut)
			if code != 1 || !strings.Contains(out.String(), tc.want) {
				t.Fatalf("code %d, want a line %q\n%s", code, tc.want, out.String())
			}
		})
	}
}

func TestConformUsage(t *testing.T) {
	for _, args := range [][]string{{"conform"}, {"conform", "ftp://x"}, {"conform", "-nope", "http://x"}, {"conform", "http://127.0.0.1:1"}} {
		var out, errOut bytes.Buffer
		if code := run(args, &out, &errOut); code != 2 {
			t.Fatalf("%v: code %d", args, code)
		}
	}
}

func TestSchemaCopies(t *testing.T) {
	for _, name := range []string{"halyard.schema.json", "manifest.schema.json"} {
		spec, err := os.ReadFile("../../../spec/schema/" + name)
		if err != nil {
			t.Fatal(err)
		}
		local, err := schemaFS.ReadFile("schema/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(spec, local) {
			t.Fatalf("cmd/halyard/schema/%s differs from spec/schema/%s; copy it", name, name)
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
