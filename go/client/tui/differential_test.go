package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	h "github.com/vloothuis-lieuwes/halyard/go"
)

func TestDifferentialMoves(t *testing.T) {
	var journey struct {
		Page  h.Page
		Step  struct{ Action, Subject, Target string }
		Cases []struct {
			Name, Lane, Detail string
			Answer             h.Outcome
		}
	}
	data, err := os.ReadFile("../../../spec/client-moves.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &journey); err != nil {
		t.Fatal(err)
	}
	var rows [][]string
	for _, c := range journey.Cases {
		var sent submits
		ui := newHarness(t, &journey.Page, func(s *h.Submit) *h.Outcome { sent.add(s); return &c.Answer })
		ui.untilStatic()
		ui.key("d")
		ui.until("enter choose")
		ui.key("j")
		ui.key("enter")
		if c.Detail == "" {
			ui.until("done.")
		} else {
			ui.until("✗")
		}
		got := sent.all()
		if len(got) != 1 {
			t.Fatalf("%s: %v", c.Name, got)
		}
		s := got[0]
		snap := ui.m.top().snap
		lane, detail := "", ""
		for _, m := range snap.Page.Markup {
			if m.Start == s.Subject {
				lane = m.ID
			}
		}
		if len(snap.Problems) > 0 {
			detail = snap.Problems[0].Detail
		}
		label := snap.Page.Blocks[0].Label
		rows = append(rows, []string{c.Name, s.Path, s.Position, s.Action, s.Subject, s.Target, lane, detail, label})
		want := journey.Page.Blocks[0].Label
		if c.Answer.Frame != nil {
			want = c.Answer.Frame.Page.Blocks[0].Label
		}
		if label != want || s.Position != journey.Page.Position {
			t.Fatal(rows)
		}
		if s.Path != journey.Page.Path || s.Action != journey.Step.Action || s.Subject != journey.Step.Subject || s.Target != journey.Step.Target || lane != c.Lane || detail != c.Detail || snap.Pending != 0 {
			t.Fatal(rows)
		}
	}
	if dir := os.Getenv("HALYARD_DIFF_DIR"); dir != "" {
		data, err = json.Marshal(rows)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, "tui.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
