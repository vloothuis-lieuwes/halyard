package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
)

// searchServer serves /p, a search page at /search with one result that
// opens /item, and /item.
func searchServer() *server {
	res := entry("r1", "Alpha item\x1b[31m\u2028\u202e\u0085")
	res.Props = halyard.Props{"text": "In project X"}
	res.Class = "hit"
	search := testPage("/search", "Search", res)
	search.Classes = map[string]halyard.Class{"hit": {Actions: []string{"go"}}}
	search.Actions = []halyard.Action{{ID: "go", Label: "Open", Kind: halyard.KindOpen, To: "/item",
		Scope: halyard.Scope{Level: halyard.LevelBlock}}}
	s := &server{pages: map[string]*halyard.Page{
		"/p":      keyPage(),
		"/search": search,
		"/item":   testPage("/item", "Item page", entry("i", "Item body")),
	}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p", Search: "/search"}
	return s
}

func (s *server) searches() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, q := range s.queries {
		if strings.HasPrefix(q, "/search") {
			out = append(out, q)
		}
	}
	return out
}

func TestFindSearchesAfterPauseAndOpens(t *testing.T) {
	s := searchServer()
	h := newMulti(t, s, nil)
	h.until("Alpha")
	if f := h.footer(); !strings.Contains(f, ": search") {
		t.Errorf("footer %q lacks the find key", f)
	}
	h.key(":")
	h.until("Type to search items.")
	h.typeText("al")
	h.typeText("p")
	screen := h.until("Alpha item")
	if !strings.Contains(plain(screen), "In project X") || !strings.Contains(plain(screen), `Search for "alp"`) {
		t.Fatalf("results:\n%s", screen)
	}
	for _, bad := range []string{"\x1b[31m", "\u2028", "\u202e", "\u0085"} {
		if strings.Contains(screen, bad) {
			t.Errorf("a result label kept %q", bad)
		}
	}
	if got := s.searches(); len(got) != 1 || got[0] != "/search?q=alp" {
		t.Errorf("searches %q, want one for the last text", got)
	}
	h.key("enter")
	h.until("Item body")
	if len(h.m.stack) != 2 || h.m.find != nil || h.m.menu != nil {
		t.Errorf("a result opens as a drill: stack %d, find %v", len(h.m.stack), h.m.find)
	}
}

func TestFindSearchPageRowAndFailure(t *testing.T) {
	s := searchServer()
	delete(s.pages, "/search")
	h := newMulti(t, s, nil)
	h.until("Alpha")
	h.press('k', tea.ModCtrl)
	h.until("Type to search items.")
	h.typeText("zz")
	h.until("Search failed.")
	if !strings.Contains(plain(h.m.render()), `Search for "zz"`) {
		t.Fatal("the search page row went with the failure")
	}
	h.key("enter")
	h.wait(func() bool { return len(h.m.stack) == 2 })
	if p := h.m.top().sess.Path(); p != "/search?q=zz" {
		t.Errorf("opened %q", p)
	}
}

func TestFindDropsStaleAnswer(t *testing.T) {
	s := searchServer()
	h := newMulti(t, s, nil)
	h.until("Alpha")
	h.key(":")
	f := h.m.find
	h.m.findQuery(f, "a")
	h.m.findQuery(f, "ab")
	h.m.findDone(findMsg{seq: f.seq - 1, results: []action.SearchResult{{Path: "/item", Label: "Old"}}})
	if strings.Contains(plain(h.m.render()), "Old") {
		t.Fatal("an answer for older text was shown")
	}
	if cmd := h.m.findTick(findTickMsg{seq: f.seq - 1, path: "/search?q=a"}); cmd != nil {
		t.Fatal("a pause for older text still searched")
	}
	h.key("esc")
	if h.m.find != nil || h.m.menu != nil {
		t.Fatal("esc left the find box")
	}
	if cmd := h.m.findTick(findTickMsg{seq: f.seq, path: "/search?q=ab"}); cmd != nil {
		t.Fatal("a closed box still searched")
	}
}

func TestFindWithoutSearch(t *testing.T) {
	s := searchServer()
	s.shell.Search = ""
	h := newMulti(t, s, nil)
	h.until("Alpha")
	if f := h.footer(); strings.Contains(f, ": search") {
		t.Errorf("footer %q shows find without a search page", f)
	}
	h.key(":")
	if h.m.menu != nil {
		t.Fatal("find opened without a search page")
	}
	h.until("This app has no search.")
}

