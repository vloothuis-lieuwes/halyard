package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
	"github.com/vloothuis-lieuwes/halyard/go/client/shell"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

// server is a test server with several pages.
type server struct {
	mu      sync.Mutex
	shell   halyard.Shell
	pages   map[string]*halyard.Page // by path without query
	submits []halyard.Submit
	queries []string
	uploads []string
	files   map[string]string
	outcome func(*halyard.Submit) *halyard.Outcome
	caps    string
	// before, when set, runs before a page request is answered, outside
	// the lock, with the requested path. It may block.
	before func(path string)
}

func (s *server) handler(w http.ResponseWriter, r *http.Request) {
	if s.before != nil && r.URL.Path == "/page" {
		s.before(r.URL.Query().Get("path"))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch r.URL.Path {
	case "/shell":
		s.caps = r.URL.Query().Get("caps")
		json.NewEncoder(w).Encode(s.shell)
	case "/page":
		full := r.URL.Query().Get("path")
		s.queries = append(s.queries, full)
		p, _, _ := strings.Cut(full, "?")
		pg, ok := s.pages[p]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(halyard.Problem{Code: "not_found"})
			return
		}
		c := page.Clone(pg)
		c.Path = full
		json.NewEncoder(w).Encode(c)
	case "/stream":
		w.WriteHeader(http.StatusNoContent)
	case "/submit":
		var sub halyard.Submit
		json.NewDecoder(r.Body).Decode(&sub)
		s.submits = append(s.submits, sub)
		out := &halyard.Outcome{Outcome: halyard.Stored, Frame: &halyard.Frame{Position: "1", Reload: true}}
		if s.outcome != nil {
			out = s.outcome(&sub)
		}
		json.NewEncoder(w).Encode(out)
	case "/upload":
		if r.Header.Get("Halyard-Upload") != "1" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		b, _ := io.ReadAll(f)
		s.uploads = append(s.uploads, string(b))
		json.NewEncoder(w).Encode(map[string]string{"id": "up1"})
	default:
		if body, ok := s.files[r.URL.Path]; ok {
			io.WriteString(w, body)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}
}

func (s *server) lastSubmit() halyard.Submit {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.submits) == 0 {
		return halyard.Submit{}
	}
	return s.submits[len(s.submits)-1]
}

func newMulti(t *testing.T, s *server, r *Renderers) *harness {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(s.handler))
	t.Cleanup(srv.Close)
	if r == nil {
		r = NewRenderers()
	}
	c, _ := client.New(srv.URL, nil, "")
	c.SetCaps(r.Caps())
	base, _ := url.Parse(srv.URL)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	h := &harness{t: t, msgs: make(chan tea.Msg, 100)}
	h.m = &model{ctx: ctx, c: c, r: r, send: h.send,
		xfer: &transfer{base: base, hc: srv.Client()}}
	// Wide enough for the menu column (menuColumnWidth).
	h.m.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	h.run(h.m.Init())
	return h
}

func testPage(path, title string, blocks ...halyard.Block) *halyard.Page {
	return &halyard.Page{Halyard: halyard.Version, Path: path, Title: title, Position: "1", Blocks: blocks}
}

func entry(id, label string) halyard.Block {
	return halyard.Block{ID: id, Type: baseline.TypeEntryV1, Label: label}
}

func nav(id, to string) halyard.Action {
	return halyard.Action{ID: id, Kind: halyard.KindOpen, Label: "Open", To: to, Scope: halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{Selector: map[string]string{"type": baseline.TypeEntryV1}}}}
}

// testLens draws blocks as "[label]" in a row; left and right move.
type testLens struct {
	env  LensEnv
	p    *LensPage
	sel  int
	sets int
	// keys run for keys the lens does not use itself.
	keys map[string]func() tea.Cmd
	// hints, when set, are what Keys answers.
	hints []KeyHint
}

func (l *testLens) SetPage(p *LensPage) {
	prev := l.Selected()
	l.p, l.sets = p, l.sets+1
	l.Select(prev)
}

func (l *testLens) View(width, height int, st LensState) string {
	var parts []string
	for i, b := range l.p.Page.Blocks {
		s := "[" + b.Label + "]"
		if i == l.sel {
			s = "{" + b.Label + "}"
		}
		if st.Marked[b.ID] {
			s = "*" + s
		}
		parts = append(parts, s)
	}
	return "LENS " + strings.Join(parts, " ")
}

func (l *testLens) Key(k string) (bool, tea.Cmd) {
	switch k {
	case "left":
		l.sel = max(0, l.sel-1)
	case "right":
		l.sel = min(len(l.p.Page.Blocks)-1, l.sel+1)
	case "o":
		return true, l.env.Open("/other")
	default:
		if f, ok := l.keys[k]; ok {
			return true, f()
		}
		return false, nil
	}
	return true, nil
}

func (l *testLens) Keys() []KeyHint {
	if l.hints != nil {
		return l.hints
	}
	out := []KeyHint{{Keys: []string{"o"}, Label: "other"}}
	for k := range l.keys {
		out = append(out, KeyHint{Keys: []string{k}})
	}
	return out
}

func (l *testLens) Selected() string {
	if l.p == nil || l.sel >= len(l.p.Page.Blocks) {
		return ""
	}
	return l.p.Page.Blocks[l.sel].ID
}

func (l *testLens) Select(id string) bool {
	for i, b := range l.p.Page.Blocks {
		if b.ID == id {
			l.sel = i
			return true
		}
	}
	return false
}

