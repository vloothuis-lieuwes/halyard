package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

func TestSendable(t *testing.T) {
	for k, want := range map[string]bool{
		"x": true, "X": true, "+": true, "ctrl++": true, "ctrl+x": true, "alt+shift+x": true,
		"delete": true, "f1": true, "f12": true, "ctrl+f5": true, "é": true,
		"stop": false, "x/y": false, "\u0085": false, "\u2028": false, "\u2029": false, "\u202e": false, "\u200b": false, "\x1b": false, "f13": false, "f0": false, "f01": false,
		"shift+ctrl+x": false, "ctrl+ctrl+x": false, "hyper+x": false, "": false, " ": false,
	} {
		if got := sendable(k); got != want {
			t.Errorf("sendable(%q) = %v, want %v", k, got, want)
		}
	}
}

func TestBarLabelCannotSpoofHints(t *testing.T) {
	got := barLabel("Save · q quit\x1b[31m\u202e\u2028\u0085\n" + strings.Repeat("x", 500))
	if strings.Contains(got, "·") || strings.ContainsAny(got, "\x1b\u202e\u2028\u0085\n") {
		t.Fatalf("label %q", got)
	}
	if w := lipgloss.Width(got); w > maxHintLabel {
		t.Fatalf("label is %d cells", w)
	}
}

func TestFitKeepsHelpAndOrder(t *testing.T) {
	var hs []hint
	for _, k := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"} {
		hs = append(hs, hint{key: k, label: "label " + k})
	}
	full := plain(fit(1000, "● live", hs, helpHint()))
	for _, w := range []int{20, 40, 80, 160} {
		got := plain(fit(w, "● live", hs, helpHint()))
		if lipgloss.Width(got) > w {
			t.Errorf("width %d: %d cells", w, lipgloss.Width(got))
		}
		if !strings.HasSuffix(got, "? help") {
			t.Errorf("width %d: no help: %q", w, got)
		}
		// The hints are a prefix of the full list.
		body := strings.TrimSuffix(strings.TrimPrefix(got, "● live  "), "? help")
		if !strings.HasPrefix(full[len("● live  "):], body) {
			t.Errorf("width %d: %q is not a prefix of %q", w, body, full)
		}
	}
	// A status too long for any hint is cut; help stays.
	got := plain(fit(40, "● live · "+strings.Repeat("s", 100), hs, helpHint()))
	if !strings.HasSuffix(got, "? help") || lipgloss.Width(got) > 40 {
		t.Fatalf("long status: %q", got)
	}
}

// keyPage has a selection action and a page action on key x, a page
// action on y, a main page action on m and an action of a vocabulary
// kind on v.
func keyPage() *halyard.Page {
	a := entry("a", "Alpha")
	a.Class = "c"
	b := entry("b", "Beta")
	b.Class = "c2"
	p := testPage("/p", "P", a, b)
	p.Classes = map[string]halyard.Class{"c": {Actions: []string{"sel"}}, "c2": {Actions: []string{"bact"}}}
	block := halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{ID: "a"}}
	pg := halyard.Scope{Level: halyard.LevelPage}
	p.Actions = []halyard.Action{
		{ID: "sel", Label: "Row thing", Kind: halyard.KindSubmit, Key: "x", Scope: block},
		{ID: "bact", Label: "Beta thing", Kind: halyard.KindSubmit, Scope: halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{ID: "b"}}},
		{ID: "pagex", Label: "Page thing", Kind: halyard.KindSubmit, Key: "x", Scope: pg},
		{ID: "pagey", Label: "Other page thing", Kind: halyard.KindSubmit, Key: "y", Scope: pg},
		{ID: "new", Label: "New task", Kind: halyard.KindSubmit, Key: "n", Weight: "main", Scope: pg},
		{ID: "vocab", Label: "Copy", Kind: "t.copy@1", Key: "v", Scope: pg},
		{ID: "stop", Label: "Bad key", Kind: halyard.KindSubmit, Key: "stop", Scope: pg},
	}
	return p
}

func TestBarShowsWhatKeysRun(t *testing.T) {
	s := &server{pages: map[string]*halyard.Page{"/p": keyPage()}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, nil)
	h.until("Alpha")
	f := h.footer()
	if strings.Count(f, "Row thing") != 1 {
		t.Errorf("footer %q repeats what enter does", f)
	}
	for _, want := range []string{"enter/x Row thing", "y Other page thing", "? help"} {
		if !strings.Contains(f, want) {
			t.Errorf("footer %q lacks %q", f, want)
		}
	}
	for _, not := range []string{"Page thing ·", "New task", "Copy", "Bad key", "stop"} {
		if strings.Contains(f, not) {
			t.Errorf("footer %q shows %q", f, not)
		}
	}
	// The main page action is in the header, under the frame's top edge.
	if head := strings.Split(plain(h.m.render()), "\n")[1]; !strings.Contains(head, "n New task") {
		t.Errorf("header lacks the main action: %q", head)
	}
	h.key("x")
	h.until("Alpha")
	waitSubmit(t, s, "sel", "a")
	h.key("y")
	waitSubmit(t, s, "pagey", "")
	// On Beta, x is the page's.
	h.key("j")
	if f := h.footer(); !strings.Contains(f, "x Page thing") {
		t.Fatalf("footer on Beta %q", f)
	}
}