func TestFindKeysReserved(t *testing.T) {
	p := keyPage()
	p.Actions = append(p.Actions,
		halyard.Action{ID: "colon", Label: "Colon", Kind: halyard.KindSubmit, Key: ":", Scope: halyard.Scope{Level: halyard.LevelPage}},
		halyard.Action{ID: "modk", Label: "Mod k", Kind: halyard.KindSubmit, Key: "Mod+k", Scope: halyard.Scope{Level: halyard.LevelPage}})
	s := searchServer()
	s.pages["/p"] = p
	h := newMulti(t, s, nil)
	h.until("Alpha")
	for _, b := range h.m.bindings(h.m.top()) {
		if b.key == ":" || b.key == "ctrl+k" {
			t.Fatalf("a server action took %s", b.key)
		}
	}
	h.press('k', tea.ModCtrl)
	if h.m.find == nil {
		t.Fatal("ctrl+k did not open find")
	}
}

func TestMenuSlashFilters(t *testing.T) {
	s := searchServer()
	s.pages["/p"].Actions = append(s.pages["/p"].Actions, halyard.Action{ID: "mk", Label: "Initiative",
		Kind: halyard.KindSubmit, Props: halyard.Props{"menu": "Create"}, Scope: halyard.Scope{Level: halyard.LevelPage}})
	h := newMulti(t, s, nil)
	h.until("Alpha")
	h.key("p")
	h.until("/ filter")
	h.key("j")
	if h.m.menu.cur != 1 {
		t.Fatalf("j before / moves; cur %d", h.m.menu.cur)
	}
	h.key("/")
	h.typeText("new")
	screen := plain(h.m.render())
	if !strings.Contains(screen, "New task") || strings.Contains(screen, "Other page thing") {
		t.Fatalf("filtered menu:\n%s", screen)
	}
	if strings.Contains(screen, "Initiative") {
		t.Fatalf("a nested item shows for another query:\n%s", screen)
	}
	for range "new" {
		h.key("backspace")
	}
	if screen := plain(h.m.render()); !strings.Contains(screen, "Create ▸") || strings.Contains(screen, "Create › Initiative") {
		t.Fatalf("unfiltered menu:\n%s", screen)
	}
	h.typeText("initi")
	if screen := plain(h.m.render()); !strings.Contains(screen, "Create › Initiative") {
		t.Fatalf("filter does not find a grouped action:\n%s", screen)
	}
	h.key("enter")
	h.wait(func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.submits) == 1 && s.submits[0].Action == "mk"
	})
}

func TestMenuDangerWaits(t *testing.T) {
	ran := ""
	item := func(label string, danger bool) menuItem {
		return menuItem{label: label, decline: danger, run: func(*model) tea.Cmd { ran = label; return nil }}
	}
	mn := picker("T", []menuItem{item("Delete", true), item("Keep", false)})
	if mn.cur != 1 {
		t.Fatalf("cursor starts on a danger item: %d", mn.cur)
	}
	m := &model{}
	mn.update(m, tea.KeyPressMsg{Code: '/', Text: "/"})
	for _, r := range "del" {
		mn.update(m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if done, _ := mn.update(m, tea.KeyPressMsg{Code: tea.KeyEnter}); done || ran != "" {
		t.Fatal("enter ran a danger item that just came under the cursor")
	}
	if done, _ := mn.update(m, tea.KeyPressMsg{Code: tea.KeyEnter}); !done || ran != "Delete" {
		t.Fatal("a second enter did not run it")
	}
	mn = picker("T", []menuItem{item("Delete", true)})
	mn.update(m, tea.KeyPressMsg{Code: '/', Text: "/"})
	mn.update(m, tea.KeyPressMsg{Code: 'd', Text: "d"})
	mn.moved = time.Now().Add(-dangerDelay)
	ran = ""
	if done, _ := mn.update(m, tea.KeyPressMsg{Code: tea.KeyEnter}); !done || ran != "Delete" {
		t.Fatal("enter after the delay did not run it")
	}
}

func TestFindBoundsResults(t *testing.T) {
	s := searchServer()
	search := s.pages["/search"]
	hit := search.Blocks[0]
	search.Blocks = nil
	for i := range 30 {
		b := hit
		b.ID = fmt.Sprintf("r%d", i)
		b.Label = strings.Repeat("\x01", 500) + "Tail"
		b.Props = halyard.Props{"text": strings.Repeat("\u202e", 500)}
		search.Blocks = append(search.Blocks, b)
	}
	h := newMulti(t, s, nil)
	h.until("Alpha")
	h.key(":")
	h.typeText("x")
	h.wait(func() bool { return h.m.menu != nil && len(h.m.menu.items) > 1 })
	items := h.m.menu.items
	if len(items) != action.MaxSearchResults+1 {
		t.Fatalf("%d rows, want %d results and the search page row", len(items), action.MaxSearchResults)
	}
	for _, it := range items[:len(items)-1] {
		if len(it.label) > 128+len("…") || len(it.detail) > 128+len("…") {
			t.Fatalf("row of %d and %d bytes", len(it.label), len(it.detail))
		}
	}
}
