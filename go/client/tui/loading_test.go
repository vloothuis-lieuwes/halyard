package tui

import (
	"strings"
	"testing"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// loadingServer serves /a, whose page action J opens /b.
func loadingServer() *server {
	a := testPage("/a", "Page A", entry("one", "Alpha entry"))
	a.Actions = []halyard.Action{{ID: "jump", Kind: halyard.KindOpen, Label: "Jump", To: "/b", Key: "J", Scope: halyard.Scope{Level: halyard.LevelPage}}}
	b := testPage("/b", "Page B", entry("two", "Beta entry"))
	s := &server{pages: map[string]*halyard.Page{"/a": a, "/b": b}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/a"}
	return s
}

func TestFastLoadKeepsPageAndShowsNothing(t *testing.T) {
	defer func(d time.Duration) { loadDelay = d }(loadDelay)
	loadDelay = time.Hour
	h := newMulti(t, loadingServer(), nil)
	h.until("Alpha entry")
	h.key("J")
	deadline := time.After(60 * time.Second)
	for {
		screen := h.m.render()
		if strings.Contains(screen, "Loading…") {
			t.Fatalf("a fast load shows that it loads:\n%s", screen)
		}
		if strings.Contains(screen, "Beta entry") {
			break
		}
		if !strings.Contains(screen, "Alpha entry") || !strings.Contains(screen, "Page A") {
			t.Fatalf("the page on view went away before the next one arrived:\n%s", screen)
		}
		select {
		case msg := <-h.msgs:
			_, cmd := h.m.Update(msg)
			h.run(cmd)
		case <-deadline:
			t.Fatalf("page B never showed:\n%s", screen)
		}
	}
}

func TestSlowLoadShowsIndicatorAfterDelay(t *testing.T) {
	s := loadingServer()
	h := newMulti(t, s, nil)
	h.until("Alpha entry")
	s.mu.Lock() // stalls the server: page B is slow
	h.key("J")
	if f := h.footer(); strings.Contains(f, "Loading…") {
		t.Fatalf("the indicator shows before the delay: %q", f)
	}
	// A key for the page on view is ignored while the next one loads.
	h.key("J")
	screen := h.until("Loading…")
	if !strings.Contains(screen, "Alpha entry") || !strings.Contains(screen, "Page A") {
		t.Errorf("a slow load does not keep the page on view:\n%s", screen)
	}
	if f := h.footer(); !strings.Contains(f, "Loading…") {
		t.Errorf("the indicator is not in the status line: %q", f)
	}
	s.mu.Unlock()
	h.until("Beta entry")
	if f := h.footer(); strings.Contains(f, "Loading…") {
		t.Errorf("the indicator stays after the page arrived: %q", f)
	}
	if n := len(h.m.stack); n != 2 {
		t.Errorf("stack has %d screens, want 2", n)
	}
}

func TestFirstLoadPlaceholderOnlyWhenSlow(t *testing.T) {
	s := loadingServer()
	s.mu.Lock()
	h := newMulti(t, s, nil)
	if screen := h.m.render(); strings.Contains(screen, "Loading…") {
		t.Fatalf("the placeholder shows before the delay:\n%s", screen)
	}
	h.until("Loading…")
	s.mu.Unlock()
	h.until("Alpha entry")
}
