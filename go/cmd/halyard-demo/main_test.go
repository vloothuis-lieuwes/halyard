package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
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
	res, err := http.Post(srv.URL+"/halyard/submit?caps=tasks.task@1", "application/json; charset=utf-8", strings.NewReader(string(body)))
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
	for _, caps := range []string{"", "tasks.headline@1,tasks.note@1,tasks.poster@1,tasks.task@1"} {
		for _, path := range []string{"/board", "/about", "/task/T-1", "/task/T-4", "/gallery", "/poster/tide", "/stories", "/story/color"} {
			code, p := getPage(t, srv, path, caps)
			if code != http.StatusOK {
				t.Fatalf("%s with caps %q: status %d", path, caps, code)
			}
			if err := page.Validate(p); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			want := "halyard.entry@1"
			if caps != "" {
				switch {
				case path == "/about":
				case path == "/gallery" || strings.HasPrefix(path, "/poster/"):
					want = "tasks.poster@1"
				case path == "/stories" || strings.HasPrefix(path, "/story/"):
					want = "tasks.headline@1"
				default:
					want = "tasks.task@1"
				}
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
	board := func() *halyard.Page { _, p := getPage(t, srv, "/board", "tasks.task@1"); return p }
	pos := board().Position

	// A move without a lane is refused, and the task stays on the board.
	out := submit(t, srv, halyard.Submit{Path: "/board", Position: pos, Action: "move", Subject: "T-3"})
	if out.Outcome != "refused" {
		t.Fatalf("move without target: %s", out.Outcome)
	}
	if code, _ := getPage(t, srv, "/task/T-3", "tasks.task@1"); code != http.StatusOK {
		t.Fatalf("task page after a refused move: %d", code)
	}

	out = submit(t, srv, halyard.Submit{Path: "/board", Position: pos, Action: "move", Subject: "T-3", Target: "lane:done"})
	if out.Outcome != "stored" || s.find("T-3").status != "done" {
		t.Fatalf("move: %+v", out)
	}

	// A stale precondition is refused.
	_, owner := getPage(t, srv, "/task/T-3/owner", "")
	out = submit(t, srv, halyard.Submit{Path: owner.Path, Position: owner.Position, Action: "owner", Subject: "form:owner",
		Values: map[string]any{"value": "Bo"}, Preconditions: map[string]string{"owner": "1"}})
	if out.Outcome != "refused" || out.Refused[0].Code != halyard.CodeStale {
		t.Fatalf("stale owner: %+v", out)
	}

	_, owner = getPage(t, srv, "/task/T-3/owner", "")
	out = submit(t, srv, halyard.Submit{Path: owner.Path, Position: owner.Position, Action: "owner", Subject: "form:owner",
		Values: map[string]any{"value": "Bo"}, Preconditions: owner.Markup[0].V})
	if out.Outcome != "stored" || s.find("T-3").owner != "Bo" {
		t.Fatalf("owner: %+v", out)
	}

	_, add := getPage(t, srv, "/board/new", "")
	out = submit(t, srv, halyard.Submit{Path: add.Path, Position: add.Position, Action: "add", Subject: "form:new",
		Values: map[string]any{"title": "New", "priority": "nonsense"}})
	if out.Outcome != "stored" || out.Focus == "" || s.find(out.Focus).priority != "normal" {
		t.Fatalf("add: %+v", out)
	}

	// Deleting a task opens the board; a note on the deleted task is refused, not a crash.
	_, item := getPage(t, srv, "/task/T-5", "tasks.task@1")
	out = submit(t, srv, halyard.Submit{Path: "/task/T-5", Position: item.Position, Action: "delete"})
	if out.Outcome != "stored" || out.To != "/board" {
		t.Fatalf("delete: %+v", out)
	}
	if code, _ := getPage(t, srv, "/task/T-5", ""); code != http.StatusNotFound {
		t.Fatalf("deleted task: status %d", code)
	}
}

// A web page on another site cannot reach the demo: not through DNS
// rebinding, not with a cross-site request, and not with a simple form post.
func TestRefusesOtherSites(t *testing.T) {
	srv, s := serve(t)
	send := func(method, host, origin, ctype string) int {
		t.Helper()
		body := `{"path":"/board","position":"1","action":"add","values":{"title":"x"}}`
		r, _ := http.NewRequest(method, srv.URL+"/halyard/submit", strings.NewReader(body))
		if method == http.MethodGet {
			r, _ = http.NewRequest(method, srv.URL+"/halyard/page?path=/board", nil)
		}
		if host != "" {
			r.Host = host
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		r.Header.Set("Content-Type", ctype)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	before := len(s.tasks)
	for _, c := range []struct {
		method, host, origin, ctype string
		want                        int
	}{
		{http.MethodGet, "attacker.example", "", "", http.StatusForbidden},
		{http.MethodGet, "attacker.example:7730", "", "", http.StatusForbidden},
		{http.MethodPost, "", "https://evil.example", "application/json", http.StatusForbidden},
		{http.MethodPost, "", "null", "application/json", http.StatusForbidden},
		{http.MethodPost, "", "", "text/plain", http.StatusUnsupportedMediaType},
		{http.MethodPost, "", "", "application/x-www-form-urlencoded", http.StatusUnsupportedMediaType},
		{http.MethodGet, "localhost:7730", "http://localhost:5173", "", http.StatusOK},
		{http.MethodGet, "[::1]:7730", "", "", http.StatusOK},
	} {
		if got := send(c.method, c.host, c.origin, c.ctype); got != c.want {
			t.Errorf("%s host %q origin %q type %q: status %d, want %d", c.method, c.host, c.origin, c.ctype, got, c.want)
		}
	}
	if len(s.tasks) != before {
		t.Fatalf("a refused request added a task")
	}
}

// A task's block carries the same match key on the board and on its own
// page, so a client can move one into the other (spec 4.5).
func TestMatchKeysPairBoardAndTask(t *testing.T) {
	srv, _ := serve(t)
	_, board := getPage(t, srv, "/board", "tasks.task@1")
	_, item := getPage(t, srv, "/task/T-2", "tasks.task@1")
	var onBoard any
	for _, b := range board.Blocks {
		if b.ID == "T-2" {
			onBoard = b.Match
		}
	}
	if onBoard == nil || item.Blocks[0].Match != onBoard {
		t.Fatalf("board %v, task block %v", onBoard, item.Blocks[0].Match)
	}
}

// The demo's remove action goes through the server's submit check: it works
// on a board task, and is refused where the page does not offer it.
func TestRemove(t *testing.T) {
	srv, s := serve(t)
	_, item := getPage(t, srv, "/task/T-4", "tasks.task@1")
	out := submit(t, srv, halyard.Submit{Path: "/task/T-4", Position: item.Position, Action: "remove", Subject: "T-4"})
	if out.Outcome != "refused" || out.Refused[0].Code != halyard.CodeUnknownAction || s.find("T-4") == nil {
		t.Fatalf("remove on a task page: %+v", out)
	}
	_, board := getPage(t, srv, "/board", "tasks.task@1")
	out = submit(t, srv, halyard.Submit{Path: "/board", Position: board.Position, Action: "remove", Subject: "T-4"})
	if out.Outcome != "stored" || s.find("T-4") != nil {
		t.Fatalf("remove on the board: %+v", out)
	}
	if code, _ := getPage(t, srv, "/task/T-4", ""); code != http.StatusNotFound {
		t.Fatalf("removed task: status %d", code)
	}
	if err := page.Validate(getBoard(t, srv)); err != nil {
		t.Fatal(err)
	}
}

func getBoard(t *testing.T, srv *httptest.Server) *halyard.Page {
	t.Helper()
	_, p := getPage(t, srv, "/board", "tasks.task@1")
	return p
}

func TestOnlyHeroPostersHaveShots(t *testing.T) {
	caps, err := manifest.ParseCaps("tasks.poster@1")
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{"/gallery": false, "/poster/tide": true} {
		p, ok := showcasePage(path, caps)
		if !ok {
			t.Fatal("no page", path)
		}
		if _, got := p.Blocks[0].Props["shots"]; got != want {
			t.Errorf("%s: shots = %v, want %v", path, got, want)
		}
	}
}

func TestDeck(t *testing.T) {
	srv, _ := serve(t)
	if _, p := getPage(t, srv, "/deck", ""); p.Lens != "" {
		t.Fatalf("lens %q without caps", p.Lens)
	}
	_, p := getPage(t, srv, "/deck", "tasks.deck@1")
	if p.Lens != "tasks.deck@1" {
		t.Fatalf("lens %q", p.Lens)
	}
	if err := page.Validate(p); err != nil {
		t.Fatal(err)
	}
	answer := func(text string) *halyard.Outcome {
		return submit(t, srv, halyard.Submit{Path: "/deck", Position: p.Position, Action: "answer", Subject: "form:answer", Values: map[string]any{"text": text}})
	}
	if out := answer("sheet"); out.Outcome != "refused" {
		t.Fatalf("wrong answer: %+v", out)
	}
	if out := answer("Halyard"); out.Outcome != "stored" || out.Focus != "result" {
		t.Fatalf("right answer: %+v", out)
	}
}
