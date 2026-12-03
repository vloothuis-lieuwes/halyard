package main

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

func TestScenarioCopies(t *testing.T) {
	spec, err := os.ReadDir("../../../spec/scenarios")
	if err != nil {
		t.Fatal(err)
	}
	local, err := fs.Glob(scenarioFS, "scenarios/*.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(spec) != len(local) {
		t.Fatalf("spec/scenarios has %d files, cmd/halyard/scenarios has %d; copy them", len(spec), len(local))
	}
	for _, e := range spec {
		want, err := os.ReadFile("../../../spec/scenarios/" + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		got, err := scenarioFS.ReadFile("scenarios/" + e.Name())
		if err != nil || !bytes.Equal(want, got) {
			t.Fatalf("cmd/halyard/scenarios/%s differs from spec/scenarios/%s; copy it", e.Name(), e.Name())
		}
	}
}

func TestScenariosLoad(t *testing.T) {
	sub, _ := fs.Sub(scenarioFS, "scenarios")
	if _, _, err := loadScenarios(sub); err != nil {
		t.Fatal(err)
	}
}

const minimal = `{"name": "x", "title": "X", "covers": ["11"],
 "shell": {"halyard": "2.1", "title": "X", "home": "/a"},
 "pages": {"a": {"halyard": "2.1", "path": "/a", "title": "A", "position": "p1", "blocks": []}},
 "steps": [%s]}`

func TestScenarioRejects(t *testing.T) {
	cases := map[string]string{
		"unknown member":      `{"on": "page /a", "answer": {"page": "a"}, "nope": 1}`,
		"unknown page key":    `{"on": "page /a", "answer": {"page": "b"}}`,
		"two kinds":           `{"on": "page /a", "checkpoint": "c", "answer": {"page": "a"}}`,
		"no answer":           `{"on": "page /a"}`,
		"bad matcher":         `{"on": "fetch /a", "answer": {"page": "a"}}`,
		"two answers":         `{"on": "page /a", "answer": {"page": "a", "status": 404}}`,
		"frame not reload":    `{"on": "stream /a", "answer": {"frames": [{"frame": {"position": "p2", "base": "p1", "patch": {}}, "from": "a", "reload": true}]}}`,
		"frame wrong gives":   `{"on": "stream /a", "answer": {"frames": [{"frame": {"position": "p2", "reload": true}, "from": "a", "gives": "a"}]}}`,
		"then without frames": `{"on": "stream /a", "answer": {"hold": true, "then": "close"}}`,
	}
	for name, st := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := parseScenario([]byte(strings.Replace(minimal, "%s", st, 1))); err == nil {
				t.Fatal("accepted")
			}
		})
	}
	if _, err := parseScenario([]byte(strings.Replace(minimal, "%s", `{"on": "page /a", "answer": {"page": "a"}}`, 1))); err != nil {
		t.Fatal(err)
	}
}

type scenarioClient struct {
	t    *testing.T
	base string
}

func startScenarios(t *testing.T, name, runName, query string) *scenarioClient {
	t.Helper()
	sub, _ := fs.Sub(scenarioFS, "scenarios")
	s, err := newScenarioServer(sub)
	if err != nil {
		t.Fatal(err)
	}
	s.minQuiet, s.stepTimeout = 200*time.Millisecond, time.Second
	ts := httptest.NewServer(s)
	t.Cleanup(ts.Close)
	c := &scenarioClient{t: t, base: ts.URL + "/s/" + name + "/" + runName + "/"}
	res, err := http.Get(c.base + "report?backoff=10&" + query)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("start: %d", res.StatusCode)
	}
	return c
}

func (c *scenarioClient) get(endpoint string, q url.Values) *http.Response {
	c.t.Helper()
	res, err := http.Get(c.base + endpoint + "?" + q.Encode())
	if err != nil {
		c.t.Fatal(err)
	}
	return res
}

func (c *scenarioClient) page(path string) *halyard.Page {
	c.t.Helper()
	res := c.get("page", url.Values{"path": {path}})
	defer res.Body.Close()
	var p halyard.Page
	if err := json.NewDecoder(res.Body).Decode(&p); err != nil {
		c.t.Fatal(err)
	}
	return &p
}

func (c *scenarioClient) stream(path, position string) *http.Response {
	c.t.Helper()
	return c.get("stream", url.Values{"path": {path}, "position": {position}})
}

func (c *scenarioClient) report() runReport {
	c.t.Helper()
	res := c.get("report", nil)
	defer res.Body.Close()
	var r runReport
	if err := json.NewDecoder(res.Body).Decode(&r); err != nil {
		c.t.Fatal(err)
	}
	return r
}

// observe waits for checkpoint id to open and posts the observation.
func (c *scenarioClient) observe(id string, o map[string]any) {
	c.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		r := c.report()
		if open, ok := r.Open.(map[string]any); ok && open["checkpoint"] == id {
			break
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("checkpoint %s did not open: %+v", id, r)
		}
		time.Sleep(10 * time.Millisecond)
	}
	o["checkpoint"] = id
	b, _ := json.Marshal(o)
	res, err := http.Post(c.base+"observe", "application/json", bytes.NewReader(b))
	if err != nil {
		c.t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		c.t.Fatalf("observe: %d", res.StatusCode)
	}
}

