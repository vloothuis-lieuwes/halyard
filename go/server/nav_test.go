package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

type navProvider struct{ screens *[]halyard.Screen }

func (navProvider) Shell(context.Context) (*halyard.Shell, error) { return &halyard.Shell{}, nil }

func (navProvider) Page(_ context.Context, path string, _ manifest.Caps) (*halyard.Page, error) {
	page := halyard.Scope{Level: halyard.LevelPage}
	return &halyard.Page{Halyard: "2.0", Path: path, Position: "1", Actions: []halyard.Action{
		{ID: "done", Kind: halyard.KindDismiss, Label: "Done", Scope: page},
		{ID: "back", Kind: halyard.KindDismiss, Label: "Back", Scope: page, Until: "/p"},
		{ID: "new", Kind: halyard.KindOpen, Label: "New", Scope: page, To: "/n", Intent: halyard.IntentTask},
		{ID: "notify", Kind: "d.permission@1", Label: "Notify", Scope: page},
	}}, nil
}

func (p navProvider) Submit(_ context.Context, s *halyard.Submit, _ manifest.Caps) (*halyard.Outcome, error) {
	*p.screens = s.Screens()
	return &halyard.Outcome{Outcome: halyard.Stored, Dismiss: true, Until: "/p"}, nil
}

func navServe(t *testing.T, req *http.Request) (map[string]any, []halyard.Screen) {
	t.Helper()
	var screens []halyard.Screen
	srv, err := Handler(navProvider{&screens}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", req.URL, w.Code, w.Body)
	}
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out, screens
}

func navSubmit(t *testing.T, caps, body string) (map[string]any, []halyard.Screen) {
	t.Helper()
	req := httptest.NewRequest("POST", "/submit"+caps, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return navServe(t, req)
}

func actionsJSON(p map[string]any) string {
	b, _ := json.Marshal(p["actions"])
	return string(b)
}

func TestNavFallbackWithoutCap(t *testing.T) {
	p, _ := navServe(t, httptest.NewRequest("GET", "/page?path=/x", nil))
	want := `[{"id":"back","kind":"open","label":"Back","scope":{"level":"page"},"to":"/p"},{"id":"new","kind":"open","label":"New","scope":{"level":"page"},"to":"/n"}]`
	if got := actionsJSON(p); got != want {
		t.Fatalf("actions without nav@1:\n got %s\nwant %s", got, want)
	}
	out, _ := navSubmit(t, "", `{"path":"/x","action":"save"}`)
	if out["to"] != "/p" || out["dismiss"] != nil || out["until"] != nil {
		t.Fatalf("outcome without nav@1: %v", out)
	}
	if frame, _ := out["frame"].(map[string]any); !strings.Contains(actionsJSON(frame["page"].(map[string]any)), `"to":"/p"`) {
		t.Fatalf("frame page without fallback: %v", frame)
	}
}

func TestNavWithCap(t *testing.T) {
	p, _ := navServe(t, httptest.NewRequest("GET", "/page?path=/x&caps=nav@1", nil))
	if got := actionsJSON(p); !strings.Contains(got, `"id":"done"`) || !strings.Contains(got, `"intent":"task"`) || strings.Contains(got, "notify") {
		t.Fatalf("actions with nav@1: %s", got)
	}
	p, _ = navServe(t, httptest.NewRequest("GET", "/page?path=/x&caps=nav@1,d.permission@1", nil))
	if got := actionsJSON(p); !strings.Contains(got, `"id":"notify"`) {
		t.Fatalf("a vocabulary kind in the caps is left out: %s", got)
	}
	out, screens := navSubmit(t, "?caps=nav@1", `{"path":"/x","action":"save","stack":[{"path":"/p"},{"path":"/x","intent":"task"}]}`)
	if out["dismiss"] != true || out["until"] != "/p" || out["to"] != nil {
		t.Fatalf("outcome with nav@1: %v", out)
	}
	if len(screens) != 2 || screens[1].Intent != halyard.IntentTask {
		t.Fatalf("screens: %v", screens)
	}
}

func TestBadStackDoesNotFailSubmit(t *testing.T) {
	_, screens := navSubmit(t, "?caps=nav@1", `{"path":"/x","action":"save","stack":"x"}`)
	if screens != nil {
		t.Fatalf("screens from a bad stack: %v", screens)
	}
}
