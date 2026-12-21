package tui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
)

// The full-screen editor is the box of a form with one long text input. It
// takes the whole page pane. ctrl+s sends the form's enter action and the
// editor waits for the outcome: it closes on stored and stays, with the
// problem, on a refusal. esc asks before it drops changes. ctrl+e opens
// the text in the user's own editor ($VISUAL or $EDITOR); when one is set,
// the editor opens the text there at once (editDirect).

// maxEdited is the most bytes read back from an external editor.
const maxEdited = 1 << 20

// maxEditedLines is the most lines the text box holds; it drops more.
const maxEditedLines = 10000

// editorField returns the only input of f when f is a full-screen editor:
// a page form with one editable long text input.
func (f *form) editorField() *field {
	if f.page == nil || f.query && f.fid == f.page.queryForm || len(f.fields) != 1 {
		return nil
	}
	if fd := f.fields[0]; fd.in.Type == "longtext" && !fd.in.Readonly && !fd.structured {
		return fd
	}
	return nil
}

// editorKey handles a key in the full-screen editor. ok is false when the
// form's usual keys apply.
func (f *form) editorKey(m *model, k tea.KeyPressMsg) (done bool, cmd tea.Cmd, ok bool) {
	fd := f.editorField()
	if fd == nil || f.autosave() {
		return false, nil, false
	}
	if f.saving {
		// Input waits for the outcome, so nothing typed now is lost.
		return false, nil, true
	}
	if fd.sugQ != nil {
		return false, nil, false
	}
	switch k.String() {
	case "ctrl+s":
		return false, f.save(m), true
	case "esc":
		if !fd.dirty() {
			return true, f.leave(m), true
		}
		mn := &menu{title: T("Discard changes?"), items: []menuItem{
			{label: T("Keep editing"), run: func(*model) tea.Cmd { return nil }},
			{label: T("Discard"), decline: true, run: func(m *model) tea.Cmd {
				if m.form == f {
					m.form = nil
				}
				m.resetForm(f.page, f.fid)
				return f.leave(m)
			}},
		}}
		return false, func() tea.Msg { return openMenuMsg{mn} }, true
	}
	return false, nil, false
}

// save sends the editor's form with its enter action and waits for the
// outcome.
func (f *form) save(m *model) tea.Cmd {
	fd := f.editorField()
	if _, err := fd.value(true); err != "" {
		fd.err = err
		return nil
	}
	a := f.page.enterAction(f.fid)
	if a == nil {
		m.setError(T("This form has no action to save it."))
		return nil
	}
	fd.err, f.problem = "", ""
	cmd := m.formAction(f.page, a, f.fid)
	// A confirm question may be cancelled, so only a plain send locks
	// input until the outcome.
	f.saving = cmd != nil && a.Confirm == ""
	return cmd
}

// leave closes the editor without saving. An editor that opened by itself
// on a page that asked for input also leaves that page.
func (f *form) leave(m *model) tea.Cmd {
	if f.auto && f.page == m.top() && len(m.stack) > 1 {
		m.back()
	}
	return nil
}

// editorOutcome applies the outcome of the editor's save. It reports
// whether the submit was the editor's.
func (m *model) editorOutcome(msg submittedMsg) bool {
	f := m.form
	if f == nil || f.editorField() == nil || f.page != msg.pv || msg.form != f.fid || msg.bulk || msg.field != nil {
		return false
	}
	f.saving = false
	switch {
	case msg.err != nil:
		f.problem = errText(msg.err)
	case msg.out == nil:
	case msg.out.Outcome == halyard.Stored:
		m.form = nil
		return false
	default:
		if _, ok := action.NeedsInput(msg.out); ok {
			m.form = nil
			return false
		}
		f.problem = T("Refused.")
		if ps := cleanProblems(msg.out.Refused); len(ps) > 0 {
			f.problem = Line(clip(problemText(ps[0]), 512))
		}
	}
	m.setError(f.problem)
	return true
}

// autoEdit opens the editor on a page opened for needs_input (spec 7.2)
// when its only input is an editable long text, once per screen.
func (m *model) autoEdit(pv *pageView) tea.Cmd {
	if !pv.autoEdit || pv.page == nil || pv != m.top() || m.form != nil || m.menu != nil || m.focus != "" {
		return nil
	}
	pv.autoEdit = false
	var only string
	for id, fd := range pv.fields {
		if only != "" || pv.inputForm[id] == "" {
			return nil
		}
		only = id
		if fd.in.Type != "longtext" || fd.in.Readonly {
			return nil
		}
	}
	if only == "" {
		return nil
	}
	f := m.pageForm(pv, pv.inputForm[only], 0)
	if f.editorField() == nil {
		return nil
	}
	f.auto = true
	m.form = f
	return tea.Batch(f.focusCmd(), m.editDirect(f))
}

