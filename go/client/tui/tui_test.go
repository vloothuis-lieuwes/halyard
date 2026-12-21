package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

func TestClean(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                    "plain",
		"a\tb\nc":                  "a b\nc",
		"\x1b]52;c;aGk=\x07x":      "\uFFFD]52;c;aGk=\uFFFDx",
		"\x1b[2J":                  "\uFFFD[2J",
		"c1\u009b31m":              "c1\uFFFD31m",
		"del\x7f":                  "del\uFFFD",
		"ab\u202Ecd\u2066e\u2069f": "abcdef",
		"\u200Fx":                  "x",
		"a\u0085b":                 "a\uFFFDb",
		"a\u2028b\u2029c":          "a b c",
	} {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
	if got := Line("a\nb"); got != "a b" {
		t.Errorf("Line = %q", got)
	}
}

const evil = "\x1b]52;c;cHduZWQ=\x07\x1b[2J\u009b31m\u202egnp.exe\u2028"

func evilPage() *halyard.Page {
	return &halyard.Page{
		Halyard: halyard.Version, Path: "/p", Title: "T" + evil, Position: "1",
		Blocks: []halyard.Block{{ID: "b", Type: "halyard.entry@1", Label: "L" + evil, Class: "c",
			Props: halyard.Props{"text": "x" + evil, "fields": []any{map[string]any{"field": "f", "label": "F" + evil, "value": "v" + evil}}}},
			{ID: "i" + evil, Type: "halyard.entry@1"},
			inputBlock("in", "N"+evil, halyard.Props{"name": "n", "input": "choice", "help": "H" + evil,
				"choices": []any{map[string]any{"value": "v", "label": "C" + evil}}})},
		Markup: []halyard.Markup{{ID: "m", Kind: "halyard.section@1", Label: "S" + evil, Start: "b", End: "b"}, {ID: "n" + evil, Kind: "halyard.section@1", Start: "i" + evil, End: "i" + evil},
			{ID: "fx", Kind: "halyard.form@1", Label: "F" + evil, Start: "in", End: "in"}},
		Links: []halyard.Link{{ID: "l", Kind: "halyard.related@1", From: "b", To: "i" + evil}},
		Actions: []halyard.Action{{ID: "fa", Label: "Edit" + evil, Kind: halyard.KindSubmit, Scope: halyard.Scope{Level: halyard.LevelField, Field: "f"}},
			{ID: "a", Label: "A" + evil, Key: "x" + evil, Help: "H" + evil, Form: "fx", Scope: formScope("fx"), Kind: halyard.KindSubmit}},
		Classes:  map[string]halyard.Class{"c": {Edit: []string{"f"}}},
		Warnings: []halyard.Problem{{Code: "w", Detail: "D" + evil}},
	}
}

func TestCleanPage(t *testing.T) {
	p := cleanPage(evilPage())
	// Ids go back to the server as they are; the rest must be clean.
	for i := range p.Blocks {
		p.Blocks[i].ID = ""
	}
	for i := range p.Markup {
		p.Markup[i].ID, p.Markup[i].Start, p.Markup[i].End = "", "", ""
	}
	for i := range p.Links {
		p.Links[i].From, p.Links[i].To = "", ""
	}
	// Input props are cleaned where they are drawn; see TestAppHostileText.
	for i := range p.Blocks {
		if p.Blocks[i].Type == "halyard.input@1" {
			p.Blocks[i].Props = nil
		}
	}
	b, _ := json.Marshal(p)
	if strings.Contains(string(b), `\u001b`) || strings.Contains(string(b), `\u0007`) {
		t.Fatalf("control characters left: %s", b)
	}
}

