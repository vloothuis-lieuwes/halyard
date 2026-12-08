package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/vloothuis-lieuwes/halyard/go/client/shell"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
)

// The find box: ":" or ctrl+k opens a type-ahead box that searches items
// on the shell's search page as the user types (spec 10.5). The server
// decides what matches; the box shows its results in its order.

// findKeys open the find box.
var findKeys = []string{":", "ctrl+k"}

// findPause is how long the user must pause typing before the box
// searches (spec 10.5).
var findPause = 200 * time.Millisecond

// finder is the state of the open find box.
type finder struct {
	menu *menu
	// seq counts queries; an answer for an older one is dropped.
	seq    int
	cancel context.CancelFunc
}

type findTickMsg struct {
	seq  int
	path string
}

type findMsg struct {
	seq     int
	results []action.SearchResult
	err     error
}

// openFind opens the find box, when the shell has a search page.
func (m *model) openFind() tea.Cmd {
	if _, ok := shell.SearchPath(m.shell, "x"); !ok {
		m.setInfo(T("This app has no search."))
		return nil
	}
	f := &finder{}
	f.menu = &menu{title: T("Search"), typeahead: true, remote: true,
		status:  T("Type to search items."),
		onQuery: func(m *model, q string) tea.Cmd { return m.findQuery(f, q) },
		cancel:  func(m *model) tea.Cmd { m.stopFind(); return nil },
	}
	m.find, m.menu = f, f.menu
	return nil
}

// stopFind cancels a search that has not answered and forgets the box.
func (m *model) stopFind() {
	if m.find == nil {
		return
	}
	if m.find.cancel != nil {
		m.find.cancel()
	}
	m.find = nil
}

// findQuery starts a search for q after a pause. The rows show the search
// page itself until the results arrive.
func (m *model) findQuery(f *finder, q string) tea.Cmd {
	f.seq++
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	path, ok := shell.SearchPath(m.shell, q)
	if !ok {
		f.menu.items, f.menu.status = nil, T("Type to search items.")
		if strings.TrimSpace(q) != "" {
			f.menu.status = T("This search cannot be opened.")
		}
		f.menu.settle()
		return nil
	}
	f.menu.items = []menuItem{m.searchPageItem(q, path)}
	f.menu.status = T("Searching…")
	f.menu.settle()
	seq := f.seq
	return tea.Tick(findPause, func(time.Time) tea.Msg { return findTickMsg{seq: seq, path: path} })
}

// searchPageItem opens the search page with the query, for when the
// results the box shows are not enough.
func (m *model) searchPageItem(q, path string) menuItem {
	return menuItem{
		label: fmt.Sprintf(T("Search for \"%s\""), clip(Line(strings.TrimSpace(q)), 64)),
		run:   func(m *model) tea.Cmd { m.stopFind(); m.push(path, ""); return nil },
	}
}

// findTick fetches the search page when the query is still the latest.
func (m *model) findTick(msg findTickMsg) tea.Cmd {
	f := m.find
	if f == nil || m.menu != f.menu || msg.seq != f.seq {
		return nil
	}
	ctx, cancel := context.WithCancel(m.ctx)
	f.cancel = cancel
	return func() tea.Msg {
		defer cancel()
		p, err := m.c.Page(ctx, msg.path)
		if err != nil {
			return findMsg{seq: msg.seq, err: err}
		}
		r, err := action.NewResolver(p)
		if err != nil {
			return findMsg{seq: msg.seq, err: err}
		}
		return findMsg{seq: msg.seq, results: r.SearchResults()}
	}
}

// findDone shows the results of the latest search. They come before the
// row that opens the search page, and the cursor goes to the first.
func (m *model) findDone(msg findMsg) {
	f := m.find
	if f == nil || m.menu != f.menu || msg.seq != f.seq {
		return
	}
	f.cancel = nil
	page := f.menu.items[len(f.menu.items)-1]
	var items []menuItem
	for _, r := range msg.results {
		path := r.Path
		items = append(items, menuItem{
			label:  clip(Line(r.Label), 128),
			detail: clip(Line(r.Detail), 128),
			run:    func(m *model) tea.Cmd { m.stopFind(); m.push(path, ""); return nil },
		})
	}
	f.menu.items = append(items, page)
	switch {
	case msg.err != nil:
		f.menu.status = T("Search failed.")
	case len(items) == 0:
		f.menu.status = T("Nothing found.")
	default:
		f.menu.status = ""
	}
	f.menu.cur = 0
}