var testManifest = func() *manifest.Manifest {
	m, err := manifest.Parse([]byte(`{"halyardManifest":1,"vocabulary":"t",
		"lenses":{"strip@1":{"doc":"A strip."}},
		"regions":{"pane@1":{"doc":"A pane."},"peek@1":{"doc":"A peek."},"fly@1":{"doc":"A flyout."}}}`))
	if err != nil {
		panic(err)
	}
	return m
}()

func lensRenderers(views *[]*testLens, fits func(*halyard.Page) bool) *Renderers {
	r := NewRenderers()
	r.Vocabulary(testManifest)
	Lens(r, "t.strip@1", fits, func(env LensEnv) LensView {
		l := &testLens{env: env}
		*views = append(*views, l)
		return l
	})
	return r
}

func TestLensHook(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"), entry("b", "Beta"))
	p.Lens = "t.strip@1"
	p.Actions = []halyard.Action{nav("open", "/other?id={id}")}
	s := &server{pages: map[string]*halyard.Page{"/p": p, "/other": testPage("/other", "Other", entry("x", "X"))}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	var views []*testLens
	r := lensRenderers(&views, func(*halyard.Page) bool { return true })
	if !r.Caps().Has("t.strip@1") || !r.Caps().Has(halyard.ManyCap) || !r.Caps().Has(halyard.UploadCap) {
		t.Fatalf("caps %v", r.Caps().Names())
	}
	h := newMulti(t, s, r)
	h.until("LENS {Alpha} [Beta]")
	h.key("right")
	h.until("{Beta}")
	// enter runs the first navigation action of the lens selection.
	h.key("enter")
	h.until("Other")
	if q := s.queries[len(s.queries)-1]; q != "/other?id=b" {
		t.Fatalf("opened %q", q)
	}
	h.key("esc")
	h.until("{Beta}")
	if len(views) != 1 {
		t.Fatalf("%d lens views, want 1 kept across the stack", len(views))
	}
	// The lens opens paths through its env.
	h.key("o")
	h.until("Other")
}

func TestLensShapeFallback(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"))
	p.Lens = "t.strip@1"
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	var views []*testLens
	h := newMulti(t, s, lensRenderers(&views, func(*halyard.Page) bool { return false }))
	screen := h.until("Alpha")
	if strings.Contains(screen, "LENS") {
		t.Fatal("lens drawn for a page that fails its shape check")
	}
	// An unknown lens draws the list too.
	p2 := testPage("/q", "Q", entry("a", "Alpha"))
	p2.Lens = "t.nope@1"
	s.pages["/q"] = p2
	h.m.open("/q", false)
	h.until("Q")
}

func TestLensPanicFallsBackToList(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"))
	p.Lens = "t.strip@1"
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	r := NewRenderers()
	r.Vocabulary(testManifest)
	Lens(r, "t.strip@1", func(*halyard.Page) bool { return true }, func(LensEnv) LensView { return panicLens{} })
	h := newMulti(t, s, r)
	h.until("Alpha")
}

type panicLens struct{}

func (panicLens) SetPage(*LensPage)               { panic("boom") }
func (panicLens) View(int, int, LensState) string { panic("boom") }
func (panicLens) Key(string) (bool, tea.Cmd)      { panic("boom") }
func (panicLens) Selected() string                { return "" }
func (panicLens) Select(string) bool              { return false }
func (panicLens) Keys() []KeyHint                 { panic("boom") }

func TestRelationSourceMustBeAServerPath(t *testing.T) {
	for _, src := range []string{"", "//evil.example/x", "/\\evil.example", "x", "/a#b", "/a\x01", "/" + strings.Repeat("a", halyard.MaxPath)} {
		if got := knownType(input{Type: "relation", Source: src}); got != "text" {
			t.Errorf("source %q: %s", src, got)
		}
	}
	if got := knownType(input{Type: "relation", Source: "/_choices/p"}); got != "relation" {
		t.Errorf("good source: %s", got)
	}
}

// regionRenderers registers t.pane@1 (leading, reset) and t.peek@1 (trailing,
// push).
func regionRenderers() *Renderers {
	r := NewRenderers()
	r.Vocabulary(testManifest)
	Region(r, "t.pane@1", Leading, shell.RegionReset)
	Region(r, "t.peek@1", Trailing, shell.RegionPush)
	return r
}

func sidePage() *halyard.Page {
	sp := testPage("/_side", "Side", entry("s1", "Bugs"+evil), entry("s2", "Board"))
	sp.Actions = []halyard.Action{nav("go", "/{id}")}
	return sp
}

// wait feeds messages to the model until ok holds.
func (h *harness) wait(ok func() bool) {
	h.t.Helper()
	deadline := time.After(60 * time.Second)
	for !ok() {
		select {
		case msg := <-h.msgs:
			_, cmd := h.m.Update(msg)
			h.run(cmd)
		case <-deadline:
			h.t.Fatalf("condition never held:\n%s", h.m.render())
		}
	}
}

func TestRegionCapsOnlyRegistered(t *testing.T) {
	if NewRenderers().Caps().Has("t.pane@1") {
		t.Fatal("a region type is listed without being registered")
	}
	r := regionRenderers()
	if !r.Caps().Has("t.pane@1") || !r.Caps().Has("t.peek@1") {
		t.Fatalf("caps %v", r.Caps().Names())
	}
	r.Remove("t.peek@1")
	if r.Caps().Has("t.peek@1") {
		t.Fatal("removed region type still listed")
	}
}

func TestLeadingResetRegion(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"))
	p.Actions = []halyard.Action{nav("open", "/deep")}
	s := &server{pages: map[string]*halyard.Page{
		"/p": p, "/_side": sidePage(), "/deep": testPage("/deep", "Deep", entry("d", "D")),
		"/s1": testPage("/s1", "Bugs page", entry("x", "X")), "/s2": testPage("/s2", "Board page", entry("y", "Y")),
	}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p",
		Regions: []halyard.Region{{ID: "nav", Type: "t.pane@1", Path: "/_side"}}}
	h := newMulti(t, s, regionRenderers())
	h.until("Board")
	if s.caps != regionRenderers().Caps().Hash() {
		t.Fatalf("shell caps %q", s.caps)
	}
	h.key("enter")
	h.until("Deep")
	if len(h.m.stack) != 2 {
		t.Fatalf("stack %d", len(h.m.stack))
	}
	keep := h.m.regions[0].pv
	// Navigation from a reset region page replaces the whole stack.
	h.key("tab")
	if h.m.focus != "nav" {
		t.Fatalf("focus %q", h.m.focus)
	}
	h.key("enter")
	h.until("Bugs page")
	if len(h.m.stack) != 1 || len(h.m.regions) != 1 || h.m.regions[0].pv != keep {
		t.Fatalf("stack %d, regions %d, region page kept %v", len(h.m.stack), len(h.m.regions), h.m.regions[0].pv == keep)
	}
	screen := h.m.render()
	if strings.Contains(screen, "\x1b]52") || strings.ContainsAny(screen, "\a\u009b‮") {
		t.Fatal("hostile region text reached the screen")
	}
	// A page naming another region path swaps the region page.
	other := testPage("/_side2", "Side 2", entry("z", "Zeta space"))
	s.mu.Lock()
	s.pages["/_side2"] = other
	sp := testPage("/s3", "Space page", entry("q", "Q"))
	sp.Regions = []halyard.Region{{ID: "nav", Type: "t.pane@1", Path: "/_side2"}}
	s.pages["/s3"] = sp
	bad := testPage("/s4", "Bad side", entry("q", "Q"))
	bad.Regions = []halyard.Region{{ID: "nav", Type: "t.pane@1", Path: "//evil.example/x"}, {ID: "x", Type: "t.nope@1", Path: "/_side"}}
	s.pages["/s4"] = bad
	none := testPage("/s5", "No regions", entry("q", "Q"))
	none.Regions = []halyard.Region{}
	s.pages["/s5"] = none
	s.mu.Unlock()
	h.m.open("/s3", false)
	h.until("Zeta space")
	if keep.sess.Path() == "/_side2" || h.m.regions[0].pv == keep {
		t.Fatal("region page not swapped")
	}
	// A path breaking the path rules, or an unregistered type, is dropped.
	h.m.open("/s4", false)
	h.until("Bad side")
	if len(h.m.regions) != 0 {
		t.Fatalf("regions %d, want none", len(h.m.regions))
	}
	// An empty page list means no regions, not the shell's.
	h.m.open("/s5", false)
	h.until("No regions")
	if len(h.m.regions) != 0 {
		t.Fatalf("regions %d for an empty list", len(h.m.regions))
	}
}

func TestTrailingPushRegion(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"), entry("b", "Beta"))
	show := nav("show", "/e/{id}")
	show.Region = "peek"
	p.Actions = []halyard.Action{show}
	p.Regions = []halyard.Region{{ID: "peek", Type: "t.peek@1"}}
	ea := testPage("/e/a", "Detail A", entry("a1", "More of A"))
	more := nav("more", "/f/{id}")
	more.Region = "peek"
	jump := halyard.Action{ID: "jump", Kind: halyard.KindOpen, Label: "Jump", To: "/deep", Key: "J", Scope: halyard.Scope{Level: halyard.LevelPage}}
	gone := halyard.Action{ID: "gone", Kind: halyard.KindOpen, Label: "Gone", To: "/missing", Region: "peek", Key: "X", Scope: halyard.Scope{Level: halyard.LevelPage}}
	ea.Actions = []halyard.Action{more, jump, gone}
	ea.Regions = []halyard.Region{}
	s := &server{pages: map[string]*halyard.Page{
		"/p": p, "/e/a": ea, "/f/a1": testPage("/f/a1", "Further", entry("f", "Further row")),
		"/deep": testPage("/deep", "Deep", entry("d", "D")),
	}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, regionRenderers())
	h.until("Beta")
	if len(h.m.regions) != 1 || h.m.regions[0].pv != nil {
		t.Fatal("an empty region shows a page")
	}
	// Opening in a region from the screen replaces its stack.
	h.key("enter")
	h.until("More of A")
	rg := h.m.regions[0]
	if len(h.m.stack) != 1 || strings.Join(rg.paths, ",") != "/e/a" {
		t.Fatalf("stack %d, region %v", len(h.m.stack), rg.paths)
	}
	// tab moves to the trailing region; from it, opening in the same region
	// pushes.
	h.key("tab")
	if h.m.focus != "peek" {
		t.Fatalf("focus %q", h.m.focus)
	}
	h.key("enter")
	h.until("Further")
	if strings.Join(rg.paths, ",") != "/e/a,/f/a1" {
		t.Fatalf("region %v", rg.paths)
	}
	// esc closes the top page of the region stack.
	h.key("esc")
	h.until("More of A")
	if len(rg.paths) != 1 {
		t.Fatalf("region %v", rg.paths)
	}
	// A page that answers 404 is removed from the region stack.
	h.key("X")
	h.wait(func() bool { return len(rg.paths) == 1 && rg.pv != nil && rg.pv.page != nil })
	if strings.Join(rg.paths, ",") != "/e/a" {
		t.Fatalf("region %v", rg.paths)
	}
	// Navigation from a push region page opens a screen; the region stays.
	h.key("J")
	h.until("Deep")
	if len(h.m.stack) != 2 || h.m.focus != "" {
		t.Fatalf("stack %d, focus %q", len(h.m.stack), h.m.focus)
	}
	// /deep has the shell's regions: none, so the region closes.
	if len(h.m.regions) != 0 || rg.pv != nil {
		t.Fatal("region kept on a screen without it")
	}
}

func TestRegionOutcomes(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"))
	p.Regions = []halyard.Region{{ID: "peek", Type: "t.peek@1", Path: "/_peek"}}
	pk := testPage("/_peek", "Peek", entry("k", "Kappa"))
	pk.Actions = []halyard.Action{
		{ID: "go", Label: "Go", Kind: halyard.KindSubmit, Key: "y", Scope: halyard.Scope{Level: halyard.LevelPage}},
	}
	s := &server{pages: map[string]*halyard.Page{"/p": p, "/_peek": pk, "/next": testPage("/next", "Next", entry("n", "N"))}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	s.outcome = func(*halyard.Submit) *halyard.Outcome {
		return &halyard.Outcome{Outcome: halyard.Stored, To: "/next"}
	}
	h := newMulti(t, s, regionRenderers())
	h.until("Kappa")
	h.key("tab")
	h.key("y")
	h.until("Next")
	if len(h.m.stack) != 2 {
		t.Fatalf("stack %d, want the outcome pushed by intent", len(h.m.stack))
	}
	if sub := s.lastSubmit(); len(sub.Stack) != 0 {
		t.Fatalf("a region submit sent a stack: %v", sub.Stack)
	}
	// A late outcome of a page no longer in its region does not navigate.
	before := len(h.m.stack)
	gonePV := &pageView{}
	h.m.Update(submittedMsg{pv: gonePV, action: &pk.Actions[0], out: &halyard.Outcome{Outcome: halyard.Stored, To: "/p"}})
	if len(h.m.stack) != before {
		t.Fatal("a late region outcome navigated")
	}
}

func TestRegionNavigationAsksBeforeDiscardingEdits(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"), inputBlock("t", "Text", halyard.Props{"name": "t"}))
	p.Markup = []halyard.Markup{{ID: "f", Kind: "halyard.form@1", Label: "Note", Start: "t", End: "t"}}
	p.Actions = []halyard.Action{{ID: "note", Label: "Note", Kind: halyard.KindSubmit, Form: "f", Scope: formScope("f")}}
	s := &server{pages: map[string]*halyard.Page{"/p": p, "/_side": sidePage(), "/s1": testPage("/s1", "Bugs page")}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p",
		Regions: []halyard.Region{{ID: "nav", Type: "t.pane@1", Path: "/_side"}}}
	h := newMulti(t, s, regionRenderers())
	h.until("Board")
	h.until("Text")
	h.key("enter") // the input: the first stop
	h.until("ctrl+s")
	h.key("x")
	// ctrl+b moves to the region with the form open.
	_, cmd := h.m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	h.run(cmd)
	h.key("enter")
	h.until("Discard unsaved edits?")
	h.key("enter") // Keep editing
	if h.m.form == nil {
		t.Fatal("form dropped after keep editing")
	}
	_, cmd = h.m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	h.run(cmd)
	h.key("enter")
	h.until("Discard unsaved edits?")
	h.key("j")
	h.key("enter")
	h.until("Bugs page")
	if h.m.form != nil {
		t.Fatal("form kept after discard")
	}
}

func TestBulkSelection(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"), entry("b", "Beta"), entry("c", "Gamma"))
	for i := range p.Blocks {
		p.Blocks[i].Class = "c"
	}
	p.Classes = map[string]halyard.Class{"c": {Actions: []string{"close"}}}
	p.Actions = []halyard.Action{{ID: "close", Label: "Close", Kind: halyard.KindSubmit, Many: true,
		Scope: halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{Selector: map[string]string{"type": baseline.TypeEntryV1}}}}}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, nil)
	h.until("Gamma")
	h.until("space select")
	h.key("space") // marks Alpha, moves to Beta
	h.key("j")     // Gamma
	h.key("space")
	h.until("2 selected")
	h.key("a")
	h.until("Close (2)")
	h.key("enter")
	h.until("Close: done.")
	got := s.lastSubmit()
	if got.Subject != "" || strings.Join(got.Subjects, ",") != "a,c" || got.Action != "close" {
		t.Fatalf("submit %+v", got)
	}
	if len(h.m.top().marked) != 0 {
		t.Fatal("selection kept after a stored bulk submit")
	}
}

