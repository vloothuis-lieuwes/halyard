package tui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/baseline"
)

// TestMain runs the tests without the user's own editor: with $VISUAL or
// $EDITOR set, a long text opens in it.
func TestMain(m *testing.M) {
	os.Unsetenv("VISUAL")
	os.Unsetenv("EDITOR")
	os.Exit(m.Run())
}

// press sends a key with a code and modifiers.
func (h *harness) press(code rune, mod tea.KeyMod) {
	_, cmd := h.m.Update(tea.KeyPressMsg{Code: code, Mod: mod})
	h.run(cmd)
}

// footer returns the status line as drawn.
func (h *harness) footer() string {
	s := h.m.render()
	return s[strings.LastIndex(s, "\n")+1:]
}

// bodyPages is a task page whose body block has an edit action that asks
// for input, and the page that asks: one form with one Markdown long text.
func bodyPages() (*halyard.Page, *halyard.Page) {
	body := entry("body", "Description")
	body.Class = "body"
	body.Props = halyard.Props{"text": "Hello brave new world"}
	t := page("/t", "Task", entry("head", "Header"), body)
	t.Actions = []halyard.Action{
		{ID: "edit", Label: "Edit description", Kind: halyard.KindSubmit, Key: "b", Touches: []string{"text"}, Scope: halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{ID: "body"}}},
		{ID: "quote", Label: "Comment on the passage", Kind: halyard.KindSubmit,
			Scope: halyard.Scope{Level: halyard.LevelGesture, Gesture: halyard.GestureQuote, Target: &halyard.Target{ID: "body"}}},
	}
	t.Classes = map[string]halyard.Class{"body": {Actions: []string{"edit", "quote"}}}
	act := page("/act", "Edit description", inputBlock("content", "Description", halyard.Props{"name": "content", "input": "longtext", "format": "markdown", "value": "old"}))
	act.Markup = []halyard.Markup{{ID: "form", Kind: "halyard.form@1", Label: "Edit description", Start: "content", End: "content"}}
	act.Actions = []halyard.Action{{ID: "save", Label: "Save", Kind: halyard.KindSubmit, Weight: "main", Key: "Enter", Scope: formScope("form")}}
	return t, act
}

func bodyServer(save func(n int) *halyard.Outcome) *server {
	t, act := bodyPages()
	s := &server{pages: map[string]*halyard.Page{"/t": t, "/act": act}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/t"}
	saves := 0
	s.outcome = func(sub *halyard.Submit) *halyard.Outcome {
		switch sub.Action {
		case "edit":
			return &halyard.Outcome{Outcome: halyard.Refused, To: "/act", Refused: []halyard.Problem{{Code: "needs_input", Subject: "body"}}}
		case "save":
			saves++
			return save(saves)
		}
		return &halyard.Outcome{Outcome: halyard.Stored}
	}
	return s
}

func stored() *halyard.Outcome {
	return &halyard.Outcome{Outcome: halyard.Stored, Dismiss: true}
}

// openEditor opens the body editor from the task page with enter.
func openEditor(t *testing.T, s *server) *harness {
	t.Helper()
	h := newMulti(t, s, nil)
	h.until("Hello brave")
	if f := h.footer(); !strings.Contains(f, "enter Edit description") {
		t.Fatalf("footer does not say what enter does: %q", f)
	}
	h.key("enter")
	h.until("ctrl+s save · esc close")
	if h.m.form == nil || h.m.form.editorField() == nil || !h.m.form.auto {
		t.Fatal("the editor did not open by itself")
	}
	return h
}

func TestBodyEditorSavesAndCloses(t *testing.T) {
	s := bodyServer(func(n int) *halyard.Outcome {
		if n == 1 {
			return &halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{{Code: "stale", Subject: "form", Detail: "Changed meanwhile."}}}
		}
		return stored()
	})
	h := openEditor(t, s)
	if lines := strings.Count(h.m.form.view(100, 25), "\n"); lines < 20 {
		t.Fatalf("the editor uses %d lines, not the pane", lines)
	}
	h.key("x")
	h.ctrl('s')
	h.until("Changed meanwhile.")
	if h.m.form == nil || h.m.form.saving {
		t.Fatal("a refusal closed the editor or left it locked")
	}
	h.ctrl('s')
	h.wait(func() bool { return h.m.form == nil && len(h.m.stack) == 1 })
	if p := h.m.top().sess.Path(); p != "/t" {
		t.Fatalf("back on %q", p)
	}
	got := s.lastSubmit()
	if v, _ := got.Values["content"].(string); v != "oldx" && v != "xold" {
		t.Fatalf("values %v", got.Values)
	}
	want := halyard.Stack{{Path: "/t"}, {Path: "/act", Intent: halyard.IntentTask}}
	if !slices.Equal(got.Stack, want) {
		t.Fatalf("stack %v, want %v", got.Stack, want)
	}
}

