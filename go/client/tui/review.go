package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

// Review capture (spec/review-capture.md): with HALYARD_REVIEW_DIR set,
// reviewKey saves the screen and the selected item, with a note, to a new
// folder there. Without it the app does nothing different.

// reviewEnv names the folder review captures go to.
const reviewEnv = "HALYARD_REVIEW_DIR"

// reviewKey captures the selection of the focused pane.
const reviewKey = "ctrl+o"

// reviewMarker is a zero-width escape the app puts before the selection's
// first line while it draws the screen for a capture, to find where the
// selection is. It is removed from what is saved.
const reviewMarker = "\x1b_halyard-review\x1b\\"

// LensLines is an optional interface of a [LensView]: the lines its
// selected item takes in the output of its last View call, counted from 0.
// A review capture uses it to record where the item is on the screen; ok
// false when the selection is not drawn.
type LensLines interface {
	SelectedLines() (first, count int, ok bool)
}

// reviewNote is a capture waiting for its note.
type reviewNote struct {
	in     textinput.Model
	rec    reviewRecord
	screen string
	plain  string
}

type reviewSavedMsg struct {
	dir string
	err error
}

type reviewRecord struct {
	Format    string       `json:"format"`
	Time      string       `json:"time"`
	Note      string       `json:"note"`
	Client    reviewClient `json:"client"`
	Page      *reviewPage  `json:"page,omitempty"`
	Target    reviewTarget `json:"target"`
	Ancestors []reviewRef  `json:"ancestors"`
	Rect      *reviewRect  `json:"rect,omitempty"`
	at        time.Time
}

type reviewClient struct {
	Name       string       `json:"name"`
	Version    string       `json:"version,omitempty"`
	Platform   string       `json:"platform"`
	Window     reviewWindow `json:"window"`
	Appearance string       `json:"appearance,omitempty"`
	Lang       string       `json:"lang,omitempty"`
}

type reviewWindow struct {
	Width  int `json:"width"`
	Height int `json:"height"`
	Scale  int `json:"scale"`
}

type reviewPage struct {
	Path     string `json:"path"`
	Title    string `json:"title"`
	Position string `json:"position"`
	Halyard  string `json:"halyard"`
	Lens     string `json:"lens,omitempty"`
}

type reviewTarget struct {
	Kind    string            `json:"kind"`
	ID      string            `json:"id,omitempty"`
	Label   string            `json:"label,omitempty"`
	Block   *halyard.Block    `json:"block,omitempty"`
	Markup  *halyard.Markup   `json:"markup,omitempty"`
	Actions []*halyard.Action `json:"actions,omitempty"`
}

type reviewRef struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Type  string `json:"type"`
	Label string `json:"label,omitempty"`
}

type reviewRect struct {
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Unit   string `json:"unit"`
}

// reviewMark is where the marker goes during a capture's render, and what
// the drawing code reports back about the marked item.
type reviewMark struct {
	pv     *pageView // the page whose selection is marked; nil: the nav
	width  int
	height int
	placed bool
}

// startReview captures the screen and the focused selection and asks for
// a note.
func (m *model) startReview() tea.Cmd {
	rec := m.reviewRecord(time.Now())
	m.mark = &reviewMark{pv: m.focusedPV()}
	screen := m.render()
	mk := m.mark
	m.mark = nil
	if mk.placed {
		for y, line := range strings.Split(screen, "\n") {
			if i := strings.Index(line, reviewMarker); i >= 0 {
				rec.Rect = &reviewRect{X: ansi.StringWidth(line[:i]), Y: y, Width: mk.width, Height: mk.height, Unit: "cell"}
				break
			}
		}
	}
	screen = strings.ReplaceAll(screen, reviewMarker, "")
	in := textinput.New()
	in.Prompt = T("Review note: ")
	in.CharLimit = 2000
	n := &reviewNote{in: in, rec: rec, screen: screen, plain: ansi.Strip(screen)}
	m.note = n
	return n.in.Focus()
}

// reviewUpdate handles a key while the note is open: enter saves, esc drops.
func (m *model) reviewUpdate(k tea.KeyPressMsg) tea.Cmd {
	n := m.note
	switch k.String() {
	case "esc":
		m.note = nil
		m.setInfo(T("Review capture dropped."))
		return nil
	case "enter":
		m.note = nil
		n.rec.Note = n.in.Value()
		dir := m.reviewDir
		return func() tea.Msg {
			out, err := saveReview(dir, n.rec, n.screen, n.plain)
			return reviewSavedMsg{out, err}
		}
	}
	var cmd tea.Cmd
	n.in, cmd = n.in.Update(k)
	return cmd
}

func (m *model) reviewSaved(msg reviewSavedMsg) {
	if msg.err != nil {
		m.setError(T("Could not save the review capture."))
		return
	}
	m.setInfo(T("Review saved: ") + Line(msg.dir))
}

