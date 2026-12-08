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

func woken(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func TestHubTopics(t *testing.T) {
	var h Hub
	all, c1 := h.Subscribe()
	board, c2 := h.Subscribe("ticket")
	other, c3 := h.Subscribe("bug")
	defer c1()
	defer c2()
	defer c3()

	h.Notify("ticket")
	if !woken(all) || !woken(board) || woken(other) {
		t.Fatal("topic notify woke the wrong streams")
	}
	h.Notify()
	if !woken(all) || !woken(board) || !woken(other) {
		t.Fatal("broadcast did not wake every stream")
	}
	h.Notify("ticket")
	h.Notify("ticket")
	if !woken(board) || woken(board) {
		t.Fatal("wake-ups did not coalesce")
	}
	c3()
	h.Notify("bug")
	if woken(other) {
		t.Fatal("cancelled subscriber woken")
	}
}

type submitProvider struct{ topics []string }

func (submitProvider) Shell(context.Context) (*halyard.Shell, error) { return &halyard.Shell{}, nil }

func (submitProvider) Page(_ context.Context, path string, _ manifest.Caps) (*halyard.Page, error) {
	return &halyard.Page{Halyard: "2.0", Path: path, Position: "1"}, nil
}

func (p submitProvider) Submit(_ context.Context, s *halyard.Submit, _ manifest.Caps) (*halyard.Outcome, error) {
	if s.Action == "refuse" {
		return &halyard.Outcome{Outcome: halyard.Refused, Topics: p.topics}, nil
	}
	return &halyard.Outcome{Outcome: halyard.Stored, Topics: p.topics}, nil
}

func submit(t *testing.T, h *Hub, topics []string, body string) string {
	t.Helper()
	srv, err := Handler(submitProvider{topics: topics}, Options{Hub: h})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/submit", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("submit: %d %s", w.Code, w.Body)
	}
	return w.Body.String()
}

func TestSubmitNotifiesOutcomeTopics(t *testing.T) {
	var h Hub
	all, c1 := h.Subscribe()
	board, c2 := h.Subscribe("ticket:1", "tickets")
	other, c3 := h.Subscribe("bug:2")
	defer c1()
	defer c2()
	defer c3()

	body := submit(t, &h, []string{"tickets"}, `{"path":"/t","action":"store","topics":["bug:2"]}`)
	if !woken(all) || !woken(board) || woken(other) {
		t.Fatal("stored submit with topics woke the wrong streams")
	}
	if strings.Contains(body, "topics") || strings.Contains(body, "tickets") {
		t.Fatalf("topics sent on the wire: %s", body)
	}

	submit(t, &h, nil, `{"path":"/t","action":"store"}`)
	if !woken(all) || !woken(board) || !woken(other) {
		t.Fatal("stored submit without topics did not wake every stream")
	}

	submit(t, &h, []string{"tickets"}, `{"path":"/t","action":"refuse"}`)
	if woken(all) || woken(board) || woken(other) {
		t.Fatal("refused submit woke a stream")
	}
}

func TestOutcomeTopicsNotDecoded(t *testing.T) {
	var out halyard.Outcome
	if err := json.Unmarshal([]byte(`{"outcome":"stored","topics":["x"]}`), &out); err != nil {
		t.Fatal(err)
	}
	if out.Topics != nil {
		t.Fatalf("decoded topics: %v", out.Topics)
	}
}