func waitSubmit(t *testing.T, s *server, action, subject string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if got := s.lastSubmit(); got.Action == action && (subject == "" || got.Subject == subject) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no submit of %s on %q; last %+v", action, subject, s.lastSubmit())
}

func TestBarFitsManyActions(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"))
	for i := range 200 {
		p.Actions = append(p.Actions, halyard.Action{ID: "p" + string(rune('a'+i%26)) + strings.Repeat("x", i/26), Label: strings.Repeat("Long label ", 10), Kind: halyard.KindSubmit, Key: string(rune('A' + i%26)), Scope: halyard.Scope{Level: halyard.LevelPage}})
	}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, nil)
	h.until("Alpha")
	f := h.footer()
	if !strings.HasSuffix(f, "? help") || lipgloss.Width(f) > h.m.width {
		t.Fatalf("footer %q", f)
	}
}

func TestDangerKeyWaitsAfterItAppears(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"))
	p.Actions = []halyard.Action{{ID: "del", Label: "Delete", Kind: halyard.KindSubmit, Key: "d", Weight: "danger", Scope: halyard.Scope{Level: halyard.LevelPage}}}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	old := dangerDelay
	dangerDelay = time.Hour
	t.Cleanup(func() { dangerDelay = old })
	h := newMulti(t, s, nil)
	h.until("Alpha")
	h.key("d")
	h.until("press it again")
	if got := s.lastSubmit(); got.Action != "" {
		t.Fatalf("submitted %+v", got)
	}
	dangerDelay = 0
	h.key("d")
	waitSubmit(t, s, "del", "")
}

func TestLensGetsOnlyItsKeys(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"), entry("b", "Beta"))
	p.Lens = "t.strip@1"
	p.Actions = []halyard.Action{
		{ID: "hact", Label: "Server h", Kind: halyard.KindSubmit, Key: "h", Scope: halyard.Scope{Level: halyard.LevelPage}},
		{ID: "zact", Label: "Server z", Kind: halyard.KindSubmit, Key: "z", Scope: halyard.Scope{Level: halyard.LevelPage}},
	}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	var views []*testLens
	got := map[string]int{}
	r := hostRenderers(&views, func(l *testLens) map[string]func() tea.Cmd {
		l.hints = []KeyHint{{Keys: []string{"h", "l"}, Label: "lane"}, {Keys: []string{"q", "tab", "a"}, Label: "early"}, {Keys: []string{"enter"}, Label: "peek"}}
		return map[string]func() tea.Cmd{
			"h": func() tea.Cmd { got["h"]++; return nil },
			"z": func() tea.Cmd { got["z"]++; return nil },
		}
	}, nil)
	h := newMulti(t, s, r)
	h.until("LENS")
	f := h.footer()
	if !strings.Contains(f, "enter peek") || !strings.Contains(f, "h/l lane") || !strings.Contains(f, "z Server z") {
		t.Fatalf("footer %q", f)
	}
	if strings.Contains(f, "Server h") || strings.Contains(f, "early") {
		t.Fatalf("footer shows a key the lens takes or never gets: %q", f)
	}
	h.key("h")
	h.key("z")
	waitSubmit(t, s, "zact", "")
	if got["h"] != 1 || got["z"] != 0 {
		t.Fatalf("lens got %v", got)
	}
}

func TestLensKeysPanic(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"))
	p.Lens = "t.strip@1"
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	r := NewRenderers()
	r.Vocabulary(testManifest)
	Lens(r, "t.strip@1", func(*halyard.Page) bool { return true }, func(LensEnv) LensView { return &keysPanicLens{} })
	h := newMulti(t, s, r)
	h.until("Alpha")
	if f := h.footer(); !strings.HasSuffix(f, "? help") {
		t.Fatalf("footer %q", f)
	}
}

type keysPanicLens struct{ cheapLens }

func (*keysPanicLens) SetPage(p *LensPage)             {}
func (*keysPanicLens) View(int, int, LensState) string { return "Alpha" }
func (*keysPanicLens) Selected() string                { return "" }
func (*keysPanicLens) Keys() []KeyHint                 { panic("boom") }