func TestRenderersCaps(t *testing.T) {
	r := NewRenderers()
	m := manifest.MustParse([]byte(`{"halyardManifest":1,"vocabulary":"x","blocks":{"card@1":{"props":{"n":{"type":"integer","default":0}}}}}`))
	r.Vocabulary(m)
	Block(r, "x.card@1", func(p map[string]any) (int, []manifest.Problem, bool) { return 0, nil, true },
		func(it Item[int]) string { panic("boom") })
	c := r.Caps()
	if !c.Has("x.card@1") || !c.Has(halyard.EditCap) {
		t.Fatalf("caps %q", c.String())
	}
	out := r.block(&halyard.Block{ID: "b", Type: "x.card@1", Label: "B"}, 40, false)
	if !strings.Contains(out, "! x.card@1") {
		t.Fatalf("panic not shown as unsupported: %q", out)
	}
	r.Remove("x.card@1")
	if r.Caps().Has("x.card@1") {
		t.Fatal("removed type still claimed")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("registering an unknown type must panic")
		}
	}()
	Markup(r, "x.nope@1", func(MarkupItem) string { return "" })
}

func TestDecorationCaps(t *testing.T) {
	r := NewRenderers()
	r.Vocabulary(manifest.MustParse([]byte(`{"halyardManifest":1,"vocabulary":"d",
		"blocks":{"card@1":{}},
		"decorations":{"tone@1":{"doc":"Tone.","appliesTo":["halyard.entry@1"]}}}`)))
	if r.Caps().Has("d.tone@1") {
		t.Fatal("decoration claimed before registration")
	}
	Decoration(r, "d.tone@1")
	if !r.Caps().Has("d.tone@1") {
		t.Fatalf("caps %q", r.Caps().String())
	}
	r.Remove("d.tone@1")
	if r.Caps().Has("d.tone@1") {
		t.Fatal("removed decoration still claimed")
	}
	for _, name := range []string{"d.nope@1", "d.card@1"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatalf("claiming %s as a decoration must panic", name)
				}
			}()
			Decoration(r, name)
		}()
	}
}

func TestFormHints(t *testing.T) {
	one, ten, two := 1.0, 10.0, 2.0
	cases := []struct {
		in   input
		text string
		bad  bool
	}{
		{input{Name: "a", Type: "text", Required: true}, "", true},
		{input{Name: "a", Type: "text"}, "", false},
		{input{Name: "a", Type: "number", Min: &one, Max: &ten, Step: &two}, "3", false},
		{input{Name: "a", Type: "number", Min: &one, Max: &ten, Step: &two}, "4", true},
		{input{Name: "a", Type: "number", Max: &ten}, "11", true},
		{input{Name: "a", Type: "number"}, "x", true},
		{input{Name: "a", Type: "text", MinLength: 3}, "éé", true},
		{input{Name: "a", Type: "text", Pattern: "[A-Z]{3}"}, "ABC", false},
		{input{Name: "a", Type: "text", Pattern: "[A-Z]{3}"}, "ABCD", true},
		{input{Name: "a", Type: "text", Pattern: "(?<=x)"}, "anything", false},
		{input{Name: "a", Type: "weird"}, "ok", false},
	}
	for _, c := range cases {
		f := newForm("t", []input{c.in}, 80, nil)
		f.fields[0].text.SetValue(c.text)
		if _, err := f.fields[0].value(false); (err != "") != c.bad {
			t.Errorf("%+v %q: problem %q", c.in, c.text, err)
		}
	}
	f := newForm("t", []input{{Name: "c", Type: "choice", Value: "b", Choices: []choice{{Value: "a"}, {Value: "b"}}}}, 80, nil)
	if v, _ := f.fields[0].value(false); v != "b" {
		t.Errorf("choice initial value: %v", v)
	}
}

func TestCheckServer(t *testing.T) {
	for raw, ok := range map[string]bool{
		"https://example.com/h":   true,
		"http://127.0.0.1:7730/h": true,
		"http://localhost/h":      true,
		"http://[::1]/h":          true,
		"http://example.com/h":    false,
		"ftp://example.com":       false,
		"https://u:p@example.com": false,
		"example.com":             false,
	} {
		if _, err := checkServer(raw, false); (err == nil) != ok {
			t.Errorf("checkServer(%q): %v", raw, err)
		}
	}
	if _, err := checkServer("http://example.com", true); err != nil {
		t.Errorf("insecure: %v", err)
	}
}