// reviewRecord describes the focused selection, without the note.
func (m *model) reviewRecord(at time.Time) reviewRecord {
	rec := reviewRecord{
		Format: "halyard.review@1",
		Time:   at.UTC().Format("2006-01-02T15:04:05.000Z"),
		Client: reviewClient{
			Name:     "halyard-tui",
			Version:  buildVersion(),
			Platform: platform(),
			Window:   reviewWindow{Width: m.width, Height: m.height, Scale: 1},
			Lang:     m.lang,
		},
		Ancestors: []reviewRef{},
		at:        at,
	}
	if m.shell != nil && m.shell.Lang != "" {
		rec.Client.Lang = m.shell.Lang
	}
	if m.dark != nil {
		rec.Client.Appearance = map[bool]string{true: "dark", false: "light"}[*m.dark]
	}
	if m.focus == focusNav && m.shell != nil && m.navSel < len(m.shell.Nav) {
		n := m.shell.Nav[m.navSel]
		rec.Target = reviewTarget{Kind: "nav", ID: n.Path, Label: n.Label}
		return rec
	}
	pv := m.focusedPV()
	rec.Target = reviewTarget{Kind: "page"}
	if pv == nil || pv.snap.Page == nil || pv.raw == nil {
		return rec
	}
	p := pv.snap.Page
	rec.Page = &reviewPage{Path: p.Path, Title: p.Title, Position: p.Position, Halyard: p.Halyard, Lens: p.Lens}
	r, ok := pv.selected()
	switch {
	case ok && r.block != nil:
		for i := range p.Blocks {
			if p.Blocks[i].ID == r.block.ID {
				b := p.Blocks[i]
				rec.Target = reviewTarget{Kind: "block", ID: b.ID, Block: &b, Actions: pv.raw.BlockActions(b.ID)}
			}
		}
	case ok && r.markup != nil:
		for i := range p.Markup {
			if p.Markup[i].ID == r.markup.ID {
				mk := p.Markup[i]
				rec.Target = reviewTarget{Kind: "markup", ID: mk.ID, Markup: &mk, Actions: pv.raw.MarkupActions(mk.ID)}
			}
		}
	case ok && r.action != nil:
		// A form action row, drawn after its form's last block.
		a := *rawAction(pv, r.action)
		rec.Target = reviewTarget{Kind: "action", ID: a.ID, Label: a.Label, Actions: []*halyard.Action{&a}}
		rec.Ancestors = ancestors(pv.raw.Root(), r.form)
		if mk := pv.markupByID[r.form]; mk != nil {
			rec.Ancestors = append(rec.Ancestors, reviewRef{Kind: "markup", ID: mk.ID, Type: mk.Kind, Label: rawLabel(p, mk.ID)})
		}
		return rec
	default:
		rec.Target.Actions = pv.raw.PageActions()
	}
	if rec.Target.ID != "" {
		rec.Ancestors = ancestors(pv.raw.Root(), rec.Target.ID)
	}
	return rec
}

// rawLabel is the label of markup id as the server sent it.
func rawLabel(p *halyard.Page, id string) string {
	for _, mk := range p.Markup {
		if mk.ID == id {
			return mk.Label
		}
	}
	return ""
}

// ancestors lists the markup that holds id in the tree under n, outermost
// first.
func ancestors(n *page.Node, id string) []reviewRef {
	var walk func(n *page.Node, path []reviewRef) []reviewRef
	walk = func(n *page.Node, path []reviewRef) []reviewRef {
		if n.Block != nil && n.Block.ID == id || n.Markup != nil && n.Markup.ID == id {
			return path
		}
		if n.Markup != nil {
			path = append(path, reviewRef{Kind: "markup", ID: n.Markup.ID, Type: n.Markup.Kind, Label: n.Markup.Label})
		}
		for _, c := range n.Children {
			if found := walk(c, path[:len(path):len(path)]); found != nil {
				return found
			}
		}
		return nil
	}
	if out := walk(n, []reviewRef{}); out != nil {
		return out
	}
	return []reviewRef{}
}

// markLine puts the marker before line i of lines, the first of n lines of
// the marked item drawn width cells wide.
func (m *model) markLine(lines []string, i, n, width int) {
	if i < 0 || i >= len(lines) || n <= 0 {
		return
	}
	lines[i] = reviewMarker + lines[i]
	m.mark.placed, m.mark.width, m.mark.height = true, width, min(n, len(lines)-i)
}

// saveReview writes a capture to a new folder in dir and returns its path.
func saveReview(dir string, rec reviewRecord, screen, plain string) (string, error) {
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return "", err
	}
	return writeReview(dir, rec.at, map[string][]byte{
		"capture.json": append(data, '\n'),
		"screen.ansi":  []byte(screen + "\n"),
		"screen.txt":   []byte(plain + "\n"),
	})
}

// writeReview makes a new folder in dir named by the UTC time at, with a
// counter when the name is taken, and writes files to it, readable by the
// user only. dir gets a .gitignore that ignores everything.
func writeReview(dir string, at time.Time, files map[string][]byte) (string, error) {
	if dir == "" {
		return "", errors.New("tui: no review folder")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	ignore := filepath.Join(dir, ".gitignore")
	if _, err := os.Lstat(ignore); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(ignore, []byte("*\n"), 0o600); err != nil {
			return "", err
		}
	}
	name := at.UTC().Format("20060102T150405.000Z")
	var out string
	for n := 1; ; n++ {
		out = filepath.Join(dir, name)
		if n > 1 {
			out = filepath.Join(dir, fmt.Sprintf("%s-%d", name, n))
		}
		err := os.Mkdir(out, 0o700)
		if err == nil {
			break
		}
		if !errors.Is(err, os.ErrExist) || n >= 1000 {
			return "", err
		}
	}
	for f, data := range files {
		if err := os.WriteFile(filepath.Join(out, f), data, 0o600); err != nil {
			return "", err
		}
	}
	return out, nil
}

// buildVersion is the main module's version and VCS revision, or "".
func buildVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	v := info.Main.Version
	var rev string
	var dirty bool
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value[:min(12, len(s.Value))]
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev != "" {
		if dirty {
			rev += "+dirty"
		}
		v = strings.TrimSpace(v + " (" + rev + ")")
	}
	return v
}

func platform() string {
	p := runtime.GOOS + " " + runtime.GOARCH
	if t := os.Getenv("TERM"); t != "" {
		p += ", " + t
	}
	return p
}