func TestBarInDutch(t *testing.T) {
	setLocale("nl", "")
	t.Cleanup(func() { setLocale("en", "") })
	s := &server{pages: map[string]*halyard.Page{"/p": keyPage()}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p", Lang: "nl"}
	h := newMulti(t, s, nil)
	h.until("Alpha")
	f := h.footer()
	for _, want := range []string{"tab venster", "? hulp", "p pagina"} {
		if !strings.Contains(f, want) {
			t.Errorf("footer %q lacks %q", f, want)
		}
	}
	if Lang() != "nl" {
		t.Errorf("Lang() = %q", Lang())
	}
}

func TestBarPerFocus(t *testing.T) {
	s := &server{pages: map[string]*halyard.Page{"/p": keyPage()}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	withMenu(s, testEntry{label: "Home", path: "/p", key: "h"})
	h := newMulti(t, s, nil)
	h.until("Alpha")
	h.until("Home")
	h.key("?")
	if f := h.footer(); !strings.Contains(f, "any other key closes") || strings.Contains(f, "? help") {
		t.Fatalf("help footer %q", f)
	}
	h.key("x")
	h.key("g")
	if f := h.footer(); !strings.Contains(f, "h Home") {
		t.Fatalf("g footer %q", f)
	}
	h.key("j")
	h.key("tab")
	if h.m.focus != menuID {
		t.Fatalf("focus %q", h.m.focus)
	}
	if f := h.footer(); !strings.Contains(f, "enter open") {
		t.Fatalf("menu pane footer %q", f)
	}
	h.key("tab")
	h.key("p")
	if f := h.footer(); strings.Contains(f, "? help") {
		t.Fatalf("menu footer %q", f)
	}
}

func TestEnterMergesOnlyItsOwnAction(t *testing.T) {
	a := entry("a", "Alpha")
	a.Class = "c"
	p := testPage("/p", "P", a)
	p.Classes = map[string]halyard.Class{"c": {Actions: []string{"sel", "del"}}}
	block := halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{ID: "a"}}
	p.Actions = []halyard.Action{
		{ID: "sel", Label: "Close", Kind: halyard.KindSubmit, Key: "c", Scope: block},
		{ID: "del", Label: "Close", Kind: halyard.KindSubmit, Key: "d", Weight: "danger", Scope: block},
	}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, nil)
	h.until("Alpha")
	// Two actions: enter shows a menu, and neither key joins it.
	if f := h.footer(); strings.Contains(f, "enter/") || !strings.Contains(f, "c Close") || !strings.Contains(f, "d Close") {
		t.Fatalf("footer %q", f)
	}
}

func TestAtMostFourLensHints(t *testing.T) {
	p := testPage("/p", "P", entry("a", "Alpha"))
	p.Lens = "t.strip@1"
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	var views []*testLens
	r := hostRenderers(&views, func(l *testLens) map[string]func() tea.Cmd {
		for _, k := range []string{"1", "2", "3", "4", "5", "6"} {
			l.hints = append(l.hints, KeyHint{Keys: []string{k}, Label: "lens" + k})
		}
		return nil
	}, nil)
	h := newMulti(t, s, r)
	h.until("LENS")
	f := h.footer()
	if !strings.Contains(f, "4 lens4") || strings.Contains(f, "lens5") {
		t.Fatalf("footer %q", f)
	}
}

func TestDangerKeyWaitsAfterItChanges(t *testing.T) {
	pv := &pageView{}
	now := time.Now()
	del := &halyard.Action{ID: "del", Weight: "danger"}
	b := binding{key: "d", action: del, subject: "a"}
	noteDanger(pv, []binding{b}, now.Add(-time.Hour))
	if tooSoon(pv, b, now) {
		t.Fatal("an old binding waits")
	}
	other := binding{key: "d", action: &halyard.Action{ID: "purge", Weight: "danger"}, subject: "a"}
	noteDanger(pv, []binding{other}, now)
	if !tooSoon(pv, other, now.Add(100*time.Millisecond)) {
		t.Fatal("a new action under the same key does not wait")
	}
	if _, ok := pv.dangerSeen[dangerKey(b)]; ok {
		t.Fatal("the old binding is kept")
	}
}

func TestBarWorstCaseTime(t *testing.T) {
	a := entry("a", "Alpha")
	a.Class = "c"
	p := testPage("/p", "P", a)
	var cls []string
	keys := []rune("abcdefhilmnostuwxyzABCDEFHIJKLMNOPQRSTUVWXYZ0123456789")
	for i := range 2000 {
		id := "x" + strings.Repeat("y", i%7) + string(rune('a'+i%26)) + string(rune('a'+i/26%26)) + string(rune('a'+i/676))
		sc := halyard.Scope{Level: halyard.LevelPage}
		if i%2 == 0 {
			sc = halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{ID: "a"}}
			cls = append(cls, id)
		}
		p.Actions = append(p.Actions, halyard.Action{ID: id, Label: strings.Repeat("Label ", 20), Kind: halyard.KindSubmit, Key: string(keys[i%len(keys)]), Scope: sc})
	}
	p.Classes = map[string]halyard.Class{"c": {Actions: cls}}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, nil)
	h.until("Alpha")
	start := time.Now()
	for range 20 {
		h.footer()
	}
	if d := time.Since(start) / 20; d > 50*time.Millisecond {
		t.Fatalf("a frame took %v", d)
	}
	if f := h.footer(); lipgloss.Width(f) > h.m.width || !strings.HasSuffix(f, "? help") {
		t.Fatalf("footer %q", f)
	}
}