func TestBodyEditorEscAsksBeforeDiscarding(t *testing.T) {
	h := openEditor(t, bodyServer(func(int) *halyard.Outcome { return stored() }))
	h.key("x")
	h.key("esc")
	h.until("Discard changes?")
	h.key("enter") // Keep editing
	if h.m.form == nil || len(h.m.stack) != 2 {
		t.Fatal("keep editing closed the editor")
	}
	h.key("esc")
	h.until("Discard changes?")
	h.key("j")
	h.key("enter")
	if h.m.form != nil || len(h.m.stack) != 1 {
		t.Fatalf("discard left form %v, stack %d", h.m.form != nil, len(h.m.stack))
	}
}

func TestBodyEditorKeysWhileSaving(t *testing.T) {
	h := openEditor(t, bodyServer(func(int) *halyard.Outcome { return stored() }))
	f := h.m.form
	f.saving = true
	before := f.fields[0].area.Value()
	h.key("y")
	h.key("esc")
	if f.fields[0].area.Value() != before || h.m.form != f || h.m.menu != nil {
		t.Fatal("keys changed the editor while it saves")
	}
	if !strings.Contains(f.view(100, 20), T("Saving…")) {
		t.Fatal("no saving hint")
	}
}

func TestSplitWords(t *testing.T) {
	for in, want := range map[string][]string{
		"vim":                       {"vim"},
		"  code   --wait ":          {"code", "--wait"},
		`"/Apps/My Editor" -w`:      {"/Apps/My Editor", "-w"},
		`'a b'c "d\"e" f\ g`:        {"a bc", `d"e`, "f g"},
		"vi; rm -rf ~ $(x) | y":     {"vi;", "rm", "-rf", "~", "$(x)", "|", "y"},
		`""`:                        {""},
		"emacs -nw\t--no-site-file": {"emacs", "-nw", "--no-site-file"},
	} {
		got, ok := splitWords(in)
		if !ok || !slices.Equal(got, want) {
			t.Errorf("splitWords(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{`'open`, `"open`, `trail\`} {
		if _, ok := splitWords(bad); ok {
			t.Errorf("splitWords(%q) accepted", bad)
		}
	}
	env := map[string]string{"EDITOR": "nano", "VISUAL": "  "}
	if w, ok := editorCommand(func(k string) string { return env[k] }); !ok || w[0] != "nano" {
		t.Errorf("EDITOR not used: %q", w)
	}
	env["VISUAL"] = "hx"
	if w, _ := editorCommand(func(k string) string { return env[k] }); w[0] != "hx" {
		t.Errorf("VISUAL not preferred: %q", w)
	}
	if _, ok := editorCommand(func(string) string { return "" }); ok {
		t.Error("no editor set, but one found")
	}
}

// fakeEditor replaces the external editor with edit, run on the file path.
func fakeEditor(t *testing.T, edit func(args []string, path string) error) {
	t.Helper()
	t.Setenv("VISUAL", `"my editor" --wait`)
	old := runEditor
	t.Cleanup(func() { runEditor = old })
	runEditor = func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
		return func() tea.Msg { return fn(edit(c.Args, c.Args[len(c.Args)-1])) }
	}
}

func TestExternalEditorSendsTheChange(t *testing.T) {
	var path string
	s := bodyServer(func(int) *halyard.Outcome { return stored() })
	h := openEditor(t, s)
	fakeEditor(t, func(args []string, p string) error {
		path = p
		if !slices.Equal(args[:2], []string{"my editor", "--wait"}) {
			return fmt.Errorf("args %q", args)
		}
		st, err := os.Stat(p)
		if err != nil || st.Mode().Perm() != 0o600 {
			return fmt.Errorf("file mode %v %v", st.Mode(), err)
		}
		dst, err := os.Stat(filepath.Dir(p))
		if err != nil || dst.Mode().Perm() != 0o700 {
			return fmt.Errorf("dir mode %v %v", dst.Mode(), err)
		}
		if b, _ := os.ReadFile(p); string(b) != "old" {
			return fmt.Errorf("file holds %q", b)
		}
		return os.WriteFile(p, []byte("new\r\ntext‮\n"), 0o600)
	})
	if !strings.Contains(h.m.form.view(100, 20), "ctrl+e") {
		t.Fatal("hint has no ctrl+e")
	}
	h.ctrl('e')
	h.wait(func() bool { return h.m.form == nil && len(h.m.stack) == 1 })
	if v := s.lastSubmit().Values["content"]; v != "new\ntext" {
		t.Fatalf("sent %q", v)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("temp dir left: %v", err)
	}
	if len(h.m.tempDirs) != 0 {
		t.Fatalf("temp dirs tracked: %v", h.m.tempDirs)
	}
}

func TestExternalEditorFailureKeepsText(t *testing.T) {
	s := bodyServer(func(int) *halyard.Outcome { return stored() })
	h := openEditor(t, s)
	fakeEditor(t, func(_ []string, p string) error {
		os.WriteFile(p, []byte("lost"), 0o600)
		return fmt.Errorf("exit status 1")
	})
	h.ctrl('e')
	h.until("the text is unchanged")
	if v := h.m.form.fields[0].area.Value(); v != "old" || s.count() != 1 {
		t.Fatalf("text %q, submits %d", v, s.count())
	}
}

func TestExternalEditorReturningAtOnce(t *testing.T) {
	h := openEditor(t, bodyServer(func(int) *halyard.Outcome { return stored() }))
	fakeEditor(t, func([]string, string) error { return nil })
	h.ctrl('e')
	h.until("code --wait")
}

func TestExternalEditorAfterTheFormClosed(t *testing.T) {
	paths := make(chan string, 1)
	h := openEditor(t, bodyServer(func(int) *halyard.Outcome { return stored() }))
	fakeEditor(t, func(_ []string, p string) error {
		paths <- p
		return os.WriteFile(p, []byte("mine"), 0o600)
	})
	h.ctrl('e')
	h.m.form = nil // the box closed while the editor ran
	h.until("Your text is in")
	path := <-paths
	t.Cleanup(func() { os.RemoveAll(filepath.Dir(path)) })
	if b, err := os.ReadFile(path); err != nil || string(b) != "mine" {
		t.Fatalf("text not kept: %q %v", b, err)
	}
}

func TestReadEditedRefusesOtherFiles(t *testing.T) {
	dir := t.TempDir()
	big := filepath.Join(dir, "big")
	os.WriteFile(big, make([]byte, maxEdited+1), 0o600)
	if _, err := readEdited(big); err == nil {
		t.Error("a file over the limit was read")
	}
	many := filepath.Join(dir, "many")
	os.WriteFile(many, []byte(strings.Repeat("x\n", maxEditedLines+1)), 0o600)
	if _, err := readEdited(many); err == nil {
		t.Error("a file over the line limit was read")
	}
	most := filepath.Join(dir, "most")
	os.WriteFile(most, []byte(strings.Repeat("x\n", maxEditedLines)), 0o600)
	if _, err := readEdited(most); err != nil {
		t.Errorf("a file at the line limit: %v", err)
	}
	link := filepath.Join(dir, "link")
	os.Symlink(big, link)
	if _, err := readEdited(link); err == nil {
		t.Error("a symlink was read")
	}
	ok := filepath.Join(dir, "ok")
	os.WriteFile(ok, []byte("a\x1b[2Jb\r\n"), 0o600)
	if s, err := readEdited(ok); err != nil || s != "a�[2Jb" {
		t.Errorf("read %q %v", s, err)
	}
}

func TestBoxHintListsOnlyKeysThatWork(t *testing.T) {
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "")
	long := &form{fields: []*field{newField(input{Name: "a", Type: "longtext"}, 80), newField(input{Name: "b", Type: "text"}, 80)}}
	if h := long.hint(); !strings.Contains(h, "enter new line") || !strings.Contains(h, "ctrl+s submit") || strings.Contains(h, "enter or ctrl+s") || strings.Contains(h, "ctrl+e") {
		t.Errorf("long text hint %q", h)
	}
	long.focus = 1
	if h := long.hint(); !strings.Contains(h, "enter or ctrl+s submit") || strings.Contains(h, "new line") {
		t.Errorf("text hint %q", h)
	}
	one := &form{fields: []*field{newField(input{Name: "c", Type: "choice"}, 80)}}
	if h := one.hint(); strings.Contains(h, "tab next") || !strings.Contains(h, "←/→ choose") {
		t.Errorf("choice hint %q", h)
	}
}

// stopsPage has display-only rows, a row that opens, a header with its
// own action, and a form whose header has only the form's action.
func stopsPage() *halyard.Page {
	p := page("/s", "Stops", entry("note", "Just text"), entry("go", "Opens"), entry("hist1", "Changed title"),
		entry("hist2", "Changed status"), inputBlock("in", "Name", halyard.Props{"name": "n"}))
	p.Markup = []halyard.Markup{
		{ID: "sec", Kind: "halyard.section@1", Label: "Comments", Start: "go", End: "go"},
		{ID: "hist", Kind: "halyard.section@1", Label: "Changes", Start: "hist1", End: "hist2"},
		{ID: "f", Kind: "halyard.form@1", Label: "Rename", Start: "in", End: "in"},
	}
	p.Actions = []halyard.Action{
		{ID: "open", Label: "Open", Kind: halyard.KindOpen, To: "/x", Scope: halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{ID: "go"}}},
		{ID: "add", Label: "Add comment", Kind: halyard.KindOpen, To: "/new", Key: "c", Scope: halyard.Scope{Level: halyard.LevelMarkup, Target: &halyard.Target{ID: "sec"}}},
		{ID: "rename", Label: "Rename", Kind: halyard.KindSubmit, Scope: formScope("f")},
	}
	return p
}

func TestCursorStopsOnlyOnActionableRows(t *testing.T) {
	s := &server{pages: map[string]*halyard.Page{"/s": stopsPage()}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/s"}
	h := newMulti(t, s, nil)
	screen := ansi.Strip(h.until("Changed status"))
	pv := h.m.top()
	var stops []string
	for i, r := range pv.rows {
		if pv.stop(i) {
			stops = append(stops, r.id())
		}
	}
	want := []string{"sec", "go", "in", "\x00f\x00rename"}
	if !slices.Equal(stops, want) {
		t.Fatalf("stops %q, want %q", stops, want)
	}
	if !strings.Contains(screen, "Comments · Add comment c") {
		t.Fatalf("header action not inline:\n%s", screen)
	}
	opens := false
	for _, l := range strings.Split(screen, "\n") {
		if strings.Contains(l, "Opens") && strings.Contains(l, "›") {
			opens = true
		}
		if strings.Contains(l, "Just text") && strings.Contains(l, "›") {
			t.Fatalf("display row marked as opening: %q", l)
		}
	}
	if !opens {
		t.Fatalf("no › on the row that opens:\n%s", screen)
	}
	for _, c := range []struct{ key, id, enter string }{
		{"", "go", "enter " + T("open")},
		{"k", "sec", "enter " + T("open")},
		{"j", "go", "enter " + T("open")},
		{"j", "in", "enter " + T("edit")},
		{"j", "\x00f\x00rename", "enter Rename"},
		{"k", "in", "enter " + T("edit")},
	} {
		if c.key != "" {
			h.key(c.key)
		}
		if id := pv.selectedID(); id != c.id {
			t.Fatalf("after %q selected %q, want %q", c.key, id, c.id)
		}
		if f := h.footer(); !strings.Contains(f, c.enter) {
			t.Fatalf("footer %q, want %q", f, c.enter)
		}
	}
}

func TestScrollBetweenFarStops(t *testing.T) {
	blocks := []halyard.Block{entry("first", "First")}
	for i := range 80 {
		blocks = append(blocks, entry(fmt.Sprintf("h%d", i), fmt.Sprintf("History line %d", i)))
	}
	blocks = append(blocks, entry("last", "Last"))
	p := page("/l", "Long", blocks...)
	p.Actions = []halyard.Action{
		{ID: "o1", Label: "Open", Kind: halyard.KindOpen, To: "/x", Scope: halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{ID: "first"}}},
		{ID: "o2", Label: "Open", Kind: halyard.KindOpen, To: "/y", Scope: halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{ID: "last"}}},
	}
	s := &server{pages: map[string]*halyard.Page{"/l": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/l"}
	h := newMulti(t, s, nil)
	first := h.until("History line 3")
	pv := h.m.top()
	if pv.selectedID() != "first" {
		t.Fatalf("selected %q", pv.selectedID())
	}
	h.key("j")
	if pv.top == 0 || pv.selectedID() != "first" && pv.sel != -1 {
		t.Fatalf("j did not scroll: top %d sel %d", pv.top, pv.sel)
	}
	seen := map[string]bool{}
	for _, l := range strings.Split(first+"\n"+h.m.render(), "\n") {
		l = ansi.Strip(l)
		if i := strings.Index(l, "History line "); i >= 0 {
			seen[strings.TrimSpace(l[i:])] = true
		}
	}
	for range 20 {
		h.m.render()
		h.key("j")
		h.m.render()
		for _, l := range strings.Split(h.m.render(), "\n") {
			l = ansi.Strip(l)
			if i := strings.Index(l, "History line "); i >= 0 {
				seen[strings.TrimSpace(l[i:])] = true
			}
		}
		if pv.selectedID() == "last" {
			break
		}
	}
	if pv.selectedID() != "last" {
		t.Fatalf("never reached the last stop: sel %d top %d", pv.sel, pv.top)
	}
	for i := range 80 {
		if !seen[fmt.Sprintf("History line %d", i)] {
			t.Fatalf("history line %d was never on screen: %v", i, seen)
		}
	}
	h.key("g")
	if pv.selectedID() != "first" {
		t.Fatalf("g selected %q", pv.selectedID())
	}
	h.m.render()
	h.ctrl('d')
	if pv.top == 0 {
		t.Fatal("ctrl+d did not scroll")
	}
}

func TestPageWithoutStopsHasNoSelection(t *testing.T) {
	s := &server{pages: map[string]*halyard.Page{"/n": page("/n", "N", entry("a", "Alpha"), entry("b", "Beta"))}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/n"}
	h := newMulti(t, s, nil)
	h.until("Beta")
	if _, ok := h.m.top().selected(); ok {
		t.Fatal("a display-only row is selected")
	}
	if f := h.footer(); strings.Contains(f, "enter") {
		t.Fatalf("footer offers enter: %q", f)
	}
	h.key("enter") // nothing to run
}

func navServer() *server {
	s := &server{pages: map[string]*halyard.Page{}}
	for _, p := range []string{"/a", "/b", "/c", "/d"} {
		s.pages[p] = page(p, "Page "+p[1:], entry("x"+p[1:], "Body "+p[1:]))
	}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/a"}
	return s
}

func paths(m *model) []string {
	var out []string
	for _, pv := range m.stack {
		out = append(out, pv.sess.Path()+"|"+pv.intent)
	}
	return out
}

func TestFollowNavigation(t *testing.T) {
	h := newMulti(t, navServer(), nil)
	h.until("Body a")
	if !h.m.r.Caps().Has(halyard.NavCap) {
		t.Fatal("nav@1 not claimed")
	}
	m := h.m
	m.follow(halyard.Nav{To: "/b"})
	m.follow(halyard.Nav{To: "/c", Intent: halyard.IntentTask})
	m.follow(halyard.Nav{To: "/d", Intent: halyard.IntentReplace})
	if got := paths(m); !slices.Equal(got, []string{"/a|", "/b|", "/d|task"}) {
		t.Fatalf("stack %q", got)
	}
	b := m.stack[1]
	m.follow(halyard.Nav{To: "/b"}) // drill: pushed, a new screen with the same path
	if got := paths(m); len(got) != 4 || m.top() == b {
		t.Fatalf("stack %q", got)
	}
	top := m.top()
	m.follow(halyard.Nav{To: "/b"}) // the same page again: no push
	if m.top() != top || len(m.stack) != 4 {
		t.Fatal("a drill to the current path pushed")
	}
	m.follow(halyard.Nav{Dismiss: true, Until: "/b"}) // the nearest /b below the top
	if got := paths(m); !slices.Equal(got, []string{"/a|", "/b|"}) || m.top() != b {
		t.Fatalf("until /b: %q", got)
	}
	m.follow(halyard.Nav{Dismiss: true, Until: "/a"})
	if got := paths(m); !slices.Equal(got, []string{"/a|"}) {
		t.Fatalf("until /a: %q", got)
	}
	m.follow(halyard.Nav{Dismiss: true, Until: "/zz"}) // not below: replaces
	if got := paths(m); !slices.Equal(got, []string{"/zz|"}) {
		t.Fatalf("until missing: %q", got)
	}
	m.follow(halyard.Nav{Dismiss: true}) // empty stack: home
	if got := paths(m); !slices.Equal(got, []string{"/a|"}) {
		t.Fatalf("dismiss last: %q", got)
	}
	m.follow(halyard.Nav{Dismiss: true, To: "//evil"})
	if got := paths(m); !slices.Equal(got, []string{"/a|"}) {
		t.Fatalf("bad path followed: %q", got)
	}
	// A revealed screen whose page is not found is dismissed as well.
}

func TestRevealedGoneScreenIsDismissed(t *testing.T) {
	s := navServer()
	h := newMulti(t, s, nil)
	h.until("Body a")
	h.m.follow(halyard.Nav{To: "/b"})
	h.until("Body b")
	h.m.follow(halyard.Nav{To: "/c"})
	h.until("Body c")
	s.mu.Lock()
	delete(s.pages, "/b")
	s.mu.Unlock()
	h.m.follow(halyard.Nav{Dismiss: true})
	h.wait(func() bool { return len(h.m.stack) == 1 })
	if p := h.m.top().sess.Path(); p != "/a" {
		t.Fatalf("top %q", p)
	}
}

func TestDismissActionOnMainScreen(t *testing.T) {
	s := navServer()
	c := s.pages["/c"]
	c.Actions = []halyard.Action{{ID: "done", Label: "Done", Kind: halyard.KindDismiss, Key: "x", Scope: halyard.Scope{Level: halyard.LevelPage}}}
	h := newMulti(t, s, nil)
	h.until("Body a")
	h.m.follow(halyard.Nav{To: "/c"})
	h.until("Body c")
	h.key("x")
	if got := paths(h.m); !slices.Equal(got, []string{"/a|"}) {
		t.Fatalf("stack %q", got)
	}
}

func TestQuoteSelectionSendsThePassage(t *testing.T) {
	s := bodyServer(func(int) *halyard.Outcome { return stored() })
	h := newMulti(t, s, nil)
	h.until("Hello brave")
	h.key("v")
	if h.m.textSel == nil {
		t.Fatal("v did not start a selection")
	}
	h.key("enter")
	if !strings.Contains(h.m.status, T("Select a passage first: v, then the arrows.")) || s.count() != 0 {
		t.Fatalf("enter without a passage: %q, %d submits", h.m.status, s.count())
	}
	h.key("w") // "brave"
	h.key("v")
	for range 5 { // over the space after it, which is trimmed
		h.press(tea.KeyRight, tea.ModShift)
	}
	if f := h.m.selectHint(); !strings.Contains(f, "5/1000") || !strings.Contains(f, "enter Comment on the passage") {
		t.Fatalf("hint %q", f)
	}
	h.key("enter")
	h.wait(func() bool { return s.count() == 1 })
	got := s.lastSubmit()
	want := map[string]any{"quote": "brave", "prefix": "Hello ", "suffix": " new world"}
	if got.Action != "quote" || got.Subject != "body" || fmt.Sprint(got.Values) != fmt.Sprint(want) {
		t.Fatalf("submit %s %s %v", got.Action, got.Subject, got.Values)
	}
	if h.m.textSel != nil {
		t.Fatal("the selection stayed open")
	}
}

func TestQuoteSelectionEscAndOtherEnd(t *testing.T) {
	h := newMulti(t, bodyServer(func(int) *halyard.Outcome { return stored() }), nil)
	h.until("Hello brave")
	h.key("v")
	h.key("v")
	h.key("w")
	h.key("o")
	if s := h.m.textSel; s.cur != 0 || s.anchor != 6 {
		t.Fatalf("o: cur %d anchor %d", s.cur, s.anchor)
	}
	h.key("esc")
	if h.m.textSel != nil {
		t.Fatal("esc kept the selection")
	}
}

func TestQuoteValuesBounds(t *testing.T) {
	text := []rune(strings.Repeat("x", 40) + "  " + strings.Repeat("q", 1000) + " " + strings.Repeat("y", 40))
	s := &textSel{text: text, anchor: 40, cur: 40 + 2 + 1000}
	v, n := s.values()
	if v == nil || n != 1000 {
		t.Fatalf("1000 code points refused: %d", n)
	}
	if p := halyard.QuoteProblem(v); p != "" {
		t.Fatalf("values break the bounds at %s", p)
	}
	if v["prefix"] != strings.Repeat("x", 30)+"  " || v["suffix"] != " "+strings.Repeat("y", 31) {
		t.Fatalf("context %q %q", v["prefix"], v["suffix"])
	}
	s.cur++ // one more code point: "y"
	if v, n := s.values(); v != nil || n != 1002 {
		t.Fatalf("over the bound: %v %d", v != nil, n)
	}
	s.anchor, s.cur = 40, 41 // only spaces
	if v, _ := s.values(); v != nil {
		t.Fatal("white space sent as a passage")
	}
}

func TestQuoteSelectionOnlyForPlainText(t *testing.T) {
	b := &halyard.Block{ID: "x", Type: "other.text@1", Props: halyard.Props{"text": "**md**"}}
	if _, ok := selText(b); ok {
		t.Fatal("a block of another type offered its text prop")
	}
	b.Type = baseline.TypeEntryV1
	if r, ok := selText(b); !ok || string(r) != "**md**" {
		t.Fatal("entry text not offered")
	}
}

func TestLayoutKeepsOffsets(t *testing.T) {
	text := []rune("one two three\nfour")
	got := layout(text, 8)
	var lines []string
	for _, l := range got {
		lines = append(lines, string(text[l.start:l.end]))
	}
	if !slices.Equal(lines, []string{"one two ", "three", "four"}) {
		t.Fatalf("layout %q", lines)
	}
}

func TestChooseFiltersByTyping(t *testing.T) {
	h := newMulti(t, navServer(), nil)
	h.until("Body a")
	var got string
	pick := func(s string) Choice { return Choice{Label: s, Run: func() tea.Cmd { got = s; return nil }} }
	h.run(h.m.choose("Spaces", []Choice{pick("Atlas Projects"), pick("ISMS"), pick("Privacy (AVG)"), pick("CRM")}))
	h.wait(func() bool { return h.m.menu != nil })
	for _, k := range []string{"p", "r", "i"} {
		h.key(k)
	}
	if v := h.m.menu.view(80); strings.Contains(v, "ISMS") || !strings.Contains(v, "Privacy") {
		t.Fatalf("filter shows:\n%s", v)
	}
	h.key("enter")
	if got != "Privacy (AVG)" {
		t.Fatalf("chose %q", got)
	}
}

func TestRegionResetKeepsFocus(t *testing.T) {
	var views []*testLens
	r := hostRenderers(&views, func(l *testLens) map[string]func() tea.Cmd {
		return map[string]func() tea.Cmd{"x": func() tea.Cmd { return l.env.Reset("/b") }}
	}, nil)
	Region(r, "t.pane@1", Leading, halyard.RegionReset)
	s := navServer()
	side := page("/_side", "Side", entry("sw", "Switch"), entry("e", "Entry"))
	side.Lens = "t.strip@1"
	s.pages["/_side"] = side
	s.shell.Regions = []halyard.Region{{ID: "nav", Type: "t.pane@1", Path: "/_side"}}
	h := newMulti(t, s, r)
	h.until("LENS")
	h.key("tab")
	if h.m.focus != "nav" {
		t.Fatalf("focus %q", h.m.focus)
	}
	h.key("x")
	h.until("Body b")
	if h.m.focus != "nav" {
		t.Fatalf("focus moved to %q after a switch", h.m.focus)
	}
}

func (s *server) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.submits)
}

func TestExternalEditorKeepsLongText(t *testing.T) {
	lines := make([]string, 500)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i)
	}
	want := strings.Join(lines, "\n")
	fakeEditor(t, func(_ []string, p string) error {
		return os.WriteFile(p, []byte(want+"\n"), 0o600)
	})
	s := bodyServer(func(int) *halyard.Outcome { return stored() })
	h := openEditor(t, s)
	h.ctrl('e')
	h.wait(func() bool { return h.m.form == nil && len(h.m.stack) == 1 })
	if v := s.lastSubmit().Values["content"]; v != want {
		t.Fatalf("sent %d bytes, want %d", len(fmt.Sprint(v)), len(want))
	}
}

func TestQuoteSelectionRefusesOverTheBound(t *testing.T) {
	s := bodyServer(func(int) *halyard.Outcome { return stored() })
	h := newMulti(t, s, nil)
	h.until("Hello brave")
	h.key("v")
	sel := h.m.textSel
	sel.text = []rune(strings.Repeat("q", maxText))
	sel.lines = nil
	sel.anchor, sel.cur = 0, maxText-1
	start := time.Now()
	out := h.m.selectLines(80, 40)
	if d := time.Since(start); d > 200*time.Millisecond || len(out) != 40 {
		t.Fatalf("worst case: %v, %d lines", d, len(out))
	}
	if f := h.m.selectHint(); !strings.Contains(f, fmt.Sprintf("%d/1000", maxText)) {
		t.Fatalf("hint %q", f)
	}
	h.key("enter")
	if s.count() != 0 || h.m.textSel == nil || !strings.Contains(h.m.status, "1 to 1000") {
		t.Fatalf("over the bound: %d submits, status %q", s.count(), h.m.status)
	}
}

func TestBoxTakesMoreThan99Lines(t *testing.T) {
	h := openEditor(t, bodyServer(func(int) *halyard.Outcome { return stored() }))
	for range 150 {
		h.key("enter")
	}
	if n := strings.Count(h.m.form.editorField().area.Value(), "\n"); n != 150 {
		t.Fatalf("%d line ends", n)
	}
}

// TestRegionTaskReturnsFocus edits a description from an item in a
// trailing region: the needs_input task opens over the screen, and when it
// is stored the region still shows the item, with the focus on the edited
// block.
func TestRegionTaskReturnsFocus(t *testing.T) {
	s := bodyServer(func(int) *halyard.Outcome { return stored() })
	l := page("/l", "List", entry("i1", "Item one"))
	l.Actions = []halyard.Action{{ID: "open", Kind: halyard.KindOpen, Label: "Open", To: "/t", Region: "insp", Scope: halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{ID: "i1"}}}}
	l.Regions = []halyard.Region{{ID: "insp", Type: "t.peek@1"}}
	s.pages["/l"] = l
	s.pages["/act"].Regions = l.Regions
	s.shell.Home = "/l"
	h := newMulti(t, s, regionRenderers())
	h.until("Item one")
	h.key("enter")
	h.until("Hello brave")
	rg := h.m.regionByID("insp")
	h.key("tab")
	if h.m.focus != "insp" {
		t.Fatalf("focus %q", h.m.focus)
	}
	h.key("j")
	if id := rg.pv.selectedID(); id != "body" {
		t.Fatalf("selected %q", id)
	}
	h.key("enter")
	h.until("ctrl+s save · esc close")
	h.key("x")
	h.ctrl('s')
	h.wait(func() bool { return h.m.form == nil && len(h.m.stack) == 1 })
	if p := rg.pv.sess.Path(); p != "/t" || strings.Join(rg.paths, ",") != "/t" {
		t.Fatalf("region shows %q, stack %v", p, rg.paths)
	}
	if h.m.focus != "insp" || rg.pv.selectedID() != "body" {
		t.Fatalf("focus %q on %q", h.m.focus, rg.pv.selectedID())
	}
	// Leaving the editor without saving also gives the focus back.
	h.key("enter")
	h.until("ctrl+s save · esc close")
	h.key("esc")
	if h.m.form != nil || len(h.m.stack) != 1 || h.m.focus != "insp" {
		t.Fatalf("form %v, stack %d, focus %q", h.m.form != nil, len(h.m.stack), h.m.focus)
	}
}

func TestEditKeyRunsTheEditAction(t *testing.T) {
	plain := bodyServer(nil)
	plain.pages["/t"].Actions[0].Touches = nil
	h := newMulti(t, plain, nil)
	h.until("Hello brave")
	if f := h.footer(); strings.Contains(f, "e edit") {
		t.Fatalf("footer offers e on a block it does not edit: %q", f)
	}
	h.key("e")
	h.until("No fields to edit on Description.")

	h = newMulti(t, bodyServer(func(int) *halyard.Outcome { return stored() }), nil)
	h.until("Hello brave")
	if f := h.footer(); !strings.Contains(f, "e edit") {
		t.Fatalf("footer does not offer e: %q", f)
	}
	h.key("e")
	h.until("ctrl+s save · esc close")
	if h.m.form == nil || h.m.form.editorField() == nil {
		t.Fatal("e did not open the editor")
	}
}

func TestEditActionsSkipsOtherActions(t *testing.T) {
	t1, _ := bodyPages()
	t1.Actions = append(t1.Actions,
		halyard.Action{ID: "del", Label: "Delete", Kind: halyard.KindSubmit, Weight: "danger", Touches: []string{"text"}, Scope: halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{ID: "body"}}},
		halyard.Action{ID: "ask", Label: "Clear", Kind: halyard.KindSubmit, Confirm: "Sure?", Touches: []string{"text"}, Scope: halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{ID: "body"}}},
		halyard.Action{ID: "ping", Label: "Ping", Kind: halyard.KindSubmit, Scope: halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{ID: "body"}}},
		halyard.Action{ID: "go", Label: "Go", Kind: halyard.KindOpen, To: "/x", Touches: []string{"text"}, Scope: halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{ID: "body"}}},
	)
	t1.Classes["body"] = halyard.Class{Actions: []string{"edit", "quote", "del", "ask", "ping", "go"}}
	s := &server{pages: map[string]*halyard.Page{"/t": t1}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/t"}
	h := newMulti(t, s, nil)
	h.until("Hello brave")
	h.key("j")
	pv := h.m.top()
	r, _ := pv.selected()
	var ids []string
	for _, a := range pv.editActions(r) {
		ids = append(ids, a.ID)
	}
	if strings.Join(ids, ",") != "edit" {
		t.Fatalf("edit actions %v", ids)
	}
}

// openDirect opens the body editor from the task page with enter while
// the user's editor is set: it opens the text there at once.
func openDirect(t *testing.T, s *server, edit func(args []string, path string) error) *harness {
	t.Helper()
	fakeEditor(t, edit)
	h := newMulti(t, s, nil)
	h.until("Hello brave")
	h.key("enter")
	return h
}

func TestEditorOpensTheUsersEditorAtOnce(t *testing.T) {
	var path string
	s := bodyServer(func(int) *halyard.Outcome { return stored() })
	h := openDirect(t, s, func(_ []string, p string) error {
		path = p
		if b, _ := os.ReadFile(p); string(b) != "old" {
			return fmt.Errorf("file holds %q", b)
		}
		return os.WriteFile(p, []byte("new text\n"), 0o600)
	})
	h.wait(func() bool { return s.count() == 2 && h.m.form == nil && len(h.m.stack) == 1 })
	if v := s.lastSubmit().Values["content"]; v != "new text" {
		t.Fatalf("sent %q", v)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("temp dir left: %v", err)
	}
}

func TestEditorUnchangedInTheUsersEditorCloses(t *testing.T) {
	s := bodyServer(func(int) *halyard.Outcome { return stored() })
	h := openDirect(t, s, func([]string, string) error {
		time.Sleep(1100 * time.Millisecond) // not an editor that returns at once
		return nil
	})
	h.wait(func() bool { return len(h.m.stack) == 2 })
	h.wait(func() bool { return h.m.form == nil && len(h.m.stack) == 1 })
	if s.count() != 1 {
		t.Fatalf("%d submits", s.count())
	}
}

func TestEditorFallsBackWhenTheUsersEditorFails(t *testing.T) {
	s := bodyServer(func(int) *halyard.Outcome { return stored() })
	h := openDirect(t, s, func([]string, string) error { return fmt.Errorf("exit status 1") })
	h.until("the text is unchanged")
	h.until("ctrl+s save · esc close")
	if f := h.m.form; f == nil || f.direct || f.fields[0].area.Value() != "old" || s.count() != 1 {
		t.Fatalf("the full-screen editor did not take over")
	}
	h.key("x")
	h.ctrl('s')
	h.wait(func() bool { return h.m.form == nil && s.count() == 2 })
}

func TestEnterOnLongTextOpensTheUsersEditor(t *testing.T) {
	_, act := bodyPages()
	s := &server{pages: map[string]*halyard.Page{"/act": act}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/act"}
	fakeEditor(t, func(_ []string, p string) error { return os.WriteFile(p, []byte("typed"), 0o600) })
	h := newMulti(t, s, nil)
	h.until("old")
	for {
		if r, ok := h.m.top().selected(); ok && r.block != nil && r.block.ID == "content" {
			break
		}
		h.key("j")
	}
	h.key("enter")
	h.wait(func() bool { return s.count() == 1 })
	if v := s.lastSubmit().Values["content"]; v != "typed" {
		t.Fatalf("sent %q", v)
	}
}