func TestRedirectToOtherOriginRefused(t *testing.T) {
	var gotAuth string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Write([]byte(`{"halyard":"2.0","title":"x"}`))
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/shell", http.StatusFound)
	}))
	defer srv.Close()
	c, _ := client.New(srv.URL, HTTPClient(), "secret")
	if _, err := c.Shell(context.Background()); err == nil || !strings.Contains(err.Error(), "another origin") {
		t.Fatalf("redirect not refused: %v", err)
	}
	if gotAuth != "" {
		t.Fatal("token sent to another origin")
	}
	u1, _ := url.Parse("https://a.example/x")
	u2, _ := url.Parse("https://a.example:443/y")
	if !sameOrigin(u1, u2) {
		t.Fatal("default port not equal to explicit")
	}
}

// harness drives the model without a terminal.
type harness struct {
	t     *testing.T
	m     *model
	msgs  chan tea.Msg
	mu    sync.Mutex
	paths []string
	// stall makes send block forever, as Bubble Tea's Send does when
	// nothing reads messages. Session goroutines call send at any time,
	// so the switch is atomic rather than a swap of model.send.
	stall atomic.Bool
}

func (h *harness) send(m tea.Msg) {
	if h.stall.Load() {
		select {}
	}
	h.msgs <- m
}

func (h *harness) pagePaths() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.paths...)
}

func newHarness(t *testing.T, page *halyard.Page, onSubmit func(*halyard.Submit) *halyard.Outcome) *harness {
	t.Helper()
	return newHarnessStatus(t, page, onSubmit, 0, nil)
}

// newHarnessStatus is newHarness with a status for every page request, when
// not 0, answered with problem.
func newHarnessStatus(t *testing.T, page *halyard.Page, onSubmit func(*halyard.Submit) *halyard.Outcome, status int, problem *halyard.Problem) *harness {
	t.Helper()
	return routedHarness(t, page, func(string) *halyard.Page { return page }, onSubmit, status, problem)
}

func routedHarness(t *testing.T, page *halyard.Page, read func(string) *halyard.Page, onSubmit func(*halyard.Submit) *halyard.Outcome, status int, problem *halyard.Problem) *harness {
	t.Helper()
	var mu sync.Mutex
	h := &harness{t: t, msgs: make(chan tea.Msg, 100)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/shell":
			json.NewEncoder(w).Encode(halyard.Shell{Halyard: halyard.Version, Title: "S" + evil, Home: page.Path, Menu: "/_menu"})
		case "/page":
			if r.URL.Query().Get("path") == "/_menu" {
				json.NewEncoder(w).Encode(testMenuPage("/_menu", testEntry{label: "Home" + evil, path: page.Path}))
				return
			}
			h.mu.Lock()
			h.paths = append(h.paths, r.URL.Query().Get("path"))
			h.mu.Unlock()
			if status != 0 {
				w.WriteHeader(status)
				json.NewEncoder(w).Encode(problem)
				return
			}
			json.NewEncoder(w).Encode(read(r.URL.Query().Get("path")))
		case "/stream":
			w.WriteHeader(http.StatusNoContent)
		case "/submit":
			var s halyard.Submit
			json.NewDecoder(r.Body).Decode(&s)
			json.NewEncoder(w).Encode(onSubmit(&s))
		}
	}))
	t.Cleanup(srv.Close)
	c, _ := client.New(srv.URL, nil, "")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	h.m = &model{ctx: ctx, c: c, r: NewRenderers(), send: h.send}
	h.m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	h.run(h.m.Init())
	return h
}

// run executes cmd and feeds its message, and any sent ones, to the model.
func (h *harness) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		msg := cmd()
		// Bubble Tea runs the commands of a batch; so does the harness.
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				h.run(c)
			}
			return
		}
		if msg != nil {
			h.msgs <- msg
		}
	}()
}

// until feeds messages to the model until the screen contains want.
func (h *harness) until(want string) string {
	h.t.Helper()
	// Generous: loading the largest pages under the race detector is slow.
	deadline := time.After(60 * time.Second)
	for {
		screen := h.m.render()
		if strings.Contains(screen, want) || strings.Contains(plain(screen), want) {
			return screen
		}
		select {
		case msg := <-h.msgs:
			_, cmd := h.m.Update(msg)
			h.run(cmd)
		case <-deadline:
			h.t.Fatalf("screen never showed %q:\n%s", want, screen)
		}
	}
}