func TestBulkKeysCountsAndDrop(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"), entry("b", "Beta"), entry("f", "File"))
	p.Blocks[0].Class, p.Blocks[1].Class, p.Blocks[2].Class = "t1", "t2", "f"
	p.Markup = []halyard.Markup{{ID: "lane:open", Kind: "halyard.section@1", Label: "Open", Start: "a", End: "f"},
		{ID: "lane:done", Kind: "halyard.section@1", Label: "Done"}}
	p.Classes = map[string]halyard.Class{
		"t1": {Actions: []string{"close"}, Drop: []string{"lane:done"}, Select: "ticket"},
		"t2": {Drop: []string{"lane:done"}, Select: "ticket"},
		"f":  {Actions: []string{"close"}, Select: "file"},
	}
	p.Actions = []halyard.Action{
		{ID: "close", Label: "Close", Kind: halyard.KindSubmit, Many: true, Scope: halyard.Scope{Level: halyard.LevelBlock}},
		{ID: "move", Label: "Move", Kind: halyard.KindSubmit, Many: true,
			Scope: halyard.Scope{Level: halyard.LevelGesture, Gesture: halyard.GestureDrop, Target: &halyard.Target{Selector: map[string]string{"kind": "halyard.section@1"}}}},
	}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, nil)
	h.until("File")
	h.key("space") // Alpha
	h.key("space") // Beta
	h.key("space") // File: another key
	h.until("cannot be selected with the others")
	if got := len(h.m.top().marked); got != 2 {
		t.Fatalf("marked %d, want 2", got)
	}
	h.key("a")
	h.until("Close (1 of 2)")
	h.until("Move (2)")
	h.key("j")
	h.key("enter")
	h.until("Done (2)")
	h.key("enter")
	h.until("Move: done.")
	got := s.lastSubmit()
	if strings.Join(got.Subjects, ",") != "a,b" || got.Target != "lane:done" || got.Action != "move" {
		t.Fatalf("submit %+v", got)
	}
}

