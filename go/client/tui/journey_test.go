package tui

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/journey"
)

func TestPortableJourney(t *testing.T) {
	path := os.Getenv("HALYARD_JOURNEY")
	if path == "" {
		path = "../../../spec/client-journey.json"
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var j journey.Journey
	if err = json.Unmarshal(data, &j); err != nil {
		t.Fatal(err)
	}
	if j.Version != 1 || len(j.Events) != 4 {
		t.Fatal("expected two creates")
	}
	if err := ReplayJourney(t.Context(), j, nil, 100, 30, func(e journey.Interaction, screen, selected string) error {
		if e.Submit != nil && !strings.Contains(plain(screen), e.Submit.Values["title"].(string)) {
			return errors.New("created title not visible")
		}
		if selected == "" {
			return errors.New("no selection")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// The harness serializes reads and writes to the fixture under its server lock.
	board := j.Events[0].Before
	var sent submits
	ui := routedHarness(t, board, func(path string) *h.Page {
		if path == board.Path {
			return board
		}
		return j.Events[min(len(sent.all())*2, len(j.Events)-2)].After
	}, func(s *h.Submit) *h.Outcome {
		if len(sent.all()) >= len(j.Events)/2 {
			t.Error("unexpected extra submit")
			return &h.Outcome{Outcome: h.Refused}
		}
		event := j.Events[len(sent.all())*2+1]
		sent.add(s)
		board = event.After
		return event.Outcome
	}, 0, nil)
	ui.untilStatic()
	for i, e := range j.Events {
		pv := ui.m.top()
		if pv.snap.Page.Path != e.Before.Path || pv.snap.Page.Position != e.Before.Position {
			t.Fatalf("step %d: unexpected page", i+1)
		}
		switch e.Step.Action {
		case "new":
			idx := slices.IndexFunc(pv.page.Actions, func(a h.Action) bool { return a.ID == e.Step.Action })
			if idx < 0 {
				t.Fatal("missing action")
			}
			ui.run(ui.m.perform(pv, &pv.page.Actions[idx], ""))
			ui.until("New task")
			ui.untilStatic()
		case "add":
			ui.key("enter")
			ui.until("tab next")
			title := e.Step.Values["title"].(string)
			for _, r := range title {
				ui.key(string(r))
			}
			ui.key("enter")
			ui.until("Try magic move")
			ui.until(title)
			got := sent.all()
			if len(got) != i/2+1 || !reflect.DeepEqual(got[len(got)-1], *e.Submit) {
				t.Fatalf("step %d: %+v want %+v", i+1, got, e.Submit)
			}
		default:
			t.Fatalf("unsupported action %s", e.Step.Action)
		}
		if !slices.Equal(ui.m.screens(), e.Stack) {
			t.Fatalf("stack %v", ui.m.screens())
		}
	}
}

func TestPortableRefusal(t *testing.T) {
	data, err := os.ReadFile("../../../spec/client-refusal.json")
	if err != nil {
		t.Fatal(err)
	}
	var j journey.Journey
	if err = json.Unmarshal(data, &j); err != nil {
		t.Fatal(err)
	}
	var labels []string
	if err = ReplayJourney(t.Context(), j, nil, 80, 24, func(e journey.Interaction, screen, selected string) error {
		labels = append(labels, e.After.Blocks[0].Label)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(labels, []string{"Alpha", "Alpha saved", "Alpha corrected"}) {
		t.Fatal(labels)
	}
}

func TestPortableApp(t *testing.T) {
	path := os.Getenv("HALYARD_APP_JOURNEY")
	if path == "" {
		t.Skip("set HALYARD_APP_JOURNEY to an app transcript")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var j journey.Journey
	if err = json.Unmarshal(data, &j); err != nil {
		t.Fatal(err)
	}
	if err = ReplayJourney(t.Context(), j, nil, 100, 30, func(journey.Interaction, string, string) error { return nil }); err != nil {
		t.Fatal(err)
	}
}
