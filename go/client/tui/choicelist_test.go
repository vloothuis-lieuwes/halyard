package tui

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

const question = "Which hormone do the testes make?"

// addPick registers the choice list acme.pick and the decoration that
// marks its choices.
func addPick(r *Renderers) {
	m, err := manifest.Parse([]byte(`{"halyardManifest":1,"vocabulary":"acme",
		"decorations":{"grade@1":{"doc":"Marks a wrong choice.","appliesTo":["halyard.input@1"],
			"props":{"wrong":{"type":"string","default":"","doc":"Value."}}}}}`))
	if err != nil {
		panic(err)
	}
	r.Vocabulary(m)
	Decoration(r, "acme.grade@1")
	Input(r, "acme.pick", InputControl{Choices: true, Marks: func(decor []page.Decorated) map[string]ChoiceMark {
		out := map[string]ChoiceMark{}
		for _, d := range decor {
			out[d.Props["wrong"].(string)] = ChoiceMark{Glyph: "✗\x1b[2J", Style: lipgloss.NewStyle().Foreground(lipgloss.Color("#aa0000"))}
		}
		return out
	}})
}

// pickPage has a form with a choice list, whose label is the input's, and
// then a form with two inputs. auto gives the first an autosave action.
func pickPage(auto bool, props halyard.Props, decor ...halyard.Decoration) *halyard.Page {
	all := halyard.Props{"name": "q", "input": "acme.pick", "choices": []any{
		map[string]any{"value": "a", "label": "Progesterone"}, map[string]any{"value": "b", "label": "Testosterone"}, map[string]any{"value": "c", "label": "Oestrogen"}}}
	maps.Copy(all, props)
	q := inputBlock("q", question, all)
	q.Decor = decor
	p := &halyard.Page{Halyard: halyard.Version, Path: "/quiz", Title: "Quiz", Position: "1",
		Blocks: []halyard.Block{q, inputBlock("n", "Name", halyard.Props{"name": "n"}), inputBlock("o", "Note", halyard.Props{"name": "o"})},
		Markup: []halyard.Markup{{ID: "f", Kind: baseline.TypeFormV1, Label: question, Start: "q", End: "q"},
			{ID: "g", Kind: baseline.TypeFormV1, Label: "About you", Start: "n", End: "o"}},
		Actions: []halyard.Action{{ID: "send", Label: "Send", Kind: halyard.KindSubmit, Form: "g", Scope: formScope("g")}}}
	if auto {
		p.Actions = append(p.Actions, halyard.Action{ID: "save", Label: "Save", Kind: halyard.KindSubmit, Commit: action.CommitChange, Form: "f", Scope: formScope("f")})
	}
	return p
}

// newPick opens p; answer gives the outcome of each submit.
func newPick(t *testing.T, p *halyard.Page, answer func(*halyard.Submit) *halyard.Outcome) (*harness, *submits) {
	t.Helper()
	s := &submits{}
	h := newHarness(t, p, func(x *halyard.Submit) *halyard.Outcome {
		s.add(x)
		return answer(x)
	})
	addPick(h.m.r)
	h.until("Progesterone")
	return h, s
}

// showing is the outcome that stores a change and answers with page p.
func showing(p *halyard.Page) *halyard.Outcome {
	p.Position = "2"
	return &halyard.Outcome{Outcome: halyard.Stored, Frame: &halyard.Frame{Position: "2", Page: p}}
}