func (c *scenarioClient) verdict() runReport {
	c.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		r := c.report()
		if r.State == "done" {
			return r
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("run did not end: %+v", r)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func outlineOf(t *testing.T, p *halyard.Page) string {
	t.Helper()
	o, err := halyard.Outline(p)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func wantVerdict(t *testing.T, r runReport, v string) {
	t.Helper()
	if r.Verdict != v {
		b, _ := json.MarshalIndent(r, "", "  ")
		t.Fatalf("verdict %s, want %s:\n%s", r.Verdict, v, b)
	}
}

func TestScenarioStreamStatic(t *testing.T) {
	for _, broken := range []bool{false, true} {
		c := startScenarios(t, "stream-static", "r1", "")
		p := c.page("/board")
		res := c.stream("/board", p.Position)
		res.Body.Close()
		if res.StatusCode != http.StatusNoContent {
			t.Fatalf("stream: %d", res.StatusCode)
		}
		if broken {
			c.stream("/board", p.Position).Body.Close()
		}
		c.observe("c1", map[string]any{"position": p.Position, "outline": outlineOf(t, p), "gone": nil})
		want := "pass"
		if broken {
			want = "fail"
		}
		wantVerdict(t, c.verdict(), want)
	}
}

func TestScenarioStreamClose(t *testing.T) {
	c := startScenarios(t, "stream-close", "r1", "")
	p := c.page("/board")
	res := c.stream("/board", p.Position)
	dec := halyard.NewSSEDecoder(res.Body)
	f, err := dec.Next()
	if err != nil || f.Page == nil {
		t.Fatalf("frame: %v %v", f, err)
	}
	if _, err := dec.Next(); err != io.EOF {
		t.Fatalf("stream did not close: %v", err)
	}
	res.Body.Close()
	held := c.stream("/board", f.Position)
	defer held.Body.Close()
	c.observe("c1", map[string]any{"position": f.Position, "outline": outlineOf(t, f.Page)})
	wantVerdict(t, c.verdict(), "pass")
}

func TestScenarioGoneStatusVariants(t *testing.T) {
	for _, v := range []struct {
		name, code string
		status     int
	}{{"403", "forbidden", 403}, {"404", "not_found", 404}, {"410", "not_found", 410}} {
		c := startScenarios(t, "stream-gone-status", "r"+v.name, "variant="+v.name)
		p := c.page("/board")
		res := c.stream("/board", p.Position)
		var pr halyard.Problem
		_ = json.NewDecoder(res.Body).Decode(&pr)
		res.Body.Close()
		if res.StatusCode != v.status || pr.Code != v.code {
			t.Fatalf("%s: %d %+v", v.name, res.StatusCode, pr)
		}
		c.observe("c1", map[string]any{"position": p.Position, "gone": pr})
		r := c.verdict()
		wantVerdict(t, r, "pass")
		if r.Variant != v.name {
			t.Fatalf("variant %q", r.Variant)
		}
	}
}

func TestScenarioPatchWrongBase(t *testing.T) {
	for _, broken := range []bool{false, true} {
		c := startScenarios(t, "patch-wrong-base", "r1", "")
		p := c.page("/board")
		res := c.stream("/board", p.Position)
		if _, err := halyard.NewSSEDecoder(res.Body).Next(); err != nil {
			t.Fatal(err)
		}
		if !broken {
			p = c.page("/board")
			c.observe("c1", map[string]any{"position": p.Position, "outline": outlineOf(t, p)})
		}
		r := c.verdict()
		res.Body.Close()
		if broken {
			wantVerdict(t, r, "fail")
		} else {
			wantVerdict(t, r, "pass")
		}
	}
}

func TestScenarioServerGuards(t *testing.T) {
	sub, _ := fs.Sub(scenarioFS, "scenarios")
	s, err := newScenarioServer(sub)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s)
	defer ts.Close()

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/", nil)
	req.Host = "evil.example"
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign Host: %d", res.StatusCode)
	}

	base := ts.URL + "/s/stream-static/g1/"
	res, _ = http.Post(base+"observe", "text/plain", strings.NewReader(`{"checkpoint":"c1"}`))
	res.Body.Close()
	if res.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain observe: %d", res.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodPost, base+"observe", strings.NewReader(`{"checkpoint":"c1"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://evil.example")
	res, _ = http.DefaultClient.Do(req)
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin observe: %d", res.StatusCode)
	}

	for _, u := range []string{"/s/stream-gone-status/g2/report?variant=999", "/s/stream-static/g3/report?variant=x", "/s/stream-static/g4/report?backoff=-1"} {
		res, _ = http.Get(ts.URL + u)
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: %d", u, res.StatusCode)
		}
	}
	for _, u := range []string{"/s/nope/r/report", "/s/stream-static/BAD/report", "/s/stream-static/r/x/y"} {
		res, _ = http.Get(ts.URL + u)
		res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Fatalf("%s: %d", u, res.StatusCode)
		}
	}
}

func TestScenariosDir(t *testing.T) {
	fsys := fstest.MapFS{"x.json": {Data: []byte(strings.Replace(minimal, "%s", `{"on": "page /a", "answer": {"page": "a"}}`, 1))}}
	if _, err := newScenarioServer(fsys); err != nil {
		t.Fatal(err)
	}
	fsys = fstest.MapFS{"y.json": fsys["x.json"]}
	if _, err := newScenarioServer(fsys); err == nil {
		t.Fatal("accepted a name that does not match the file")
	}
}
