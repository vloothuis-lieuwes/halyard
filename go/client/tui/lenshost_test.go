package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// hostRenderers registers t.strip@1 with keys for each view and, when
// forms is set, the forms it claims.
func hostRenderers(views *[]*testLens, keys func(l *testLens) map[string]func() tea.Cmd, forms func(*halyard.Page) []string) *Renderers {
	r := NewRenderers()
	r.Vocabulary(testManifest)
	Lens(r, "t.strip@1", func(*halyard.Page) bool { return true }, func(env LensEnv) LensView {
		l := &testLens{env: env}
		l.keys = keys(l)
		*views = append(*views, l)
		return l
	})
	if forms != nil {
		LensForms(r, "t.strip@1", forms)
	}
	return r
}

// tickPage is a page whose block a may be ticked.
func tickPage(confirm string, blocks ...halyard.Block) *halyard.Page {
	a := entry("a", "Alpha")
	a.Class = "c"
	p := testPage("/p", "P", append([]halyard.Block{a}, blocks...)...)
	p.Lens = "t.strip@1"
	p.Actions = []halyard.Action{tickAction(confirm)}
	p.Classes = map[string]halyard.Class{"c": {Actions: []string{"tick"}}}
	return p
}

func tickAction(confirm string) halyard.Action {
	return halyard.Action{ID: "tick", Label: "Tick", Kind: halyard.KindSubmit, Confirm: confirm,
		Scope: halyard.Scope{Level: halyard.LevelBlock}}
}

// submitResult records what a lens's then got.
type submitResult struct {
	calls int
	out   *halyard.Outcome
}

func submitKeys(a *halyard.Action, subject string, res *submitResult) func(l *testLens) map[string]func() tea.Cmd {
	return func(l *testLens) map[string]func() tea.Cmd {
		return map[string]func() tea.Cmd{"s": func() tea.Cmd {
			return l.env.Submit(a, subject, map[string]any{"task": "0", "done": "true"}, func(out *halyard.Outcome) tea.Cmd {
				res.calls++
				res.out = out
				return nil
			})
		}}
	}
}

func TestLensSubmitSendsValuesAndGivesOutcome(t *testing.T) {
	p := tickPage("")
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	var views []*testLens
	res := &submitResult{}
	h := newMulti(t, s, hostRenderers(&views, submitKeys(&p.Actions[0], "a", res), nil))
	h.until("LENS {Alpha}")
	h.key("s")
	h.wait(func() bool { return res.calls > 0 })
	if res.calls != 1 || res.out == nil || res.out.Outcome != halyard.Stored {
		t.Fatalf("then got %d calls, %+v", res.calls, res.out)
	}
	sub := s.lastSubmit()
	if sub.Action != "tick" || sub.Subject != "a" || sub.Values["task"] != "0" || sub.Values["done"] != "true" {
		t.Fatalf("sent %+v", sub)
	}
}

func TestLensSubmitConfirmCancelGivesNil(t *testing.T) {
	p := tickPage("Tick it?")
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	var views []*testLens
	res := &submitResult{}
	h := newMulti(t, s, hostRenderers(&views, submitKeys(&p.Actions[0], "a", res), nil))
	h.until("LENS {Alpha}")
	h.key("s")
	h.until("Tick it?")
	h.key("esc")
	if res.calls != 1 || res.out != nil {
		t.Fatalf("then got %d calls, %+v; want one nil", res.calls, res.out)
	}
	// Yes sends it.
	h.key("s")
	h.until("Tick it?")
	h.key("j")
	h.key("enter")
	h.wait(func() bool { return res.calls == 2 })
	if res.out == nil || s.lastSubmit().Action != "tick" {
		t.Fatalf("not sent after yes: %+v", res.out)
	}
}

func TestLensSubmitRefusesActionNotOffered(t *testing.T) {
	p := tickPage("", entry("b", "Beta"))
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	var views []*testLens
	res := &submitResult{}
	// The class of b does not list the tick.
	h := newMulti(t, s, hostRenderers(&views, submitKeys(&p.Actions[0], "b", res), nil))
	h.until("LENS {Alpha}")
	h.key("s")
	if res.calls != 1 || res.out != nil {
		t.Fatalf("then got %d calls, %+v; want one nil", res.calls, res.out)
	}
	h.until("not available")
	if len(s.submits) != 0 {
		t.Fatalf("sent %+v", s.submits)
	}
}