// Arrows move over the choices and send nothing. Enter takes one and sends
// it once. The page may come back with the input emptied and the wrong
// choice marked; another choice is then sent too.
func TestChoiceListPick(t *testing.T) {
	h, s := newPick(t, pickPage(true, nil), func(*halyard.Submit) *halyard.Outcome {
		return showing(pickPage(true, nil, halyard.Decoration{Name: "acme.grade@1", Props: map[string]any{"wrong": "b"}}))
	})
	screen := ansi.Strip(h.m.render())
	if strings.Count(screen, question) != 1 {
		t.Fatalf("want the question once, as the form's heading:\n%s", screen)
	}
	if !strings.Contains(screen, "▌ › ( ) Progesterone") || !strings.Contains(h.footer(), "choose") {
		t.Fatalf("no cursor in the list:\n%s", screen)
	}
	fd := h.m.top().fields["q"]
	h.key("down")
	h.settle()
	if fd.choice != -1 || fd.cur != 1 || len(s.all()) != 0 {
		t.Fatalf("down chose %d, cursor %d, %d submits", fd.choice, fd.cur, len(s.all()))
	}
	h.key("enter")
	if screen := ansi.Strip(h.m.render()); !strings.Contains(screen, "› (•) Testosterone") {
		t.Fatalf("the taken choice is not marked:\n%s", screen)
	}
	h.feedUntil(func() bool { return len(s.all()) == 1 && fd.pending == 0 })
	h.settle()
	got := s.all()
	if len(got) != 1 || got[0].Action != "save" || !maps.Equal(got[0].Values, map[string]any{"q": "b"}) {
		t.Fatalf("submits %+v, want q=b once", got)
	}
	screen = ansi.Strip(h.m.render())
	if !strings.Contains(screen, "› ( ) Testosterone ✗") || strings.Contains(screen, "(•)") {
		t.Fatalf("want an empty list with the wrong choice marked:\n%s", screen)
	}
	h.key("down")
	h.key("space")
	h.feedUntil(func() bool { return len(s.all()) == 2 })
	if got := s.all()[1].Values; !maps.Equal(got, map[string]any{"q": "c"}) {
		t.Fatalf("values %v, want q=c", got)
	}
}

// Past its last choice the cursor leaves the list; back up it enters at
// the last one.
func TestChoiceListLeaves(t *testing.T) {
	h, _ := newPick(t, pickPage(true, nil), nil)
	pv := h.m.top()
	for range 3 {
		h.key("down")
	}
	if id := pv.selectedID(); id != "n" {
		t.Fatalf("selected %q, want n", id)
	}
	h.key("up")
	if fd := pv.fields["q"]; pv.selectedID() != "q" || fd.cur != 2 {
		t.Fatalf("selected %q at choice %d", pv.selectedID(), fd.cur)
	}
}

// Taking the chosen one again sends nothing, unless its change failed. Esc
// drops the failed change.
func TestChoiceListRetry(t *testing.T) {
	h, s := newPick(t, pickPage(true, halyard.Props{"value": " a "}), func(*halyard.Submit) *halyard.Outcome {
		return &halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{{Code: halyard.CodeInvalid, Path: "/values/q", Detail: "Try later"}}}
	})
	fd := h.m.top().fields["q"]
	h.key("enter")
	h.settle()
	if n := len(s.all()); fd.choice != 0 || n != 0 {
		t.Fatalf("choice %d, %d submits for the chosen one", fd.choice, n)
	}
	h.key("down")
	for i := range 2 {
		h.key("enter")
		h.feedUntil(func() bool { return len(s.all()) == i+1 && fd.pending == 0 })
		if screen := ansi.Strip(h.m.render()); !strings.Contains(screen, "Try later") || !strings.Contains(screen, "not saved") || !strings.Contains(screen, "(•) Testosterone") {
			t.Fatalf("the failed change does not show:\n%s", screen)
		}
	}
	h.key("esc")
	screen := ansi.Strip(h.m.render())
	if h.m.top().fields["q"] != fd || fd.choice != 0 || fd.err != "" || strings.Contains(screen, "not saved") {
		t.Fatalf("esc left choice %d:\n%s", fd.choice, screen)
	}
}

