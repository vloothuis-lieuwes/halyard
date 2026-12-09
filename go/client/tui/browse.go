package tui

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// The file browser of a file input (spec 6.5.2): browseKey, or enter in an
// empty file input, lists a folder in a menu. Choosing a folder lists it;
// backspace goes to the parent. Choosing a file puts its path in the
// input. Nothing is read from the file or uploaded before the user
// submits the form.
const (
	browseKey = "ctrl+t"
	// browseCap is the most entries read from one folder.
	browseCap = 5000
)

// browser is the open file browser: the field it fills and the menu of
// the folder being read or shown.
type browser struct {
	form *form
	fd   *field
	menu *menu
	dir  string
	seq  int
}

type browseMsg struct {
	seq         int
	dirs, files []string
	// left is how many names were left out because they cannot be shown
	// as they are; cut is set when the folder has more than browseCap
	// entries.
	left int
	cut  bool
	err  error
}

// browseStart is the folder the browser opens on: the typed path when it
// is a folder, else its folder, else the current folder, else home.
func browseStart(typed string) string {
	if p := expand(typed); p != "" {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return filepath.Clean(p)
		}
		if d := filepath.Dir(p); d != "." {
			if st, err := os.Stat(d); err == nil && st.IsDir() {
				return filepath.Clean(d)
			}
		}
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	if home, err := os.UserHomeDir(); err == nil {
		return home
	}
	return string(filepath.Separator)
}

// browse opens the browser on dir for input fd of form f. The menu shows
// at once; its items come when the folder is read. A newer browse drops
// the result of an older one, so a hung folder never blocks the next.
func (m *model) browse(f *form, fd *field, dir string) tea.Cmd {
	seq := 1
	if m.browser != nil {
		seq = m.browser.seq + 1
	}
	mn := picker(shortDir(dir), nil)
	mn.status = T("Reading…")
	b := &browser{form: f, fd: fd, menu: mn, dir: dir, seq: seq}
	m.browser = b
	mn.cancel = func(m *model) tea.Cmd {
		if m.browser == b {
			m.browser = nil
		}
		return nil
	}
	if parent := filepath.Dir(dir); parent != dir {
		mn.back = func(m *model) tea.Cmd { return m.browse(f, fd, parent) }
	}
	return tea.Batch(
		func() tea.Msg { return openMenuMsg{mn} },
		func() tea.Msg { return readFolder(seq, dir) },
	)
}

// shortDir shows dir with the home folder as ~.
func shortDir(dir string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if dir == home {
			return "~"
		}
		if rest, ok := strings.CutPrefix(dir, home+string(filepath.Separator)); ok {
			return filepath.Join("~", rest)
		}
	}
	return dir
}

// readFolder lists the folders and regular files of dir, links followed,
// without hidden names. It reads at most browseCap entries and leaves out
// names the screen cannot show as they are.
func readFolder(seq int, dir string) browseMsg {
	out := browseMsg{seq: seq}
	f, err := os.Open(dir)
	if err != nil {
		out.err = err
		return out
	}
	defer f.Close()
	ents, err := f.ReadDir(browseCap + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		out.err = err
		return out
	}
	if len(ents) > browseCap {
		ents, out.cut = ents[:browseCap], true
	}
	for _, e := range ents {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if !showable(name) {
			out.left++
			continue
		}
		typ := e.Type()
		if typ&fs.ModeSymlink != 0 {
			st, err := os.Stat(filepath.Join(dir, name))
			if err != nil {
				continue // a dangling link
			}
			typ = st.Mode().Type()
		}
		switch {
		case typ.IsDir():
			out.dirs = append(out.dirs, name)
		case typ.IsRegular():
			out.files = append(out.files, name)
		}
	}
	slices.Sort(out.dirs)
	slices.Sort(out.files)
	return out
}

// showable reports whether name draws as it is: no control, line
// separator or bidi characters and valid UTF-8. The text input draws its
// value verbatim, so a name that is not cannot be put in it.
func showable(name string) bool {
	return isClean(name) && !strings.Contains(name, "\n")
}

// browsed fills the browser's menu with the folder read, when it is the
// latest read.
func (m *model) browsed(msg browseMsg) {
	b := m.browser
	if b == nil || msg.seq != b.seq {
		return
	}
	mn := b.menu
	var items []menuItem
	if parent := filepath.Dir(b.dir); parent != b.dir {
		items = append(items, menuItem{label: "..", run: func(m *model) tea.Cmd { return m.browse(b.form, b.fd, parent) }})
	}
	for _, d := range msg.dirs {
		path := filepath.Join(b.dir, d)
		items = append(items, menuItem{label: d + "/", run: func(m *model) tea.Cmd { return m.browse(b.form, b.fd, path) }})
	}
	for _, name := range msg.files {
		path := filepath.Join(b.dir, name)
		items = append(items, menuItem{label: name, run: func(m *model) tea.Cmd { return m.chooseFile(b, path) }})
	}
	mn.items = items
	switch {
	case msg.err != nil:
		mn.status = transferText(msg.err)
	case msg.cut:
		mn.status = fmt.Sprintf(T("Shows %d entries of more; type the path for others."), browseCap)
	case msg.left > 0:
		mn.status = fmt.Sprintf(T("%d names cannot be shown; type the path for those."), msg.left)
	case len(msg.dirs)+len(msg.files) == 0:
		mn.status = T("No files here.")
	default:
		mn.status = ""
	}
	mn.settle()
}

// chooseFile puts path in the browser's input, when its form is still open.
func (m *model) chooseFile(b *browser, path string) tea.Cmd {
	if m.browser == b {
		m.browser = nil
	}
	if m.form != b.form || !slices.Contains(b.form.fields, b.fd) {
		return nil
	}
	b.fd.text.SetValue(path)
	b.fd.text.CursorEnd()
	b.fd.err = ""
	b.form.focus = slices.Index(b.form.fields, b.fd)
	return b.form.focusCmd()
}