// untilStatic runs the app until the top page loaded and its stream
// ended as static, and returns the screen.
func (h *harness) untilStatic() string {
	h.t.Helper()
	deadline := time.After(60 * time.Second)
	for {
		screen := h.m.render()
		if top := h.m.top(); top != nil && top.snap.Stream == session.Static && top.page != nil {
			return screen
		}
		select {
		case msg := <-h.msgs:
			_, cmd := h.m.Update(msg)
			h.run(cmd)
		case <-deadline:
			h.t.Fatalf("page never loaded:\n%s", screen)
		}
	}
}

func (h *harness) key(k string) {
	var msg tea.KeyPressMsg
	switch k {
	case "enter":
		msg = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		msg = tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		msg = tea.KeyPressMsg{Code: tea.KeyTab}
	case "space":
		msg = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "up":
		msg = tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		msg = tea.KeyPressMsg{Code: tea.KeyDown}
	case "pgdown":
		msg = tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "pgup":
		msg = tea.KeyPressMsg{Code: tea.KeyPgUp}
	default:
		msg = tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
	}
	_, cmd := h.m.Update(msg)
	h.run(cmd)
}

func TestAppHostileTextNeverReachesTerminal(t *testing.T) {
	h := newHarness(t, evilPage(), func(*halyard.Submit) *halyard.Outcome {
		return &halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{{Code: "invalid", Subject: "b", Detail: "P" + evil}}}
	})
	screens := []string{h.untilStatic()}
	h.key("G") // the form's button
	h.key("k") // its input
	screens = append(screens, h.until("N"))
	h.key("enter")
	screens = append(screens, h.until("ctrl+s"))
	h.key("enter")
	screens = append(screens, h.until("✗"))
	h.key("g") // block b, the first stop
	h.key("e")
	screens = append(screens, h.until("Edit"))
	h.key("enter")
	screens = append(screens, h.until("✗"))
	for _, s := range screens {
		if strings.Contains(s, "\x1b]52") || strings.Contains(s, "\x1b[2J") || strings.ContainsAny(s, "\a\u009b\u202e\u2028") {
			t.Fatalf("escape sequence from server text reached the screen:\n%q", s)
		}
	}
	if v := h.m.View(); strings.ContainsAny(v.WindowTitle, "\x1b\a") {
		t.Fatalf("window title not clean: %q", v.WindowTitle)
	}
}

func TestAppSubmitAndFocus(t *testing.T) {
	page := &halyard.Page{
		Halyard: halyard.Version, Path: "/board", Title: "Board", Position: "1",
		Blocks: []halyard.Block{
			{ID: "a", Type: baseline.TypeEntryV1, Label: "Alpha", Class: "c"},
			{ID: "b", Type: baseline.TypeEntryV1, Label: "Beta", Class: "c"},
		},
		Markup: []halyard.Markup{{ID: "todo", Kind: "halyard.section@1", Label: "To do", Start: "a", End: "a"}, {ID: "done", Kind: "halyard.section@1", Label: "Done", Start: "b", End: "b"}},
		Actions: []halyard.Action{
			{ID: "move", Label: "Move to", Kind: halyard.KindSubmit, Optimistic: "move", Key: "d",
				Scope: halyard.Scope{Level: halyard.LevelGesture, Gesture: halyard.GestureDrop}},
		},
		Classes: map[string]halyard.Class{"c": {Drop: []string{"*"}}},
	}
	var got halyard.Submit
	h := newHarness(t, page, func(s *halyard.Submit) *halyard.Outcome {
		got = *s
		return &halyard.Outcome{Outcome: halyard.Stored, Frame: &halyard.Frame{Position: "1", Reload: true}, Focus: "b"}
	})
	h.until("Alpha")
	h.key("d") // the action's own key opens the drop twin
	h.until("enter choose")
	h.key("j")
	h.key("enter")
	h.until("done.")
	if got.Action != "move" || got.Subject != "a" || got.Target != "done" {
		t.Fatalf("submit %+v", got)
	}
	if r, _ := h.m.top().selected(); r.id() != "b" {
		t.Fatalf("focus not selected: %q", r.id())
	}
}

