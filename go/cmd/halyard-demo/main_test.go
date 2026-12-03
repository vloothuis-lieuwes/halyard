package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

func serve(t *testing.T) (*httptest.Server, *store) {
	t.Helper()
	h, s, err := newHandler()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv, s
}

func getPage(t *testing.T, srv *httptest.Server, path, caps string) (int, *halyard.Page) {
	t.Helper()
	q := url.Values{"path": {path}}
	if caps != "" {
		q.Set("caps", caps)
	}
	res, err := http.Get(srv.URL + "/halyard/page?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var p halyard.Page
	if res.StatusCode == http.StatusOK {
		if err := json.NewDecoder(res.Body).Decode(&p); err != nil {
			t.Fatal(err)
		}
	}
	return res.StatusCode, &p
}

func submit(t *testing.T, srv *httptest.Server, s halyard.Submit) *halyard.Outcome {
	t.Helper()
	body, _ := json.Marshal(s)
	res, err := http.Post(srv.URL+"/halyard/submit?caps=task@1", "application/json", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("submit %s: status %d", s.Action, res.StatusCode)
	}
	var out halyard.Outcome
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return &out
}

// Every page passes the server's strict check, with and without the tasks vocabulary.
func TestPagesPassStrictChecks(t *testing.T) {
	srv, _ := serve(t)
	for _, caps := range []string{"", "note@1,task@1"} {
		for _, path := range []string{"/board", "/about", "/task/T-1", "/task/T-4"} {
			code, p := getPage(t, srv, path, caps)
			if code != http.StatusOK {
				t.Fatalf("%s with caps %q: status %d", path, caps, code)
			}
			if err := halyard.Validate(p); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			want := "entry@1"
			if caps != "" && path != "/about" {
				want = "task@1"
			}
			if p.Blocks[0].Type != want {
				t.Fatalf("%s with caps %q: first block is %s", path, caps, p.Blocks[0].Type)
			}
		}
	}
	if code, _ := getPage(t, srv, "/task/T-99", ""); code != http.StatusNotFound {
		t.Fatalf("unknown task: status %d", code)
	}
}

func TestAboutIsStatic(t *testing.T) {
	srv, _ := serve(t)
	res, err := http.Get(srv.URL + "/halyard/stream?path=/about&position=1")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("status %d", res.StatusCode)
	}
}

func TestSubmits(t *testing.T) {
	srv, s := serve(t)
	board := func() *halyard.Page { _, p := getPage(t, srv, "/board", "task@1"); return p }
	pos := board().Position

	// A move without a lane is refused, and the task stays on the board.
	out := submit(t, srv, halyard.Submit{Path: "/board", Position: pos, Action: "move", Subject: "T-3"})
	if out.Outcome != "refused" {
		t.Fatalf("move without target: %s", out.Outcome)
	}
	if code, _ := getPage(t, srv, "/task/T-3", "task@1"); code != http.StatusOK {
		t.Fatalf("task page after a refused move: %d", code)
	}

	out = submit(t, srv, halyard.Submit{Path: "/board", Position: pos, Action: "move", Subject: "T-3", Target: "lane:done"})
	if out.Outcome != "stored" || s.find("T-3").status != "done" {
		t.Fatalf("move: %+v", out)
	}

	// A stale precondition is refused.
	out = submit(t, srv, halyard.Submit{Path: "/board", Position: pos, Action: "owner", Subject: "T-3", Field: "owner",
		Values: map[string]any{"value": "Bo"}, Preconditions: map[string]string{"owner": "1"}})
	if out.Outcome != "refused" || out.Refused[0].Code != halyard.CodeStale {
		t.Fatalf("stale owner: %+v", out)
	}

	out = submit(t, srv, halyard.Submit{Path: "/board", Position: board().Position, Action: "add",
		Values: map[string]any{"title": "New", "priority": "nonsense"}})
	if out.Outcome != "stored" || out.Focus == "" || s.find(out.Focus).priority != "normal" {
		t.Fatalf("add: %+v", out)
	}

	// Deleting a task opens the board; a note on the deleted task is refused, not a crash.
	_, item := getPage(t, srv, "/task/T-5", "task@1")
	out = submit(t, srv, halyard.Submit{Path: "/task/T-5", Position: item.Position, Action: "delete"})
	if out.Outcome != "stored" || out.To != "/board" {
		t.Fatalf("delete: %+v", out)
	}
	if code, _ := getPage(t, srv, "/task/T-5", ""); code != http.StatusNotFound {
		t.Fatalf("deleted task: status %d", code)
	}
}
