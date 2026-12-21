package explore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

type fixture struct {
	session.Client
	page   func(string) *h.Page
	submit func(*h.Submit) *h.Outcome
}

func (f fixture) Page(_ context.Context, path string) (*h.Page, error)      { return f.page(path), nil }
func (f fixture) Submit(_ context.Context, s *h.Submit) (*h.Outcome, error) { return f.submit(s), nil }
func pageAt(path string, actions ...h.Action) *h.Page {
	return &h.Page{Halyard: h.Version, Path: path, Position: "1", Title: "Test", Blocks: []h.Block{}, Actions: actions}
}
func pageAction(id, kind, to string) h.Action {
	return h.Action{ID: id, Label: id, Kind: kind, Scope: h.Scope{Level: h.LevelPage}, To: to}
}
func config(f fixture) Config { return Config{Clients: []session.Client{f}, Home: "/"} }

func TestExploreReplay(t *testing.T) {
	f := fixture{page: func(path string) *h.Page {
		if path == "/" {
			return pageAt(path, pageAction("write", h.KindSubmit, ""), pageAction("go", h.KindOpen, "/form"))
		}
		p := pageAt(path, pageAction("query", h.KindOpen, "/results"))
		p.Actions[0].Form = "form"
		p.Blocks = []h.Block{{ID: "q", Label: "Search", Type: baseline.TypeInputV1, Props: h.Props{"name": "q", "input": "text", "required": true}}}
		p.Markup = []h.Markup{{ID: "form", Label: "Filter", Kind: baseline.TypeFormV1, Start: "q", End: "q"}}
		return p
	}}
	c := config(f)
	c.Generate = func(*rand.Rand, *h.Page, action.FormInput) (any, bool) { return "a & b", true }
	a, err := c.Explore(t.Context(), 42, 40)
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.Explore(t.Context(), 42, 40)
	if err != nil || !reflect.DeepEqual(a, b) {
		t.Fatal("not deterministic", err)
	}
	if !slices.ContainsFunc(a.Trace.Steps, func(s Step) bool { return s.From == "/results?q=a%20%26%20b" }) {
		t.Fatal("no query", a.Trace)
	}
	data, _ := json.Marshal(a.Trace)
	var trace Trace
	if err = json.Unmarshal(data, &trace); err != nil {
		t.Fatal(err)
	}
	c.Generate = nil
	replay, err := c.Replay(t.Context(), trace)
	if err != nil || !reflect.DeepEqual(a.Coverage, replay.Coverage) {
		t.Fatal("replay", err)
	}
	if _, err = c.Replay(t.Context(), Trace{Steps: []Step{{Action: "write"}}}); !errors.Is(err, ErrDiverged) {
		t.Fatal("replay bypassed write guard", err)
	}
}

func TestShrinkCreatedIdentity(t *testing.T) {
	var id string
	var resets int
	f := fixture{page: func(path string) *h.Page {
		if path == "/" {
			return pageAt(path, pageAction("create", h.KindSubmit, ""))
		}
		return pageAt(path, pageAction("finish:"+id, h.KindOpen, "/done"))
	}, submit: func(*h.Submit) *h.Outcome {
		return &h.Outcome{Outcome: h.Stored, To: "/item/" + id, Choice: &h.Choice{Value: "item:" + id}}
	}}
	c := config(f)
	c.Write = true
	c.Reset = func(context.Context) error { resets++; id = fmt.Sprintf("i%d", resets); return nil }
	c.Properties = func() []Property {
		created := false
		return []Property{{"completion", func(_ context.Context, e Event) error {
			if e.Step.Action == "create" {
				created = true
			}
			if created && e.After.Path == "/done" {
				return errors.New("injected defect")
			}
			return nil
		}}}
	}
	trace := Trace{Steps: []Step{{Op: "refresh"}, {Action: "create", Choice: "item:original", To: "/item/original"}, {Op: "refresh"}, {Action: "finish:original", From: "/item/original"}}}
	rep, err := c.Replay(t.Context(), trace)
	if err == nil || rep.Failure != "property/completion" {
		t.Fatal(rep, err)
	}
	short, err := c.Shrink(t.Context(), rep)
	if err != nil || len(short.Steps) != 2 {
		t.Fatal(short, err)
	}
	got, err := c.Replay(t.Context(), short)
	if err == nil || got.Failure != rep.Failure || resets < 4 {
		t.Fatal(got, err)
	}
}

func TestInterleavedAutosave(t *testing.T) {
	version := map[string]string{"title": "1", "status": "1"}
	var submits []*h.Submit
	f := fixture{}
	f.page = func(path string) *h.Page {
		p := pageAt(path, pageAction("save", h.KindSubmit, ""))
		p.Position = version["title"] + version["status"]
		p.Actions[0].Form = "f"
		p.Actions[0].Commit = "change"
		p.Actions[0].Touches = []string{"title", "status"}
		for _, name := range p.Actions[0].Touches {
			p.Blocks = append(p.Blocks, h.Block{ID: name, Label: name, Type: baseline.TypeInputV1, Props: h.Props{"name": name, "input": "text", "value": version[name]}})
		}
		p.Markup = []h.Markup{{ID: "f", Kind: baseline.TypeFormV1, Label: "Task", Start: "title", End: "status", V: map[string]string{"title": version["title"], "status": version["status"]}}}
		return p
	}
	f.submit = func(s *h.Submit) *h.Outcome {
		submits = append(submits, s)
		for name, v := range s.Values {
			if s.Preconditions[name] != version[name] {
				return &h.Outcome{Outcome: h.Refused, Refused: []h.Problem{{Code: h.CodeStale}}}
			}
			version[name] = v.(string)
		}
		p := f.page("/")
		return &h.Outcome{Outcome: h.Stored, Frame: &h.Frame{Position: p.Position, Page: p}}
	}
	c := config(f)
	c.Clients = append(c.Clients, f)
	c.Write = true
	c.Fresh = true
	change := func(actor int, name, value string) Step {
		return Step{Actor: actor, Action: "save", Subject: "f", Change: name, Values: map[string]any{name: value}}
	}
	rep, err := c.Replay(t.Context(), Trace{Steps: []Step{change(0, "title", "2"), change(1, "status", "2"), change(0, "status", "3")}})
	if err != nil || rep.Coverage.Results["stored"] != 2 || rep.Coverage.Results["refused/stale"] != 1 {
		t.Fatal(rep, err)
	}
	for _, s := range submits {
		if len(s.Preconditions) != 1 || len(s.Values) != 1 {
			t.Fatal(s)
		}
	}
}