// editDirect opens the text of full-screen editor f in the user's editor
// ($VISUAL or $EDITOR) when one is set. The full-screen editor stays open
// behind it: it shows the text again when the editor fails or returns at
// once, and waits for the outcome of the save of a changed text.
func (m *model) editDirect(f *form) tea.Cmd {
	fd := f.editorField()
	if fd == nil || f.autosave() {
		return nil
	}
	if _, ok := editorCommand(os.Getenv); !ok {
		return nil
	}
	cmd := m.externalEdit(f, fd)
	f.direct = cmd != nil
	return cmd
}

// editorView draws the full-screen editor in width by height cells.
func (f *form) editorView(width, height int) string {
	fd := f.editorField()
	var sb strings.Builder
	title := Line(f.title)
	if l := Line(fd.in.Label); l != "" && !strings.EqualFold(l, title) {
		if title != "" {
			title += Styles.Dim.Render(" › ")
		}
		title += l
	}
	title = Styles.Title.Render(title)
	if fd.markdown() {
		title += Styles.Dim.Render(" · Markdown")
	}
	// A title may be a whole question: it wraps.
	title = lipgloss.Wrap(title, max(10, width), " ")
	sb.WriteString(title + "\n")
	var below []string
	if fd.sugQ != nil {
		if len(fd.sug) == 0 {
			below = append(below, "  "+Styles.Dim.Render(T("No matches.")))
		}
		for j, c := range fd.sug {
			line := "  " + c.Label
			if j == fd.sugCur {
				line = Styles.Marker.Render("› ") + Styles.Selected.Render(c.Label)
			}
			below = append(below, line)
		}
	}
	if fd.err != "" {
		below = append(below, Styles.Problem.Render(fd.err))
	}
	if f.problem != "" {
		below = append(below, Styles.Problem.Render("✗ "+f.problem))
	}
	fd.area.SetWidth(max(20, width-2))
	fd.area.SetHeight(max(3, height-1-lipgloss.Height(title)-len(below)))
	sb.WriteString(fd.area.View())
	for _, l := range below {
		sb.WriteString("\n" + l)
	}
	return sb.String()
}

// editedMsg is the end of an external edit.
type editedMsg struct {
	f      *form
	fd     *field
	dir    string
	before string
	start  time.Time
	err    error
}

// editorCommand returns the words of $VISUAL, else $EDITOR, or false when
// neither is set or the value does not parse.
func editorCommand(getenv func(string) string) ([]string, bool) {
	v := getenv("VISUAL")
	if strings.TrimSpace(v) == "" {
		v = getenv("EDITOR")
	}
	w, ok := splitWords(v)
	return w, ok && len(w) > 0
}

// splitWords splits s into words as a shell would, without running one:
// blanks separate words, single quotes keep everything up to the next
// single quote, double quotes keep everything but a backslash before " or
// \, and a backslash outside quotes keeps the next character. Nothing is
// expanded: $, ~, globs, ; and | are plain characters. An open quote or a
// trailing backslash is an error.
func splitWords(s string) ([]string, bool) {
	var words []string
	var cur strings.Builder
	in := false // inside a word
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n':
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		case c == '\'':
			in = true
			j := i + 1
			for j < len(rs) && rs[j] != '\'' {
				cur.WriteRune(rs[j])
				j++
			}
			if j == len(rs) {
				return nil, false
			}
			i = j
		case c == '"':
			in = true
			j := i + 1
			for ; j < len(rs) && rs[j] != '"'; j++ {
				if rs[j] == '\\' && j+1 < len(rs) && (rs[j+1] == '"' || rs[j+1] == '\\') {
					j++
				}
				cur.WriteRune(rs[j])
			}
			if j == len(rs) {
				return nil, false
			}
			i = j
		case c == '\\':
			if i+1 == len(rs) {
				return nil, false
			}
			in = true
			i++
			cur.WriteRune(rs[i])
		default:
			in = true
			cur.WriteRune(c)
		}
	}
	if in {
		words = append(words, cur.String())
	}
	return words, true
}

// externalEdit writes fd's text to a new private file and opens it in the
// user's editor. The terminal is given to the editor and taken back after.
func (m *model) externalEdit(f *form, fd *field) tea.Cmd {
	args, ok := editorCommand(os.Getenv)
	if !ok {
		m.setInfo(T("Set $EDITOR to edit in your own editor."))
		return nil
	}
	if f.saving {
		return nil
	}
	dir, path, err := writeTemp(fd.area.Value())
	if err != nil {
		m.setError(T("Could not make a file for the editor."))
		return nil
	}
	m.tempDirs = append(m.tempDirs, dir)
	before := fd.area.Value()
	start := time.Now()
	c := exec.Command(args[0], append(args[1:], path)...)
	m.leaveTerminal()
	return runEditor(c, func(err error) tea.Msg {
		return editedMsg{f: f, fd: fd, dir: dir, before: before, start: start, err: err}
	})
}

// runEditor gives the terminal to c until it ends, then sends fn's message.
// Tests replace it.
var runEditor = tea.ExecProcess