// An answer that makes the input read-only, and takes the form's autosave
// action away, shows at once and is no cursor stop.
func TestChoiceListReadonly(t *testing.T) {
	h, _ := newPick(t, pickPage(true, nil), func(*halyard.Submit) *halyard.Outcome {
		return showing(pickPage(false, halyard.Props{"value": "a", "readonly": true}, halyard.Decoration{Name: "acme.grade@1", Props: map[string]any{"wrong": "a"}}))
	})
	h.key("enter")
	pv := h.m.top()
	h.feedUntil(func() bool { return pv.fields["q"].in.Readonly && pv.fields["q"].pending == 0 })
	screen := ansi.Strip(h.m.render())
	if !strings.Contains(screen, "(•) Progesterone ✗") || !strings.Contains(screen, "( ) Testosterone") || strings.Contains(screen, "› (") {
		t.Fatalf("read-only list:\n%s", screen)
	}
	if id := pv.selectedID(); id != "n" {
		t.Errorf("selected %q, want the next stop n", id)
	}
}

// Without an autosave action a choice waits for the form's button. In a
// box, down leaves the list past its last choice.
func TestChoiceListBox(t *testing.T) {
	r := NewRenderers()
	addPick(r)
	f := newForm("Edit", []input{
		{Name: "q", Label: "Answer", Type: "acme.pick", Required: true, Choices: []choice{{"a", "Alpha"}, {"b", "Beta"}}},
		{Name: "n", Label: "Name"}}, 80, nil)
	f.fields[0].setApp(r)
	if !f.fields[0].choiceList() || f.fields[1].choiceList() {
		t.Fatal("wrong controls")
	}
	m := &model{}
	k := func(code rune) { f.update(m, tea.KeyPressMsg{Code: code}) }
	k(tea.KeyDown)
	k(tea.KeyEnter)
	if v, _ := f.fields[0].value(false); v != "b" {
		t.Fatalf("value %v, want b", v)
	}
	if view := ansi.Strip(f.view(80, 30)); !strings.Contains(view, "  ( ) Alpha") || !strings.Contains(view, "› (•) Beta") {
		t.Fatalf("box:\n%s", view)
	}
	if hint := f.hint(); !strings.Contains(hint, "enter choose") || !strings.Contains(hint, "ctrl+s submit") {
		t.Errorf("hint %q", hint)
	}
	k(tea.KeyDown)
	if f.focus != 1 {
		t.Errorf("focus %d, want the next input", f.focus)
	}
}

// Labels and glyphs are cleaned, a long label wraps under itself, and only
// the choices near the cursor are drawn.
func TestChoiceListDraw(t *testing.T) {
	r := NewRenderers()
	addPick(r)
	b := inputBlock("q", "Q", halyard.Props{})
	b.Decor = []halyard.Decoration{{Name: "acme.grade@1", Props: map[string]any{"wrong": "v1"}}, {Name: "acme.other@1"}}
	in := input{Name: "q", Label: "Q", Type: "acme.pick", Marks: r.choiceMarks(&b, "acme.pick")}
	for i := range 1000 {
		in.Choices = append(in.Choices, choice{fmt.Sprintf("v%d", i), fmt.Sprintf("choice %d with a few\x1b[2J words", i)})
	}
	lines := drawChoiceField(newField(in, 80).setApp(r), 24, 10, true)
	if len(lines) != 10 {
		t.Fatalf("%d lines, want 10", len(lines))
	}
	out := strings.Join(lines, "\n")
	if strings.Contains(out, "\x1b[2J") {
		t.Errorf("an escape sequence reached the screen: %q", out)
	}
	for _, l := range lines {
		if w := lipgloss.Width(l); w > 24 {
			t.Errorf("line %q is %d wide", l, w)
		}
	}
	if !strings.HasPrefix(ansi.Strip(lines[2]), "      ") {
		t.Errorf("a wrapped label does not hang: %q", lines[2])
	}

	Input(r, "acme.pick", InputControl{Choices: true, Marks: func([]page.Decorated) map[string]ChoiceMark { panic("x") }})
	if got := r.choiceMarks(&b, "acme.pick"); got != nil {
		t.Errorf("marks from a panicking hook: %v", got)
	}
	// Without choices there is nothing to take: the input stays text.
	if newField(input{Type: "acme.pick"}, 80).setApp(r).choiceList() {
		t.Error("an input without choices is a list")
	}
}