func TestFrameMismatch(t *testing.T) {
	f := fixture{page: func(p string) *h.Page { return pageAt(p, pageAction("save", h.KindSubmit, "")) }, submit: func(*h.Submit) *h.Outcome {
		p := pageAt("/")
		p.Position = "2"
		return &h.Outcome{Outcome: h.Stored, Frame: &h.Frame{Position: "3", Page: p}}
	}}
	c := config(f)
	c.Write = true
	rep, err := c.Replay(t.Context(), Trace{Steps: []Step{{Action: "save"}}})
	if err == nil || rep.Failure == "" {
		t.Fatal("missed malformed frame")
	}
}

func TestDropBulkAndConfirmation(t *testing.T) {
	f := fixture{page: func(path string) *h.Page {
		move := h.Action{ID: "move", Label: "Move", Kind: h.KindSubmit, Many: true, Confirm: "Move?", Touches: []string{"lane"}, Scope: h.Scope{Level: h.LevelGesture, Gesture: h.GestureDrop}}
		p := pageAt(path, move)
		p.Classes = map[string]h.Class{"card": {Drop: []string{"lane"}}}
		for _, id := range []string{"a", "b"} {
			p.Blocks = append(p.Blocks, h.Block{ID: id, Label: id, Type: baseline.TypeEntryV1, Class: "card", V: map[string]string{"lane": id}})
		}
		p.Markup = []h.Markup{{ID: "lane", Kind: "halyard.section@1", Start: "a", End: "b", Label: "Next"}}
		return p
	}}
	var got []*h.Submit
	f.submit = func(s *h.Submit) *h.Outcome { got = append(got, s); return &h.Outcome{Outcome: h.Stored} }
	c := config(f)
	c.Write = true
	trace := Trace{Steps: []Step{{Action: "move", Subject: "a", Target: "lane"}, {Action: "move", Subjects: []string{"a", "b"}, Target: "lane"}}}
	if _, err := c.Replay(t.Context(), trace); !errors.Is(err, ErrDiverged) || len(got) != 0 {
		t.Fatal(err)
	}
	c.Confirm = true
	if _, err := c.Replay(t.Context(), trace); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Preconditions["lane"] != "a" || got[1].SubjectPreconditions["b"]["lane"] != "b" || got[1].Target != "lane" {
		t.Fatal(got)
	}
}

func TestPickerFailureDoesNotSubmitOnReplay(t *testing.T) {
	broken := true
	f := fixture{page: func(path string) *h.Page {
		if path == "/pick" {
			p := pageAt(path)
			if broken {
				p.Path = "/wrong"
			}
			return p
		}
		p := pageAt(path, pageAction("save", h.KindSubmit, ""))
		p.Actions[0].Form = "form"
		p.Blocks = []h.Block{{ID: "project", Label: "Project", Type: baseline.TypeInputV1, Props: h.Props{"name": "project", "input": "relation", "required": true, "source": "/pick"}}}
		p.Markup = []h.Markup{{ID: "form", Label: "Edit", Kind: baseline.TypeFormV1, Start: "project", End: "project"}}
		return p
	}}
	c := config(f)
	c.Write = true
	c.Allow = func(_ *h.Page, s Step) bool { return s.Action == "save" }
	rep, err := c.Explore(t.Context(), 1, 1)
	if err == nil || rep.Failure == "" || rep.Trace.Steps[0].Lookup != "project" {
		t.Fatal(rep, err)
	}
	if got, err := c.Replay(t.Context(), rep.Trace); err == nil || got.Failure != rep.Failure {
		t.Fatal(got, err)
	}
	broken = false
	if _, err := c.Replay(t.Context(), rep.Trace); err != nil {
		t.Fatal(err)
	}
}

func TestJourneyPropertyShrinks(t *testing.T) {
	c := campaignApp("")
	c.CheckJourney = func(_ context.Context, j *Journey) (string, error) {
		for _, e := range j.Events {
			if e.Submit != nil && e.Submit.Action == "add" {
				return "native/add", nil
			}
		}
		return "", nil
	}
	trace := Trace{Seed: ^uint64(0), Steps: []Step{{Action: "help", Actor: 1}, {Op: "back", Actor: 1}, {Action: "open"}, {Action: "add"}}}
	report, err := c.Replay(t.Context(), trace)
	if err == nil || report.Failure != "journey/native/add" || report.Journey.Seed != "18446744073709551615" {
		t.Fatal(report, err)
	}
	reduced, err := c.Shrink(t.Context(), report)
	if err != nil || len(reduced.Steps) != 2 {
		t.Fatal(reduced, err)
	}
	c.CheckJourney = func(context.Context, *Journey) (string, error) { return "", errors.New("runner unavailable") }
	report, err = c.Replay(t.Context(), trace)
	if err == nil || report.Failure != "" {
		t.Fatal("harness errors must not shrink", report, err)
	}
}
