package tui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

func markList(t *testing.T, js string) halyard.MarkList {
	t.Helper()
	var l halyard.MarkList
	if err := json.Unmarshal([]byte(js), &l); err != nil {
		t.Fatal(err)
	}
	return l
}

// Clean removes bidi controls, so a mark after one moves back.
func TestCleanMarksRemapsOffsets(t *testing.T) {
	p := &halyard.Page{Halyard: halyard.Version, Path: "/p", Title: "T", Position: "1",
		Blocks: []halyard.Block{{ID: "b", Type: baseline.TypeEntryV1,
			Props: halyard.Props{"text": "a‮b token"},
			Marks: markList(t, `[{"id":"m","start":4,"end":9,"label":"x\u001b[31m\u2028\u0085"},
				{"id":"gone","start":1,"end":2,"label":"only the control"},
				{"id":"bad","start":9,"end":4,"label":"reversed"}]`)}}}
	got := halyard.Marks(&cleanPage(p).Blocks[0])
	if len(got) != 1 || got[0].ID != "m" || got[0].Start != 3 || got[0].End != 8 || got[0].Label != "x\ufffd[31m \ufffd" {
		t.Fatalf("marks %+v", got)
	}
	text := cleanPage(p).Blocks[0].Props["text"].(string)
	if s := string([]rune(text)[3:8]); s != "token" {
		t.Fatalf("covers %q", s)
	}
}

func TestMarkedUnderlinesOnlyThePassage(t *testing.T) {
	out := Marked("one two three", []halyard.Mark{{Start: 4, End: 7}, {Start: 5, End: 99}})
	if lipgloss.Width(out) != len("one two three") || !strings.HasPrefix(out, "one ") {
		t.Fatalf("text changed: %q", out)
	}
	if want := "one \x1b[4mtwo three\x1b[24m"; out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
	if Marked("abc", nil) != "abc" {
		t.Fatal("no marks changes the text")
	}
}

// The block menu lists each mark by label; choosing one offers its
// actions, and a mark action is sent with the mark as subject.
func TestAppMarkMenu(t *testing.T) {
	page := &halyard.Page{
		Halyard: halyard.Version, Path: "/doc", Title: "Doc", Position: "1",
		Blocks: []halyard.Block{{ID: "a", Type: baseline.TypeEntryV1, Label: "Alpha", Class: "blk",
			Props: halyard.Props{"text": "The token expires."},
			Marks: markList(t, `[{"id":"c1","start":4,"end":9,"label":"Ann asks","class":"own"},
				{"id":"c2","start":0,"end":3,"label":"Bob notes"}]`)}},
		Actions: []halyard.Action{
			{ID: "resolve", Kind: halyard.KindSubmit, Label: "Resolve", Scope: halyard.Scope{Level: halyard.LevelMark}},
			{ID: "comment", Kind: halyard.KindSubmit, Label: "Comment on text", Scope: halyard.Scope{Level: halyard.LevelGesture, Gesture: halyard.GestureQuote}},
		},
		Classes: map[string]halyard.Class{"blk": {Actions: []string{"comment"}}, "own": {Actions: []string{"resolve"}}},
	}
	var got []halyard.Submit
	h := newHarness(t, page, func(s *halyard.Submit) *halyard.Outcome {
		got = append(got, *s)
		return &halyard.Outcome{Outcome: halyard.Stored, Frame: &halyard.Frame{Position: "1", Reload: true}}
	})
	h.m.r.MarkContent = func(_ *halyard.Page, id string) string { return "Context for " + id }
	h.until("Alpha")
	h.key("a")
	screen := plain(h.until("notes"))
	if !strings.Contains(screen, "Bob notes") || !strings.Contains(screen, "Ann asks") || !strings.Contains(screen, "Comment on text") {
		t.Fatalf("menu:\n%s", screen)
	}
	// The quote twin first, then the marks in order.
	h.key("j")
	h.key("enter")
	if !strings.Contains(plain(h.until("Resolve")), "Context for c1") {
		t.Fatal("missing mark context")
	}
	h.key("enter")
	h.until("done.")
	if len(got) != 1 || got[0].Action != "resolve" || got[0].Subject != "c1" || got[0].Values != nil {
		t.Fatalf("submits %+v", got)
	}
	// The twin opens the passage view; enter without a selection sends
	// no values (spec 6.4).
	h.key("a")
	h.until("Bob notes")
	h.key("enter")
	if h.m.textSel == nil || !h.m.textSel.twin {
		t.Fatal("the twin did not open the passage view")
	}
	h.key("enter")
	h.until("done.")
	if len(got) != 2 || got[1].Action != "comment" || got[1].Subject != "a" || got[1].Values != nil {
		t.Fatalf("submits %+v", got)
	}
}

// The worst case: the most marks, each over the whole long text, and as
// many separate runs as the marks allow.
func TestMarkedWorstCase(t *testing.T) {
	text := strings.Repeat("ab", maxText/2)
	var whole, runs []halyard.Mark
	for i := range halyard.MaxMarks {
		whole = append(whole, halyard.Mark{Start: 0, End: len(text)})
		runs = append(runs, halyard.Mark{Start: 2 * i, End: 2*i + 1})
	}
	start := time.Now()
	for _, marks := range [][]halyard.Mark{whole, runs} {
		out := Marked(text, marks)
		if extra := len(out) - len(text); extra > (2*halyard.MaxMarks+1)*32 {
			t.Fatalf("output grew by %d bytes", extra)
		}
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("took %v", d)
	}
}