// An input whose label equals its form's label does not draw it; another
// one does.
func TestInputLabelRepeatingForm(t *testing.T) {
	p := pickPage(false, nil)
	p.Blocks[1].Label = " About you "
	h := newHarness(t, p, nil)
	addPick(h.m.r)
	screen := ansi.Strip(h.until("Progesterone"))
	if strings.Count(screen, "About you") != 1 || !strings.Contains(screen, "Note: —") {
		t.Errorf("page:\n%s", screen)
	}
	box := ansi.Strip(h.m.pageForm(h.m.top(), "g", 0).view(80, 30))
	if strings.Count(box, "About you") != 1 || !strings.Contains(box, "Note") {
		t.Errorf("box:\n%s", box)
	}
}

// A block type drawn with a heading gets a blank line before it, after
// another block and not at the top of the page. One without a label does
// not.
func TestWithHeading(t *testing.T) {
	entry := func(id, label string) halyard.Block {
		return halyard.Block{ID: id, Type: baseline.TypeEntryV1, Label: label, Props: halyard.Props{"text": "body " + id}}
	}
	h := newHarness(t, &halyard.Page{Halyard: halyard.Version, Path: "/t", Title: "T", Position: "1",
		Blocks: []halyard.Block{entry("a", "Alpha"), entry("b", "Beta"), entry("c", "")}}, nil)
	Block(h.m.r, baseline.TypeEntryV1, baseline.DecodeEntryV1, viewEntry, WithHeading[baseline.EntryV1]())
	h.until("body c")
	for i, want := range []bool{false, true, false} {
		if got := h.m.top().rows[i].gap; got != want {
			t.Errorf("row %d: gap %v, want %v", i, got, want)
		}
	}
}

// A core choice with long labels is a list in the box. Enter chooses and
// goes to the next input; only the focused one shows all its choices.
func TestLongChoiceBox(t *testing.T) {
	long := []choice{{"a", "carries the sperm cells to the urethra"}, {"b", "stores the sperm cells"}}
	f := newForm("Match", []input{
		{Name: "p", Label: "Duct", Type: "choice", Choices: long},
		{Name: "q", Label: "Epididymis", Type: "choice", Choices: long},
		{Name: "s", Label: "Size", Type: "choice", Choices: []choice{{"1", "One"}, {"2", "Two"}}}}, 80, nil)
	m := &model{}
	k := func(code rune) { f.update(m, tea.KeyPressMsg{Code: code}) }
	view := ansi.Strip(f.view(80, 40))
	if strings.Count(view, "( ) carries") != 1 || !strings.Contains(view, "One  Two") || !strings.Contains(f.hint(), "enter choose") {
		t.Fatalf("hint %q, box:\n%s", f.hint(), view)
	}
	k(tea.KeyDown)
	if v, _ := f.fields[0].value(false); v != nil && v != "" {
		t.Fatalf("moving chose %v", v)
	}
	k(tea.KeyEnter)
	if v, _ := f.fields[0].value(false); v != "b" || f.focus != 1 {
		t.Fatalf("value %v, focus %d", v, f.focus)
	}
	k(tea.KeyEnter)
	if v, _ := f.fields[1].value(false); v != "a" || f.focus != 2 {
		t.Fatalf("value %v, focus %d", v, f.focus)
	}
	if view := ansi.Strip(f.view(80, 40)); strings.Contains(view, "( )") || !strings.Contains(view, "stores the sperm") {
		t.Fatalf("box:\n%s", view)
	}
}