func TestAppQueryForm(t *testing.T) {
	page := &halyard.Page{
		Halyard: halyard.Version, Path: "/board", Title: "Board", Position: "1",
		Blocks: []halyard.Block{{ID: "a", Type: baseline.TypeEntryV1, Label: "Alpha"},
			inputBlock("q", "Text", halyard.Props{"name": "q"}),
			inputBlock("n", "Count", halyard.Props{"name": "n", "input": "number"}),
			inputBlock("mine", "Only mine", halyard.Props{"name": "mine", "input": "boolean"})},
		Markup:  []halyard.Markup{{ID: "f", Kind: "halyard.form@1", Label: "Search", Start: "q", End: "mine"}},
		Actions: []halyard.Action{{ID: "search", Kind: halyard.KindOpen, Label: "Search", To: "/search", Form: "f", Scope: formScope("f")}},
	}
	h := newHarness(t, page, nil)
	h.until("Alpha")
	h.key("/")
	h.until("tab next")
	for _, k := range "a &b" {
		h.key(string(k))
	}
	h.key("tab")
	h.key("0")
	h.key("7")
	h.key("tab")
	h.key("space")
	h.key("enter")
	want := "/search?q=a%20%26b&n=07&mine=true"
	deadline := time.Now().Add(5 * time.Second)
	for !slices.Contains(h.pagePaths(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("paths %q, want %q", h.pagePaths(), want)
		}
		select {
		case msg := <-h.msgs:
			_, cmd := h.m.Update(msg)
			h.run(cmd)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestAppFieldSubmitSendsNoValues(t *testing.T) {
	var got halyard.Submit
	h := newHarness(t, evilPage(), func(s *halyard.Submit) *halyard.Outcome {
		got = *s
		return &halyard.Outcome{Outcome: halyard.Stored, Frame: &halyard.Frame{Position: "1", Reload: true}}
	})
	h.untilStatic()
	h.key("e")
	h.until("Edit")
	h.key("enter")
	h.until("done.")
	if got.Action != "fa" || got.Values != nil || h.m.form != nil {
		t.Fatalf("submit %+v, want no values and no box", got)
	}
}

func TestAppGone(t *testing.T) {
	for _, status := range []int{403, 404, 410} {
		h := newHarnessStatus(t, evilPage(), nil, status, &halyard.Problem{Code: "gone" + evil, Detail: "Away" + evil})
		s := h.until("✗ gone")
		if !strings.Contains(s, "Away") || strings.Contains(s, "\x1b]52") || strings.ContainsAny(s, "\a\u009b\u202e") {
			t.Fatalf("%d: %q", status, s)
		}
	}
}

func TestDepthCap(t *testing.T) {
	p := &halyard.Page{Halyard: halyard.Version, Path: "/d", Title: "D", Position: "1",
		Blocks: []halyard.Block{{ID: "b", Type: "halyard.entry@1", Label: "Deep"}}}
	parent := ""
	for i := range 100 {
		id := fmt.Sprintf("m%d", i)
		p.Markup = append(p.Markup, halyard.Markup{ID: id, Kind: "halyard.section@1", Label: id, Parent: parent, Start: "b", End: "b"})
		parent = id
	}
	h := newHarness(t, p, nil)
	h.untilStatic()
	most := 0
	for _, r := range h.m.top().rows {
		most = max(most, r.depth)
	}
	if most != maxDepth {
		t.Fatalf("deepest row %d, want %d", most, maxDepth)
	}
}

// TestFormLabelRepeatingTitle: a form whose label repeats the page title
// gets no header row; its blocks and actions keep their place. A form with
// a different label, or with an action of its own, keeps its row.
func TestFormLabelRepeatingTitle(t *testing.T) {
	for _, tc := range []struct {
		label string
		extra []halyard.Action
		row   bool
	}{
		{" Edit task ", nil, false},
		{"Details", nil, true},
		{"Edit task", []halyard.Action{{ID: "x", Label: "Close", Kind: halyard.KindDismiss, Scope: formScope("f")}}, true},
	} {
		p := &halyard.Page{Halyard: halyard.Version, Path: "/t", Title: "Edit task", Position: "1",
			Blocks:  []halyard.Block{inputBlock("n", "Name", halyard.Props{"name": "n"})},
			Markup:  []halyard.Markup{{ID: "f", Kind: "halyard.form@1", Label: tc.label, Start: "n", End: "n"}},
			Actions: append([]halyard.Action{{ID: "save", Label: "Save", Kind: halyard.KindSubmit, Form: "f", Scope: formScope("f")}}, tc.extra...)}
		h := newHarness(t, p, nil)
		h.untilStatic()
		var row bool
		var kinds []string
		for _, r := range h.m.top().rows {
			switch {
			case r.markup != nil:
				row = true
				kinds = append(kinds, "markup")
			case r.block != nil:
				kinds = append(kinds, fmt.Sprintf("block@%d", r.depth))
			case r.action != nil:
				kinds = append(kinds, fmt.Sprintf("action@%d", r.depth))
			}
		}
		if row != tc.row {
			t.Errorf("label %q: header row %v, want %v (%v)", tc.label, row, tc.row, kinds)
		}
		if !tc.row && fmt.Sprint(kinds) != "[block@0 action@0]" {
			t.Errorf("label %q: rows %v", tc.label, kinds)
		}
	}
}

// TestFormLabelRepeatingSection: a form whose label repeats its enclosing
// section's label gets no header row under the section row (spec 6.5). A
// form with a different label keeps its row.
func TestFormLabelRepeatingSection(t *testing.T) {
	for _, tc := range []struct {
		label string
		want  string
	}{
		{" Task details ", "[markup@0 block@1 action@1]"},
		{"Edit", "[markup@0 markup@1 block@2 action@2]"},
	} {
		p := &halyard.Page{Halyard: halyard.Version, Path: "/t", Title: "T-7", Position: "1",
			Blocks: []halyard.Block{inputBlock("n", "Name", halyard.Props{"name": "n"})},
			Markup: []halyard.Markup{
				{ID: "s", Kind: "halyard.section@1", Label: "Task details", Start: "n", End: "n"},
				{ID: "f", Kind: "halyard.form@1", Label: tc.label, Parent: "s", Start: "n", End: "n"},
			},
			Actions: []halyard.Action{{ID: "save", Label: "Save", Kind: halyard.KindSubmit, Form: "f", Scope: formScope("f")}}}
		h := newHarness(t, p, nil)
		h.untilStatic()
		var kinds []string
		for _, r := range h.m.top().rows {
			switch {
			case r.markup != nil:
				kinds = append(kinds, fmt.Sprintf("markup@%d", r.depth))
			case r.block != nil:
				kinds = append(kinds, fmt.Sprintf("block@%d", r.depth))
			case r.action != nil:
				kinds = append(kinds, fmt.Sprintf("action@%d", r.depth))
			}
		}
		if got := fmt.Sprint(kinds); got != tc.want {
			t.Errorf("label %q: rows %v, want %v", tc.label, got, tc.want)
		}
	}
}

// TestWorstCaseRender bounds the time and size of a frame for the largest
// pages a server can send within the 8 MiB body limit: many blocks, and one
// block with very long text.
func TestWorstCaseRender(t *testing.T) {
	many := &halyard.Page{Halyard: halyard.Version, Path: "/many", Title: "Many", Position: "1"}
	for i := range 60000 {
		many.Blocks = append(many.Blocks, halyard.Block{ID: fmt.Sprintf("b%d", i), Type: "halyard.entry@1", Label: fmt.Sprintf("B%d", i)})
	}
	for i := range 2000 {
		many.Actions = append(many.Actions, halyard.Action{ID: fmt.Sprintf("a%d", i), Label: "Action", Kind: halyard.KindSubmit, Scope: halyard.Scope{Level: halyard.LevelPage}})
		many.Warnings = append(many.Warnings, halyard.Problem{Code: "w", Detail: "Warning"})
	}
	fields := make([]any, 20000)
	for i := range fields {
		fields[i] = map[string]any{"label": "F", "value": "v"}
	}
	long := &halyard.Page{Halyard: halyard.Version, Path: "/long", Title: "Long", Position: "1",
		Blocks: []halyard.Block{{ID: "b", Type: "halyard.entry@1", Label: "Long", Props: halyard.Props{
			"text":   strings.Repeat("界\n", 1<<20),
			"fields": append([]any{map[string]any{"label": "L", "value": strings.Repeat("x", 1<<20)}}, fields...),
		}}}}
	for _, p := range []*halyard.Page{many, long} {
		start := time.Now()
		h := newHarness(t, p, nil)
		h.untilStatic()
		// Loading is per change, not per frame; its bound is loose so that
		// the race detector on a slow runner stays under it.
		if d := time.Since(start); d > 20*time.Second {
			t.Errorf("%s: load took %v", p.Path, d)
		} else {
			t.Logf("%s: load %v", p.Path, d)
		}
		for _, k := range []string{"G", "k", "g", "j", "p", "G", "esc"} {
			start := time.Now()
			h.key(k)
			out := h.m.render()
			d := time.Since(start)
			t.Logf("%s %q: %v", p.Path, k, d)
			if d > 200*time.Millisecond {
				t.Errorf("%s: frame after %q took %v", p.Path, k, d)
			}
			if n := strings.Count(out, "\n") + 1; n > 30 {
				t.Errorf("%s: frame has %d lines for 30 rows", p.Path, n)
			}
			if len(out) > 64<<10 {
				t.Errorf("%s: frame is %d bytes", p.Path, len(out))
			}
		}
	}
}

func TestAppUnchangedFormValueGoesBackAsSent(t *testing.T) {
	page := &halyard.Page{
		Halyard: halyard.Version, Path: "/p", Title: "P", Position: "1",
		Blocks: []halyard.Block{{ID: "a", Type: baseline.TypeEntryV1, Label: "Alpha"},
			inputBlock("t", "Title", halyard.Props{"name": "t", "value": "t" + evil}),
			inputBlock("n", "Note", halyard.Props{"name": "n", "input": "longtext", "value": "n\tx" + evil})},
		Markup:  []halyard.Markup{{ID: "f", Kind: "halyard.form@1", Label: "Rename", Start: "t", End: "n"}},
		Actions: []halyard.Action{{ID: "rename", Label: "Rename", Kind: halyard.KindSubmit, Form: "f", Scope: formScope("f")}},
	}
	var got halyard.Submit
	h := newHarness(t, page, func(s *halyard.Submit) *halyard.Outcome {
		got = *s
		return &halyard.Outcome{Outcome: halyard.Stored, Frame: &halyard.Frame{Position: "1", Reload: true}}
	})
	h.until("Alpha")
	h.key("G") // the Rename button
	h.key("enter")
	h.until("done.")
	if got.Subject != "f" || got.Values["t"] != "t"+evil || got.Values["n"] != "n\tx"+evil {
		t.Fatalf("values %q, want them as sent", got.Values)
	}
}

func TestOpenRefusesInvalidPath(t *testing.T) {
	page := &halyard.Page{Halyard: halyard.Version, Path: "/p", Title: "P", Position: "1",
		Blocks: []halyard.Block{{ID: "a", Type: baseline.TypeEntryV1, Label: "Alpha"}}}
	h := newHarness(t, page, nil)
	h.until("Alpha")
	for _, bad := range []string{"//evil.example/x", "/\\evil", "/\t/x", "x"} {
		n := len(h.m.stack)
		h.m.open(bad, false)
		if len(h.m.stack) != n || !h.m.isError {
			t.Errorf("opened %q", bad)
		}
	}
}

func TestRefusalOfALeftPageIsReported(t *testing.T) {
	page := &halyard.Page{Halyard: halyard.Version, Path: "/p", Title: "P", Position: "1",
		Blocks:  []halyard.Block{{ID: "a", Type: baseline.TypeEntryV1, Label: "Alpha"}},
		Actions: []halyard.Action{{ID: "save", Label: "Save", Kind: halyard.KindSubmit, Scope: halyard.Scope{Level: halyard.LevelPage}}}}
	release, arrived := make(chan struct{}), make(chan struct{})
	h := newHarness(t, page, func(*halyard.Submit) *halyard.Outcome {
		close(arrived)
		<-release
		return &halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{{Detail: "Codeless"}, {Code: "invalid", Detail: "Too late" + evil}}}
	})
	h.until("Alpha")
	h.m.open("/q", false)
	deadline := time.Now().Add(10 * time.Second)
	for len(h.m.stack) != 2 || h.m.top().page == nil {
		if time.Now().After(deadline) {
			t.Fatal("second page never loaded")
		}
		select {
		case msg := <-h.msgs:
			_, cmd := h.m.Update(msg)
			h.run(cmd)
		case <-time.After(10 * time.Millisecond):
		}
	}
	h.key("p")
	h.until("Save")
	h.key("enter")
	h.until("Save…")
	select {
	case <-arrived: // the submit is with the server
	case <-time.After(30 * time.Second):
		t.Fatal("submit never reached the server")
	}
	h.key("esc") // leaves /q: its submit is detached but its result still counts
	close(release)
	s := h.until("page you left was refused")
	if !strings.Contains(s, "Too late") || strings.Contains(s, "Codeless") || strings.Contains(s, "\x1b]52") {
		t.Fatalf("status %q", s)
	}
}

func TestQueueErrorsHaveText(t *testing.T) {
	for _, err := range []error{
		&session.Dropped{Reason: session.DropRefused}, &session.Dropped{Reason: session.DropUnknown},
		&session.Dropped{Reason: session.DropGone}, &session.Dropped{Reason: session.DropClosed},
		&session.Unknown{Err: errors.New("x")}, session.ErrQueueFull,
	} {
		if s := errText(err); s == "The request failed." || s == "" {
			t.Errorf("%v: %q", err, s)
		}
	}
}

// TestLeavingAPageNeverBlocks closes a page while nothing reads messages,
// as when Update itself closes it: Bubble Tea's Send would block there.
func TestLeavingAPageNeverBlocks(t *testing.T) {
	page := &halyard.Page{Halyard: halyard.Version, Path: "/p", Title: "P", Position: "1",
		Blocks: []halyard.Block{{ID: "a", Type: baseline.TypeEntryV1, Label: "Alpha"}}}
	h := newHarness(t, page, nil)
	h.until("Alpha")
	h.m.open("/q", false)
	deadline := time.Now().Add(10 * time.Second)
	for len(h.m.stack) != 2 || h.m.top().page == nil {
		if time.Now().After(deadline) {
			t.Fatal("second page never loaded")
		}
		select {
		case msg := <-h.msgs:
			_, cmd := h.m.Update(msg)
			h.run(cmd)
		case <-time.After(10 * time.Millisecond):
		}
	}
	h.stall.Store(true)             // nothing reads messages any more
	h.m.top().notified.Store(false) // no notice already on its way
	done := make(chan struct{})
	go func() {
		h.m.back()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("back() blocked on sending a message")
	}
}

// TestBackReloadsStaticPage checks that going back to a static page fetches
// it again (spec 10.1).
func TestBackReloadsStaticPage(t *testing.T) {
	page := &halyard.Page{Halyard: halyard.Version, Path: "/p", Title: "P", Position: "1",
		Blocks: []halyard.Block{{ID: "a", Type: baseline.TypeEntryV1, Label: "Alpha"}}}
	h := newHarness(t, page, nil)
	h.untilStatic()
	h.m.open("/q", false)
	h.feedUntil(func() bool { return len(h.m.stack) == 2 && h.m.top().snap.Stream == session.Static })
	count := func() int { return len(slices.DeleteFunc(h.pagePaths(), func(p string) bool { return p != "/p" })) }
	before := count()
	h.m.back()
	h.feedUntil(func() bool { return count() > before })
}

// feedUntil feeds messages to the model until ok holds.
func (h *harness) feedUntil(ok func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			h.t.Fatal("condition never held")
		}
		select {
		case msg := <-h.msgs:
			_, cmd := h.m.Update(msg)
			h.run(cmd)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// inputBlock is an input block (spec 6.5).
func inputBlock(id, label string, props halyard.Props) halyard.Block {
	return halyard.Block{ID: id, Type: "halyard.input@1", Label: label, Props: props}
}

// formScope targets form markup id.
func formScope(id string) halyard.Scope {
	return halyard.Scope{Level: halyard.LevelMarkup, Target: &halyard.Target{ID: id}}
}