func TestRelationInput(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"), inputBlock("to", "Project", halyard.Props{"name": "to", "input": "relation", "source": "/_choices/project"}))
	p.Markup = []halyard.Markup{{ID: "f", Kind: "halyard.form@1", Label: "Link", Start: "to", End: "to"}}
	p.Actions = []halyard.Action{{ID: "link", Label: "Link", Kind: halyard.KindSubmit, Form: "f", Scope: formScope("f")}}
	s := &server{pages: map[string]*halyard.Page{"/p": p,
		"/_choices/project": testPage("/_choices/project", "C", entry("PRJ-1", "Apollo"+evil), entry("PRJ-2", "Gemini"))}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, nil)
	h.until("Project")
	h.key("enter")
	h.until("ctrl+s")
	h.key("g")
	h.until("Gemini")
	h.key("down")
	h.key("enter") // choose Gemini
	h.until("ctrl+s")
	h.key("enter") // submit
	h.until("Link: done.")
	if got := s.lastSubmit(); got.Values["to"] != "PRJ-2" {
		t.Fatalf("values %v", got.Values)
	}
	found := false
	for _, q := range s.queries {
		found = found || q == "/_choices/project?q=g"
	}
	if !found {
		t.Fatalf("queries %v", s.queries)
	}
}

func TestRelationInputPaging(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"), inputBlock("to", "Project", halyard.Props{"name": "to", "input": "relation", "source": "/_choices/project"}))
	p.Markup = []halyard.Markup{{ID: "f", Kind: "halyard.form@1", Label: "Link", Start: "to", End: "to"}}
	p.Actions = []halyard.Action{{ID: "link", Label: "Link", Kind: halyard.KindSubmit, Form: "f", Scope: formScope("f")}}
	s := &server{pages: map[string]*halyard.Page{"/p": p,
		"/_choices/project": testPage("/_choices/project", "C", entry("PRJ-1", "Apollo"+evil), entry("PRJ-2", "Gemini"))}}
	choices := s.pages["/_choices/project"]
	for n := 3; n <= 14; n++ {
		choices.Blocks = append(choices.Blocks, entry(fmt.Sprintf("PRJ-%d", n), fmt.Sprintf("Project %d", n)))
	}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, nil)
	h.until("Project")
	h.key("enter")
	h.until("ctrl+s")
	h.key("g")
	h.until("Gemini")
	h.key("pgdown")
	h.until("Project 13")
	h.key("pgup")
	h.until("Gemini")
	h.key("pgdown")
	h.key("down")
	h.key("enter")
	h.until("ctrl+s")
	h.key("enter") // submit
	h.until("Link: done.")
	if got := s.lastSubmit(); got.Values["to"] != "PRJ-14" {
		t.Fatalf("values %v", got.Values)
	}
}

