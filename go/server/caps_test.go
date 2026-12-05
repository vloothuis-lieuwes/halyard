package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/manifest"
)

func capsOf(t *testing.T, names ...string) manifest.Caps {
	t.Helper()
	c, err := manifest.NewCaps(names...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCapsTokenFlow(t *testing.T) {
	h, err := Handler(sideProvider{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	hash := manifest.CapsHash([]string{"x.panel@1"})
	res, err := http.Get(srv.URL + "/page?path=/p&caps=" + hash)
	if err != nil {
		t.Fatal(err)
	}
	var p halyard.Problem
	_ = json.NewDecoder(res.Body).Decode(&p)
	res.Body.Close()
	if res.StatusCode != http.StatusConflict || p.Code != halyard.CodeCapsUnknown {
		t.Fatalf("unknown token: %d %+v", res.StatusCode, p)
	}
	res, err = http.Post(srv.URL+"/caps", "application/json", strings.NewReader(`{"caps": ["x.panel@1"]}`))
	if err != nil {
		t.Fatal(err)
	}
	var out struct{ Caps string }
	_ = json.NewDecoder(res.Body).Decode(&out)
	res.Body.Close()
	if out.Caps != hash {
		t.Fatalf("token %q, want %q", out.Caps, hash)
	}
	res, err = http.Get(srv.URL + "/page?path=/p&caps=" + hash)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("known token: %d", res.StatusCode)
	}
	for _, body := range []string{`{"caps": ["Bad"]}`, `{}`, `{"caps": ["a.b@1"]`, `{"caps": [` + strings.Repeat(`"a.b@1",`, 1024) + `"a.b@1"]}`} {
		res, err = http.Post(srv.URL+"/caps", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("%.30s: %d", body, res.StatusCode)
		}
	}
	res, err = http.Get(srv.URL + "/page?path=/p&caps=s:a/b")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad token: %d", res.StatusCode)
	}
}

func TestCapsModes(t *testing.T) {
	profile := []string{"x.a@1"}
	posted := capsOf(t, "x.a@1", "x.b@1")
	pinned := manifest.CapsHash(profile)

	closed, _ := newCapsStore(Options{Catalog: manifest.BaselineCatalog(), CapsMode: CapsClosed, CapsProfiles: [][]string{profile}})
	if got := closed.post(posted); got != pinned {
		t.Fatalf("closed: %s", got)
	}
	if _, ok := closed.lookup(posted.Hash()); ok {
		t.Fatal("closed mode stored a list")
	}
	if _, ok := closed.lookup(manifest.CapsHash(nil)); !ok {
		t.Fatal("empty profile not pinned")
	}

	mixed, _ := newCapsStore(Options{Catalog: manifest.BaselineCatalog(), CapsMode: CapsMixed, CapsCache: 1, CapsProfiles: [][]string{profile}})
	if got := mixed.post(capsOf(t, "x.c@1")); got != manifest.CapsHash([]string{"x.c@1"}) {
		t.Fatalf("mixed with room: %s", got)
	}
	if got := mixed.post(posted); got != pinned {
		t.Fatalf("mixed when full: %s", got)
	}

	open, _ := newCapsStore(Options{Catalog: manifest.BaselineCatalog(), CapsCache: 1})
	open.post(capsOf(t, "x.c@1"))
	if got := open.post(posted); got != posted.Hash() {
		t.Fatalf("open: %s", got)
	}
	if _, ok := open.lookup(manifest.CapsHash([]string{"x.c@1"})); ok {
		t.Fatal("open mode did not evict")
	}
}
