package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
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

// countingProvider counts submits, so a test can show a refused request
// never reaches the provider.
type countingProvider struct {
	sideProvider
	submits *atomic.Int32
}

func (p countingProvider) Submit(ctx context.Context, s *halyard.Submit, c manifest.Caps) (*halyard.Outcome, error) {
	p.submits.Add(1)
	return p.sideProvider.Submit(ctx, s, c)
}

func TestCapsUnknownTokenSkipsProvider(t *testing.T) {
	var n atomic.Int32
	h, err := Handler(countingProvider{submits: &n}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	token := manifest.CapsHash([]string{"x.never@1"})
	res, err := http.Post(srv.URL+"/submit?caps="+token, "application/json",
		strings.NewReader(`{"path": "/p", "position": "1", "action": "a"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("status %d", res.StatusCode)
	}
	if n.Load() != 0 {
		t.Fatalf("provider ran %d times", n.Load())
	}
}

func TestPostCapsRefusals(t *testing.T) {
	h, err := Handler(sideProvider{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	secret := "x.secret-value@1"
	for _, c := range []struct {
		ct, body string
		want     int
	}{
		{"text/plain", `{"caps": ["x.a@1"]}`, http.StatusUnsupportedMediaType},
		{"", `{"caps": ["x.a@1"]}`, http.StatusUnsupportedMediaType},
		{"application/json", `{"caps": ["` + secret + `", "Bad\u2028"]}`, http.StatusBadRequest},
		{"application/json", `{"caps": "` + secret + `"}`, http.StatusBadRequest},
		{"application/json", strings.Repeat(" ", manifest.MaxCapsPostBytes+1), http.StatusBadRequest},
	} {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/caps", strings.NewReader(c.body))
		if c.ct != "" {
			req.Header.Set("Content-Type", c.ct)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		out, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != c.want {
			t.Errorf("%s %.30s: %d, want %d", c.ct, c.body, res.StatusCode, c.want)
		}
		if strings.Contains(string(out), "secret") || strings.Contains(string(out), "Bad") {
			t.Errorf("answer echoes the value: %s", out)
		}
	}
}

// TestPostCapsWorstCase fills the open LRU with the largest posts the
// endpoint accepts and checks time and stored size stay bounded. CI checks
// the time in a run without the race detector.
func TestPostCapsWorstCase(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	store, err := newCapsStore(Options{CapsCache: 64, Catalog: manifest.BaselineCatalog()})
	if err != nil {
		t.Fatal(err)
	}
	hh := &handler{capsStore: store}
	start := time.Now()
	for i := 0; i < 128; i++ {
		names := make([]string, manifest.MaxCapsPostNames)
		for j := range names {
			names[j] = "v" + strings.Repeat("a", 40) + ".n" + strings.Repeat("b", 6) + string(rune('a'+i%26)) + string(rune('a'+j%26)) + string(rune('a'+j/26%26)) + "@1"
		}
		body, _ := json.Marshal(map[string][]string{"caps": names})
		if len(body) > manifest.MaxCapsPostBytes {
			t.Fatalf("body %d bytes over the limit", len(body))
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/caps", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		hh.postCaps(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("post %d: %d", i, rec.Code)
		}
	}
	if d := time.Since(start); !raceEnabled && d > 5*time.Second {
		t.Fatalf("128 worst-case posts took %v", d)
	}
	s := hh.capsStore
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.lru) > 64 {
		t.Fatalf("lru holds %d entries, want at most 64", len(s.lru))
	}
	for _, e := range s.lru {
		if n := len(e.caps.Names()); n != 0 {
			t.Fatalf("stored %d unknown names, want 0", n)
		}
	}
}