func TestFileInputUploads(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	os.WriteFile(path, []byte("hello"), 0o600)
	p := testPage("/p", "P", entry("a", "Alpha"), inputBlock("f", "File", halyard.Props{"name": "f", "input": "file", "required": true}))
	p.Markup = []halyard.Markup{{ID: "form", Kind: "halyard.form@1", Label: "Attach", Start: "f", End: "f"}}
	p.Actions = []halyard.Action{{ID: "attach", Label: "Attach", Kind: halyard.KindSubmit, Form: "form", Scope: formScope("form")}}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, nil)
	h.until("File *")
	h.key("enter")
	h.until("ctrl+s")
	for _, r := range path {
		h.key(string(r))
	}
	h.key("enter")
	h.until("Attach: done.")
	if got := s.lastSubmit(); got.Values["f"] != "up1" || len(s.uploads) != 1 || s.uploads[0] != "hello" {
		t.Fatalf("values %v uploads %v", got.Values, s.uploads)
	}
}

func TestSaveDownload(t *testing.T) {
	dir := t.TempDir()
	s := &server{pages: map[string]*halyard.Page{"/p": testPage("/p", "P", entry("a", "Alpha"))},
		files: map[string]string{"/files/x": "data"}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, nil)
	h.until("Alpha")
	dst := filepath.Join(dir, "x.bin")
	n, err := h.m.xfer.download(context.Background(), "/files/x", dst)
	if err != nil || n != 4 {
		t.Fatalf("download %d %v", n, err)
	}
	if _, err := h.m.xfer.download(context.Background(), "/files/x", dst); err != errExists {
		t.Fatalf("overwrote: %v", err)
	}
	for _, bad := range []string{"//evil.example/x", "x", "/a#b"} {
		if _, err := h.m.xfer.download(context.Background(), bad, filepath.Join(dir, "y")); err != errBadPath {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if got := safeName("../../etc/passwd" + evil); strings.ContainsAny(got, "/\x1b") || strings.HasPrefix(got, ".") {
		t.Fatalf("safeName %q", got)
	}
}

func TestTransferLimits(t *testing.T) {
	oldUp, oldDown, oldIdle := maxUpload, maxDownload, downloadIdle
	maxUpload, maxDownload, downloadIdle = 4, 4, 200*time.Millisecond
	t.Cleanup(func() { maxUpload, maxDownload, downloadIdle = oldUp, oldDown, oldIdle })
	stall := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/big":
			io.WriteString(w, "12345")
		case "/slow":
			io.WriteString(w, "1")
			w.(http.Flusher).Flush()
			<-stall
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(stall) }) // runs first, so Close does not wait on /slow
	base, _ := url.Parse(srv.URL)
	x := &transfer{base: base, hc: srv.Client()}
	dir := t.TempDir()
	if _, err := x.download(context.Background(), "/big", filepath.Join(dir, "big")); err != errTooLarge {
		t.Fatalf("big download: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "big")); !os.IsNotExist(err) {
		t.Fatal("a refused download left a file")
	}
	start := time.Now()
	if _, err := x.download(context.Background(), "/slow", filepath.Join(dir, "slow")); err != errStalled || time.Since(start) > 10*time.Second {
		t.Fatalf("stalled download: %v after %v", err, time.Since(start))
	}
	c, _ := client.New(srv.URL, nil, "")
	big := filepath.Join(dir, "up")
	os.WriteFile(big, []byte("12345"), 0o600)
	if _, err := x.upload(context.Background(), c, big); err != errTooLarge {
		t.Fatalf("big upload: %v", err)
	}
	if _, err := x.upload(context.Background(), c, dir); err != errNotFile {
		t.Fatalf("directory upload: %v", err)
	}
}

// TestLensWorstCaseFrame checks that the app adds no per-frame cost that
// grows with the page around a lens.
func TestLensWorstCaseFrame(t *testing.T) {
	p := testPage("/p", "P")
	p.Lens = "t.strip@1"
	for i := range 60000 {
		p.Blocks = append(p.Blocks, entry(fmt.Sprintf("b%d", i), "B"))
	}
	for i := range 2000 {
		p.Actions = append(p.Actions, halyard.Action{ID: fmt.Sprintf("a%d", i), Label: "A", Key: "x", Kind: halyard.KindSubmit, Scope: halyard.Scope{Level: halyard.LevelPage}})
	}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	r := NewRenderers()
	r.Vocabulary(testManifest)
	Lens(r, "t.strip@1", func(*halyard.Page) bool { return true }, func(LensEnv) LensView { return &cheapLens{} })
	h := newMulti(t, s, r)
	h.until("CHEAP")
	for _, k := range []string{"right", "left", "?", "x"} {
		start := time.Now()
		h.key(k)
		h.m.render()
		if d := time.Since(start); d > 200*time.Millisecond {
			t.Errorf("frame after %q took %v", k, d)
		}
	}
}

type cheapLens struct{ p *LensPage }

func (l *cheapLens) SetPage(p *LensPage)             { l.p = p }
func (l *cheapLens) View(int, int, LensState) string { return "CHEAP" }
func (l *cheapLens) Key(string) (bool, tea.Cmd)      { return false, nil }
func (l *cheapLens) Selected() string                { return l.p.Page.Blocks[0].ID }
func (l *cheapLens) Select(string) bool              { return false }
func (l *cheapLens) Keys() []KeyHint                 { return nil }

var sgr = regexp.MustCompile("\x1b\\[[0-9;]*m")

// plain removes colours from a screen.
func plain(s string) string { return sgr.ReplaceAllString(s, "") }

func TestKeyName(t *testing.T) {
	for in, want := range map[string]string{
		"Enter": "enter", "Delete": "delete", "Escape": "esc", "n": "n", "N": "N",
		"Mod+k": "ctrl+k", "Ctrl+Shift+K": "ctrl+shift+k", "Alt+x": "alt+x", "ArrowUp": "up",
		"F2": "f2", "Shift+Tab": "shift+tab", "Hyper+x": "Hyper+x", "": "",
	} {
		if got := keyName(in); got != want {
			t.Errorf("keyName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEnterRunsEnterKeyedPageAction(t *testing.T) {
	p := testPage("/p", "P")
	p.Actions = []halyard.Action{{ID: "save", Label: "Create", Key: "Enter", Kind: halyard.KindSubmit, Scope: halyard.Scope{Level: halyard.LevelPage}}}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, nil)
	h.until("Create")
	if !strings.Contains(plain(h.m.render()), "enter Create") {
		t.Fatal("no toolbar hint for the enter key")
	}
	h.key("enter")
	h.until("Create: done.")
	if got := s.lastSubmit(); got.Action != "save" {
		t.Fatalf("submit %+v", got)
	}
}

func TestActionMenus(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"))
	mk := func(id, label, key string) halyard.Action {
		return halyard.Action{ID: id, Kind: halyard.KindOpen, Label: label, Key: key, To: "/" + id, Scope: halyard.Scope{Level: halyard.LevelPage}, Props: map[string]any{"menu": "Create" + evil}}
	}
	p.Actions = []halyard.Action{mk("ticket", "Ticket", "t"), {ID: "x", Kind: halyard.KindOpen, Label: "Export", To: "/x", Scope: halyard.Scope{Level: halyard.LevelPage}}, mk("bug", "Bug", "b")}
	s := &server{pages: map[string]*halyard.Page{"/p": p, "/bug": testPage("/bug", "Bug page")}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, nil)
	h.until("Alpha")
	screen := plain(h.until("Create"))
	if !strings.Contains(screen, "t/b") {
		t.Fatalf("toolbar not grouped:\n%s", screen)
	}
	if strings.Contains(h.m.render(), "\x1b]52") {
		t.Fatal("hostile menu name reached the screen")
	}
	h.key("p")
	screen = h.until("Export")
	if strings.Count(screen, "Ticket") != 0 || !strings.Contains(screen, "▸") {
		t.Fatalf("menu not grouped:\n%s", screen)
	}
	h.key("enter") // Create ▸
	h.until("Ticket")
	h.key("j")
	h.key("enter")
	h.until("Bug page")
}

func TestOpenURLAsksAndRefuses(t *testing.T) {
	var opened []string
	old := openBrowser
	openBrowser = func(u string) error { opened = append(opened, u); return nil }
	t.Cleanup(func() { openBrowser = old })
	s := &server{pages: map[string]*halyard.Page{"/p": testPage("/p", "P", entry("a", "Alpha"))}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, nil)
	h.until("Alpha")
	for _, bad := range []string{"javascript:alert(1)", "file:///etc/passwd", "//evil.example/x", "https://u:p@x.example/", "https://x.example/a b", "data:text/html,x",
		"https://ex.example/a?x=\u202egnp.exe", "https://ex.example/a?\u0085", "https://ex.example/\u00e9", "/a b", "/\u202ea", "/a\u2028b", "https://ex.example/\"x",
		"https://ex.example/" + strings.Repeat("a", maxURL)} {
		if cmd := h.m.openURL(bad); cmd != nil || !h.m.isError {
			t.Errorf("%q not refused", bad)
		}
	}
	long := "https://example.com/" + strings.Repeat("x", 300) + "?end=1"
	h.run(h.m.openURL(long))
	h.until("Open in the browser?")
	// The box wraps the address; join its pieces without ANSI styles, borders and spaces.
	flat := regexp.MustCompile(`\x1b\[[0-9;]*m|[\x{2500}-\x{257f}\s]`).ReplaceAllString(h.m.render(), "")
	if !strings.Contains(flat, long) {
		t.Fatalf("the full address is not shown:\n%s", h.m.render())
	}
	h.key("enter") // Cancel
	if len(opened) != 0 {
		t.Fatal("opened without asking")
	}
	h.run(h.m.openURL("/files/x"))
	h.until("Open in the browser?")
	h.key("j")
	h.key("enter")
	if len(opened) != 1 || !strings.HasSuffix(opened[0], "/files/x") || !strings.HasPrefix(opened[0], "http://127.0.0.1") {
		t.Fatalf("opened %v", opened)
	}
}

func TestMenuKeys(t *testing.T) {
	s := &server{pages: map[string]*halyard.Page{
		"/p": testPage("/p", "Home", entry("a", "Alpha")),
		"/s": testPage("/s", "Search", entry("b", "Beta")),
	}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	withMenu(s, testEntry{label: "Home", path: "/p"}, testEntry{label: "Search", path: "/s", key: "s"})
	h := newMulti(t, s, nil)
	h.until("Alpha")
	h.until("Search")
	h.key("?")
	h.key("G") // the menu keys are at the end of the help
	h.until("g s")
	h.key("esc")
	h.key("g")
	h.key("s")
	h.until("Beta")
}

func TestMarkdownSuggestions(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"), inputBlock("body", "Body", halyard.Props{"name": "body", "input": "longtext", "format": "markdown",
		"suggest": []any{map[string]any{"trigger": "@", "source": "/_m"}}}))
	p.Markup = []halyard.Markup{{ID: "f", Kind: "halyard.form@1", Label: "Note", Start: "body", End: "body"}}
	p.Actions = []halyard.Action{{ID: "save", Label: "Save", Kind: halyard.KindSubmit, Form: "f", Scope: formScope("f")}}
	apollo := entry("PRJ-1", "Apollo"+evil)
	apollo.Props = halyard.Props{"insert": "`PRJ-1`\u2028\u202e"}
	s := &server{pages: map[string]*halyard.Page{"/p": p, "/_m": testPage("/_m", "M", apollo, entry("x", "No insert"))}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, nil)
	h.until("Body")
	h.key("enter")
	h.until("ctrl+s")
	for _, k := range []string{"F", "i", "x", "space", "a", "@", "b"} {
		h.key(k)
	}
	if h.m.form.fields[0].sugQ != nil {
		t.Fatal("a trigger inside a word opened the list")
	}
	for _, k := range []string{"space", "@", "a", "p"} {
		h.key(k)
	}
	h.until("Apollo")
	if strings.Contains(h.m.View().Content, "No insert") {
		t.Fatal("a block without insert is offered")
	}
	h.key("enter") // pick
	// U+2028 becomes a space and the bidi override is dropped, as in any text the terminal shows.
	if got := h.m.form.fields[0].area.Value(); got != "Fix a@b `PRJ-1` " {
		t.Fatalf("value %q", got)
	}
	h.key("enter") // a line break, the list is closed
	h.send(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	h.until("Save: done.")
	if got := s.lastSubmit(); got.Values["body"] != "Fix a@b `PRJ-1` \n" {
		t.Fatalf("values %q", got.Values["body"])
	}
	found := false
	for _, q := range s.queries {
		found = found || q == "/_m?q=ap"
	}
	if !found {
		t.Fatalf("queries %v", s.queries)
	}
}

func TestMarkdownSuggestionsFailWithAFixedText(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"), inputBlock("body", "Body", halyard.Props{"name": "body", "input": "longtext", "format": "markdown",
		"suggest": []any{map[string]any{"trigger": "@", "source": "/_missing"}}}))
	p.Markup = []halyard.Markup{{ID: "f", Kind: "halyard.form@1", Label: "Note", Start: "body", End: "body"}}
	p.Actions = []halyard.Action{{ID: "save", Label: "Save", Kind: halyard.KindSubmit, Form: "f", Scope: formScope("f")}}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, nil)
	h.until("Body")
	h.key("enter")
	h.until("ctrl+s")
	h.key("@")
	h.until("The suggestions could not be loaded.")
}

