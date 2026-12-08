package server

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/server/fit"
)

const fbVocab = `{"halyardManifest": 1, "vocabulary": "fb", "blocks": {
  "card@1": {"props": {"who": {"type": "string", "role": "core"}}},
  "card@2": {"props": {"owner": {"type": "string", "default": "nobody"}},
    "fallback": [{"to": "fb.card@1", "props": {"who": {"from": "/props/owner"}}}]}
}}`

type fbProvider struct{}

func (fbProvider) Shell(context.Context) (*halyard.Shell, error) { return &halyard.Shell{}, nil }

func (fbProvider) Page(_ context.Context, path string, _ manifest.Caps) (*halyard.Page, error) {
	return &halyard.Page{Halyard: "2.1", Path: path, Position: "1",
		Blocks: []halyard.Block{{ID: "A", Type: "fb.card@2", Label: "Alpha", Props: halyard.Props{"owner": "Ann"}}}}, nil
}

func (fbProvider) Submit(context.Context, *halyard.Submit, manifest.Caps) (*halyard.Outcome, error) {
	return &halyard.Outcome{Outcome: halyard.Stored, Frame: &halyard.Frame{Position: "2", Base: "1",
		Patch: &halyard.Patch{Blocks: []halyard.Block{{ID: "A", Type: "fb.card@2", Props: halyard.Props{"owner": "Bo"}}}}}}, nil
}

func fbHandler(t *testing.T, o Options) *httptest.Server {
	t.Helper()
	o.Catalog = manifest.MustCatalog(manifest.MustParse([]byte(fbVocab)))
	h, err := Handler(fbProvider{}, o)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

func TestServerAppliesFallback(t *testing.T) {
	s := fbHandler(t, Options{Validate: true})
	body := fetch(t, s, "GET", "/page?path=/p&caps=fb.card@1", "")
	if !strings.Contains(body, `"type":"fb.card@1"`) || !strings.Contains(body, `"who":"Ann"`) {
		t.Fatal(body)
	}
	body = fetch(t, s, "GET", "/page?path=/p&caps=fb.card@2", "")
	if !strings.Contains(body, `"type":"fb.card@2"`) {
		t.Fatal(body)
	}
}

func TestServerDropsUnrenderablePatch(t *testing.T) {
	s := fbHandler(t, Options{Validate: true})
	body := fetch(t, s, "POST", "/submit?caps=fb.card@1", `{"path": "/p", "action": "x"}`)
	if strings.Contains(body, `"patch"`) || !strings.Contains(body, `"type":"fb.card@1"`) {
		t.Fatal(body)
	}
}

func TestServerRejectsUndeclaredCodeFallback(t *testing.T) {
	_, err := Handler(fbProvider{}, Options{
		Catalog: manifest.MustCatalog(manifest.MustParse([]byte(fbVocab))),
		Fallbacks: []fit.CodeFallback{{From: "fb.card@2", To: "halyard.entry@1",
			Map: func(context.Context, fit.FallbackItem) (string, halyard.Props, error) { return "", nil, nil }}},
	})
	if err == nil {
		t.Fatal("no error")
	}
}

func fetch(t *testing.T, s *httptest.Server, method, path, body string) string {
	t.Helper()
	req := httptest.NewRequest(method, s.URL+path, strings.NewReader(body))
	req.RequestURI = ""
	if method == "POST" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, b)
	}
	return string(b)
}
