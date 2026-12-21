package tui

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

var kindManifest = func() *manifest.Manifest {
	m, err := manifest.Parse([]byte(`{"halyardManifest":1,"vocabulary":"kd",
		"actions":{"beep@1":{"doc":"Beeps. Nothing leaves the client.","props":{"tone":{"type":"string","role":"core","doc":"t"}}}}}`))
	if err != nil {
		panic(err)
	}
	return m
}()

type kindLog struct {
	mu   sync.Mutex
	runs []string
}

func (l *kindLog) got() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.runs, " ")
}

func kindRenderers(l *kindLog) *Renderers {
	r := NewRenderers()
	r.Vocabulary(kindManifest)
	decode := func(p map[string]any) (string, []manifest.Problem, bool) {
		s, ok := p["tone"].(string)
		return s, nil, ok
	}
	Action(r, "kd.beep@1", decode, func(tone string) bool { return tone != "" }, func(it ActionItem[string]) tea.Cmd {
		l.mu.Lock()
		l.runs = append(l.runs, it.Props+"/"+it.Subject)
		l.mu.Unlock()
		if it.Props == "file" {
			return it.Save("/files/a", "a.txt")
		}
		it.Notice("beeped\x1b]52;c;evil\a " + it.Props)
		return nil
	})
	return r
}

func beepAction(id, label, tone string) halyard.Action {
	return halyard.Action{ID: id, Kind: "kd.beep@1", Label: label, Key: "b", Props: halyard.Props{"tone": tone},
		Scope: halyard.Scope{Level: halyard.LevelBlock}}
}

func setSettle(t *testing.T, d time.Duration) {
	t.Helper()
	old := settleDelay
	settleDelay = d
	t.Cleanup(func() { settleDelay = old })
}

func TestActionKind(t *testing.T) {
	setSettle(t, 0)
	l := &kindLog{}
	r := kindRenderers(l)
	if !r.Caps().Has("kd.beep@1") {
		t.Fatal("not in the caps")
	}
	p := testPage("/p", "P", entry("a", "Alpha"))
	p.Actions = []halyard.Action{beepAction("low", "Beep low", "low"), beepAction("none", "Beep none", "")}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, r)
	h.until("Alpha")
	// Neither its key nor enter runs it: the user picks it from the menu.
	h.key("b")
	h.key("enter")
	if got := l.got(); got != "" {
		t.Fatalf("ran %q without a choice", got)
	}
	screen := plain(h.until("Beep low"))
	if strings.Contains(screen, "Beep none") {
		t.Fatalf("an action with nothing to do is offered:\n%s", screen)
	}
	h.key("enter")
	if got := l.got(); got != "low/a" {
		t.Fatalf("ran %q", got)
	}
	if h.m.status != "beeped�]52;c;evil� low" {
		t.Fatalf("status %q", h.m.status)
	}
	r.Remove("kd.beep@1")
	if r.Caps().Has("kd.beep@1") {
		t.Fatal("removed kind is still in the caps")
	}
}

// A kind may fetch one file through the client's download (spec 6.1.3):
// the terminal asks where to save it, as for any download.
func TestActionKindSaves(t *testing.T) {
	setSettle(t, 0)
	l := &kindLog{}
	p := testPage("/p", "P", entry("a", "Alpha"))
	p.Actions = []halyard.Action{beepAction("file", "Get file", "file")}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, kindRenderers(l))
	h.until("Alpha")
	h.key("enter")
	h.until("Get file")
	h.key("enter")
	h.until("Save as")
	if got := l.got(); got != "file/a" {
		t.Fatalf("ran %q", got)
	}
}

func TestActionKindWaits(t *testing.T) {
	setSettle(t, time.Hour)
	l := &kindLog{}
	p := testPage("/p", "P", entry("a", "Alpha"))
	p.Actions = []halyard.Action{beepAction("low", "Beep low", "low")}
	s := &server{pages: map[string]*halyard.Page{"/p": p}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
	h := newMulti(t, s, kindRenderers(l))
	h.until("Alpha")
	h.key("enter")
	h.until("Beep low")
	h.key("enter")
	if got := l.got(); got != "" {
		t.Fatalf("ran %q at once", got)
	}
	if !strings.Contains(h.m.status, "just appeared") {
		t.Fatalf("status %q", h.m.status)
	}
	// Only a change of the kind or the props starts the wait again.
	pv := h.m.top()
	at := pv.kindsSeen["low"].at
	page := *pv.snap.Page
	page.Actions = slices.Clone(page.Actions)
	pv.snap.Page = &page
	pv.noteKinds(at.Add(time.Minute))
	if !pv.kindsSeen["low"].at.Equal(at) {
		t.Fatal("the same action waits again")
	}
	page.Actions[0].Props = halyard.Props{"tone": "high"}
	pv.noteKinds(at.Add(time.Minute))
	if pv.kindsSeen["low"].at.Equal(at) {
		t.Fatal("a changed action does not wait again")
	}
}