func TestNavEntryOpensInRegion(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"))
	p.Regions = []halyard.Region{{ID: "peek", Type: "t.peek@1"}}
	s := &server{pages: map[string]*halyard.Page{
		"/p": p, "/mine": testPage("/mine", "Mine page", entry("m", "My task")),
		"/q": testPage("/q", "Q page", entry("q", "Quiet")),
	}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	withMenu(s, testEntry{label: "Home", path: "/p"}, testEntry{label: "Mine", path: "/mine", region: "peek", key: "m"})
	h := newMulti(t, s, regionRenderers())
	h.until("Alpha")
	h.until("Mine")
	// Its key opens it in the region of the screen; the stack stays.
	h.key("g")
	h.key("m")
	h.until("My task")
	rg := h.m.regionByID("peek")
	if len(h.m.stack) != 1 || h.m.top().sess.Path() != "/p" || strings.Join(rg.paths, ",") != "/mine" {
		t.Fatalf("stack %d, region %v", len(h.m.stack), rg.paths)
	}
	// On a screen without the region it opens as a screen.
	h.m.open("/q", false)
	h.until("Quiet")
	h.key("g")
	h.key("m")
	h.until("Mine page")
	if len(h.m.stack) != 1 || h.m.top().sess.Path() != "/mine" {
		t.Fatalf("stack %d", len(h.m.stack))
	}
}

func TestOverlayTransientRegion(t *testing.T) {
	r := regionRenderers()
	Region(r, "t.fly@1", Overlay, shell.RegionReset, RegionPages(2), Transient())
	p := testPage("/p", "P", entry("a", "Alpha"))
	p.Actions = []halyard.Action{nav("open", "/deep")}
	tasks := testPage("/tasks", "Tasks", entry("t1", "Task one"))
	next := halyard.Action{ID: "next", Kind: halyard.KindOpen, Label: "Next", To: "/tasks?page=2", Key: "N", Scope: halyard.Scope{Level: halyard.LevelPage}}
	tasks.Actions = []halyard.Action{next}
	s := &server{pages: map[string]*halyard.Page{
		"/p": p, "/tasks": tasks, "/deep": testPage("/deep", "Deep", entry("d", "D")),
	}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p",
		Regions: []halyard.Region{{ID: "peek", Type: "t.fly@1"}}}
	withMenu(s, testEntry{label: "Home", path: "/p"}, testEntry{label: "Tasks", path: "/tasks", region: "peek", key: "t"})
	h := newMulti(t, s, r)
	h.until("Alpha")
	h.until("Tasks")
	if len(h.m.shownRegions(Overlay)) != 0 {
		t.Fatal("an empty overlay shows")
	}
	h.key("g")
	h.key("t")
	h.until("Task one")
	rg := h.m.regionByID("peek")
	if !h.m.hasMenu() || len(h.m.shownRegions(Overlay)) != 1 {
		t.Fatal("the overlay hides the menu, or does not show")
	}
	// Paging the region page updates it in place; the screen stays.
	h.key("tab")
	h.key("tab")
	if h.m.focus != "peek" {
		t.Fatalf("focus %q", h.m.focus)
	}
	h.key("N")
	h.wait(func() bool { return strings.Join(rg.paths, ",") == "/tasks?page=2" })
	if len(h.m.stack) != 1 || h.m.top().sess.Path() != "/p" {
		t.Fatalf("stack %d", len(h.m.stack))
	}
	// Another screen closes the transient region.
	h.key("tab")
	h.key("enter")
	h.until("Deep")
	if len(rg.paths) != 0 || rg.pv != nil {
		t.Fatalf("region %v kept on another screen", rg.paths)
	}
}
