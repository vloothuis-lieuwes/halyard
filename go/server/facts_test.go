package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// factsProvider serves pages with facts. With frame set, a submit returns
// a page frame with frame as its facts.
type factsProvider struct{ facts, frame []halyard.Fact }

func (factsProvider) Shell(context.Context) (*halyard.Shell, error) {
	return &halyard.Shell{Halyard: "2.1", Title: "App"}, nil
}

func (p factsProvider) Page(_ context.Context, path string, _ manifest.Caps) (*halyard.Page, error) {
	return &halyard.Page{Halyard: "2.1", Path: path, Title: "Item", Position: "1", Facts: p.facts,
		Blocks: []halyard.Block{{ID: "A", Type: "halyard.entry@1"}}}, nil
}

func (p factsProvider) Submit(ctx context.Context, s *halyard.Submit, caps manifest.Caps) (*halyard.Outcome, error) {
	if p.frame == nil {
		return &halyard.Outcome{Outcome: halyard.Stored}, nil
	}
	pg, _ := factsProvider{facts: p.frame}.Page(ctx, s.Path, caps)
	pg.Position = "2"
	return &halyard.Outcome{Outcome: halyard.Stored, Frame: &halyard.Frame{Position: "2", Page: pg}}, nil
}

// A page frame returned by a submit is checked against the budget too.
func TestSubmitFrameFactsBudget(t *testing.T) {
	one := []halyard.Fact{{Label: "A", Value: "1"}}
	five := []halyard.Fact{{Label: "A", Value: "1"}, {Label: "B", Value: "2"}, {Label: "C", Value: "3"},
		{Label: "D", Value: "4"}, {Label: "E", Value: "5"}}
	for name, tc := range map[string]struct {
		frame []halyard.Fact
		code  int
	}{"within": {one, 200}, "over": {five, 500}} {
		req := httptest.NewRequest("POST", "/submit", strings.NewReader(`{"path":"/i","position":"1","action":"save"}`))
		req.Header.Set("Content-Type", "application/json")
		w := serve(t, factsProvider{facts: one, frame: tc.frame}, Options{}, req)
		if w.Code != tc.code {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

func TestPageFactsBudget(t *testing.T) {
	four := []halyard.Fact{{Label: "A", Value: "1"}, {Label: "B", Value: "2"}, {Label: "C", Value: "3"},
		{Label: "D", Value: strings.Repeat("😀", 113)}}
	if err := halyard.CheckFactsBudget(four); err != nil {
		t.Fatalf("4 facts of 120 code points: %v", err)
	}
	w := serve(t, factsProvider{facts: four}, Options{Validate: true}, httptest.NewRequest("GET", "/page?path=/i", nil))
	var p halyard.Page
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || w.Code != 200 || len(p.Facts) != 4 {
		t.Fatalf("within the budget: %d %s", w.Code, w.Body)
	}
	for name, facts := range map[string][]halyard.Fact{
		"five facts":      append(four[:3:3], halyard.Fact{Label: "D", Value: "4"}, halyard.Fact{Label: "E", Value: "5"}),
		"121 code points": append(four[:3:3], halyard.Fact{Label: "D", Value: strings.Repeat("x", 114)}),
	} {
		if err := halyard.CheckFactsBudget(facts); !errors.Is(err, halyard.ErrFactsBudget) {
			t.Errorf("%s: %v", name, err)
		}
		w := serve(t, factsProvider{facts: facts}, Options{}, httptest.NewRequest("GET", "/page?path=/i", nil))
		if w.Code != 500 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

func TestCheckPageReportsFacts(t *testing.T) {
	p := &halyard.Page{Halyard: "2.1", Path: "/i", Title: "Item", Position: "1",
		Facts: []halyard.Fact{{Label: "Status", Value: "", Tone: "purple", Action: "nope"}}}
	got := strings.Join(CheckPage(manifest.BaselineCatalog(), manifest.Caps{}, p), "\n")
	if !strings.Contains(got, "facts: /facts/0/value: value") || !strings.Contains(got, "facts: /facts/0/tone: value") {
		t.Fatal(got)
	}
}