func TestLensPrompt(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"))
	p.Lens = "t.strip@1"
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	var views []*testLens
	var got []string
	keys := func(l *testLens) map[string]func() tea.Cmd {
		return map[string]func() tea.Cmd{"3": func() tea.Cmd {
			return l.env.Prompt("Hours", "1", func(v string) tea.Cmd { got = append(got, v); return nil })
		}}
	}
	h := newMulti(t, s, hostRenderers(&views, keys, nil))
	h.until("LENS {Alpha}")
	h.key("3")
	h.until("Hours")
	h.key("5")
	h.key("enter")
	h.wait(func() bool { return len(got) > 0 })
	if got[0] != "15" {
		t.Fatalf("prompt gave %q", got)
	}
	// Esc closes it without an answer.
	h.key("3")
	h.until("Hours")
	h.key("esc")
	if h.m.form != nil || len(got) != 1 {
		t.Fatalf("esc: form %v, answers %q", h.m.form, got)
	}
}

// laneFormPage is a page with one form per lane, as a board's quick add.
func laneFormPage(forms ...string) *halyard.Page {
	p := testPage("/p", "P", entry("a", "Alpha"))
	p.Lens = "t.strip@1"
	for _, f := range forms {
		in := "in-" + f
		p.Blocks = append(p.Blocks, inputBlock(in, "Title", halyard.Props{"name": "title"}))
		p.Markup = append(p.Markup, halyard.Markup{ID: f, Kind: "halyard.form@1", Label: "Add", Start: in, End: in})
		p.Actions = append(p.Actions, halyard.Action{ID: "add-" + f, Label: "Add", Kind: halyard.KindSubmit, Form: f, Scope: formScope(f)})
	}
	return p
}

func TestLensFormsClaim(t *testing.T) {
	noKeys := func(*testLens) map[string]func() tea.Cmd { return nil }
	cases := []struct {
		name   string
		forms  []string
		claims func(*halyard.Page) []string
		lens   bool
	}{
		{"no claim", []string{"f1"}, nil, false},
		{"all claimed", []string{"f1", "f2"}, func(*halyard.Page) []string { return []string{"f1", "f2"} }, true},
		{"one unclaimed", []string{"f1", "f2"}, func(*halyard.Page) []string { return []string{"f1"} }, false},
		{"claim panics", []string{"f1"}, func(*halyard.Page) []string { panic("boom") }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := &server{pages: map[string]*halyard.Page{"/p": laneFormPage(c.forms...)}}
			s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
			var views []*testLens
			h := newMulti(t, s, hostRenderers(&views, noKeys, c.claims))
			screen := h.until("Alpha")
			if strings.Contains(screen, "LENS") != c.lens {
				t.Fatalf("lens drawn %v, want %v:\n%s", !c.lens, c.lens, screen)
			}
		})
	}
}

func TestLensEditForm(t *testing.T) {
	p := laneFormPage("f1")
	p.Blocks = append(p.Blocks, inputBlock("loose", "Loose", halyard.Props{"name": "loose"}))
	s := &server{pages: map[string]*halyard.Page{"/p": laneFormPage("f1")}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	var views []*testLens
	keys := func(l *testLens) map[string]func() tea.Cmd {
		return map[string]func() tea.Cmd{
			"1": func() tea.Cmd { return l.env.EditForm("f1") },
			"2": func() tea.Cmd { return l.env.EditForm("nope") },
		}
	}
	h := newMulti(t, s, hostRenderers(&views, keys, func(*halyard.Page) []string { return []string{"f1"} }))
	h.until("LENS {Alpha}")
	h.key("2")
	h.until("not available")
	h.key("1")
	h.wait(func() bool { return h.m.form != nil })
	h.key("N")
	h.key("enter")
	h.wait(func() bool { return s.lastSubmit().Action == "add-f1" })
	if sub := s.lastSubmit(); sub.Subject != "f1" || sub.Values["title"] != "N" {
		t.Fatalf("sent %+v", sub)
	}
	// A page with an input outside a claimed form drops the lens.
	s.mu.Lock()
	s.pages["/p"] = p
	s.mu.Unlock()
	h.m.open("/p", true)
	screen := h.until("Loose")
	if strings.Contains(screen, "LENS") {
		t.Fatal("lens drawn with an unclaimed input")
	}
}