// writeTemp writes text to a new file only the user can read, in a new
// directory only the user can enter.
func writeTemp(text string) (dir, path string, err error) {
	dir, err = os.MkdirTemp("", "halyard-edit-")
	if err != nil {
		return "", "", err
	}
	path = filepath.Join(dir, "text.md")
	fh, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		_, err = io.WriteString(fh, text)
		if cerr := fh.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		os.RemoveAll(dir)
		return "", "", err
	}
	return dir, path, nil
}

// readEdited reads the edited text back: a regular file of at most
// maxEdited bytes. Line ends become \n, the one final line end an editor
// adds is dropped, and the text is cleaned as server text is.
func readEdited(path string) (string, error) {
	fh, err := os.OpenFile(path, os.O_RDONLY|noFollow, 0)
	if err != nil {
		return "", err
	}
	defer fh.Close()
	st, err := fh.Stat()
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() {
		return "", errors.New("not a regular file")
	}
	b, err := io.ReadAll(io.LimitReader(fh, maxEdited+1))
	if err != nil {
		return "", err
	}
	if len(b) > maxEdited {
		return "", errTooBig
	}
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	s = strings.TrimSuffix(s, "\n")
	if strings.Count(s, "\n") >= maxEditedLines {
		return "", errTooBig
	}
	return Clean(s), nil
}

var errTooBig = errors.New("too big")

// edited takes the text back from the external editor. In the full-screen
// editor a changed text is saved at once.
func (m *model) edited(msg editedMsg) tea.Cmd {
	keep := false
	defer func() {
		if keep {
			m.forgetTemp(msg.dir)
		} else {
			m.removeTemp(msg.dir)
		}
	}()
	// Whatever the editor did, the full-screen editor takes over from here.
	direct := msg.f.direct
	msg.f.direct = false
	if msg.err != nil {
		m.setError(T("The editor ended with an error; the text is unchanged."))
		return nil
	}
	text, err := readEdited(filepath.Join(msg.dir, "text.md"))
	switch {
	case errors.Is(err, errTooBig):
		m.setError(fmt.Sprintf(T("The text is over %d bytes or %d lines; it is unchanged."), maxEdited, maxEditedLines))
		return nil
	case err != nil:
		m.setError(T("Could not read the editor's file; the text is unchanged."))
		return nil
	}
	if text == msg.before {
		if time.Since(msg.start) < time.Second {
			m.setInfo(T("The editor returned at once. An editor that opens a window must wait, for example code --wait."))
			return nil
		}
		if direct && m.form == msg.f {
			// The user left their editor without a change: nothing to save.
			m.form = nil
			return msg.f.leave(m)
		}
		return nil
	}
	f := msg.f
	if m.form != f || f.page == nil || !f.page.hasField(msg.fd) {
		// The box closed or the page changed meanwhile: keep the file.
		keep = true
		m.setError(fmt.Sprintf(T("The form closed while you edited. Your text is in %s"), Line(filepath.Join(msg.dir, "text.md"))))
		return nil
	}
	msg.fd.area.SetValue(text)
	if f.autosave() {
		f.page.edited(msg.fd)
		return m.keep(f.page, f.fid, msg.fd)
	}
	if f.editorField() == msg.fd {
		return f.save(m)
	}
	return nil
}

// removeTemp removes a directory made for the external editor.
func (m *model) removeTemp(dir string) {
	os.RemoveAll(dir)
	m.forgetTemp(dir)
}

// forgetTemp stops tracking dir, so it is not removed when the app quits.
func (m *model) forgetTemp(dir string) {
	for i, d := range m.tempDirs {
		if d == dir {
			m.tempDirs = append(m.tempDirs[:i], m.tempDirs[i+1:]...)
			break
		}
	}
}

// editExternal opens the selected long text input in the user's editor,
// for e on its row. ok is false when e means the field menu.
func (m *model) editExternal(pv *pageView) (tea.Cmd, bool) {
	fd, id := pv.externalField()
	if fd == nil {
		return nil, false
	}
	fields := pv.formFields(pv.inputForm[id])
	at := max(0, slices.Index(fields, fd))
	f := m.pageForm(pv, pv.inputForm[id], at)
	m.form = f
	return tea.Batch(f.focusCmd(), m.externalEdit(f, fd)), true
}

// externalField returns the selected input and its block id when e opens
// it in the user's editor: an editable long text input, on a page without
// a lens, while $VISUAL or $EDITOR is set.
func (pv *pageView) externalField() (*field, string) {
	r, ok := pv.selected()
	if !ok || r.block == nil || pv.lens != nil {
		return nil, ""
	}
	fd := pv.fields[r.block.ID]
	if fd == nil || fd.in.Type != "longtext" || fd.in.Readonly || pv.inputForm[r.block.ID] == "" {
		return nil, ""
	}
	if _, ok := editorCommand(os.Getenv); !ok {
		return nil, ""
	}
	return fd, r.block.ID
}

// hasField reports whether fd is still one of pv's inputs.
func (pv *pageView) hasField(fd *field) bool {
	for _, x := range pv.fields {
		if x == fd {
			return true
		}
	}
	return false
}
