package tui

import (
	"slices"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	hinput "github.com/vloothuis-lieuwes/halyard/go/client/input"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

// maxRelationChoices is the most choices a relation input shows.
const maxRelationChoices = 12

type relationMsg struct {
	fd      *field
	seq     int
	choices []choice
	err     error
}

// fetchRelation fetches the choices of relation input fd for the text q.
func (m *model) fetchRelation(fd *field, q string, seq int) tea.Cmd {
	path, ok := action.RelationPath(fd.in.Source, q)
	if !ok {
		return nil
	}
	return func() tea.Msg {
		p, err := m.c.Page(m.ctx, path)
		if err != nil {
			return relationMsg{fd: fd, seq: seq, err: err}
		}
		var cs []choice
		for i := range p.Blocks {
			if len(cs) == maxRelationChoices {
				break
			}
			b := &p.Blocks[i]
			// A block without a label is not offered (spec 3, 6.5.2).
			if b.Label == "" {
				continue
			}
			// The id goes back as sent; the label is cleaned to be shown.
			cs = append(cs, choice{Value: b.ID, Label: Line(clip(b.Label, 256))})
		}
		return relationMsg{fd: fd, seq: seq, choices: cs}
	}
}

// relationDone shows fetched choices, when they are the latest for the
// input.
func (m *model) relationDone(msg relationMsg) {
	if msg.seq != msg.fd.relSeq {
		return
	}
	if msg.err != nil {
		msg.fd.err = errText(msg.err)
		return
	}
	msg.fd.err = ""
	msg.fd.rel, msg.fd.relCur = msg.choices, 0
	if len(msg.choices) == 0 {
		msg.fd.err = T("No matches.")
	}
}

type uploadedMsg struct {
	form   *form // the box the upload came from, or nil
	fields []*field
	values map[string]any
	name   string // the input that failed
	err    error
	done   func(m *model, values map[string]any) tea.Cmd
}

// uploadAll uploads files, by input name (spec 11.1), then calls done with
// values, each file input's value replaced by its upload id. f is the box
// the inputs are in, if any.
func (m *model) uploadAll(f *form, fields []*field, files map[string]string, values map[string]any, done func(*model, map[string]any) tea.Cmd) tea.Cmd {
	if m.xfer == nil {
		m.setError(T("This app cannot upload files."))
		return nil
	}
	m.setInfo(T("Uploading…"))
	return func() tea.Msg {
		out := make(map[string]any, len(values))
		for k, v := range values {
			out[k] = v
		}
		for name, path := range files {
			id, err := m.xfer.upload(m.ctx, m.c, path)
			if err != nil {
				return uploadedMsg{form: f, fields: fields, name: name, err: err, done: done}
			}
			out[name] = id
		}
		return uploadedMsg{form: f, fields: fields, values: out, done: done}
	}
}

func (m *model) uploaded(msg uploadedMsg) tea.Cmd {
	if msg.form != nil && m.form != msg.form {
		return nil
	}
	if msg.err != nil {
		m.setError(transferText(msg.err))
		for i, fd := range msg.fields {
			if fd.in.Name == msg.name {
				fd.err = transferText(msg.err)
				if msg.form != nil {
					msg.form.focus = i
				}
			}
		}
		if msg.form != nil {
			return msg.form.focusCmd()
		}
		return nil
	}
	m.setInfo("")
	if msg.form != nil {
		m.form = nil
	}
	return msg.done(m, msg.values)
}

type suggestMsg struct {
	fd      *field
	seq     int
	choices []hinput.SuggestChoice
	err     error
}

// caret returns the code point index of the cursor in the text area of fd.
func (fd *field) caret() int {
	lines := strings.Split(fd.area.Value(), "\n")
	n := 0
	for i := 0; i < fd.area.Line() && i < len(lines); i++ {
		n += utf8.RuneCountInString(lines[i]) + 1
	}
	return n + fd.area.Column()
}

// closeSuggest closes the list of suggestions of fd.
func (fd *field) closeSuggest() {
	fd.sugQ, fd.sug, fd.sugIns, fd.sugCur = nil, nil, nil, 0
	fd.sugSeq++
}

// followSuggest opens, follows or closes the list of suggestions of the
// Markdown input fd after an edit (spec 6.5.2). Only a typed character
// opens it; while it is open, a new query fetches again.
func (m *model) followSuggest(fd *field, typed bool) tea.Cmd {
	q, ok := hinput.QueryBefore(fd.in.Suggest, fd.area.Value(), fd.caret())
	if fd.sugQ == nil {
		if !ok || !typed {
			return nil
		}
	} else if !ok || q.Trigger != fd.sugQ.Trigger || q.Start != fd.sugQ.Start {
		fd.closeSuggest()
		return nil
	} else if q.Query == fd.sugQ.Query {
		return nil
	}
	fd.sugQ = &q
	fd.sugSeq++
	return m.fetchSuggest(fd, q, fd.sugSeq)
}

// fetchSuggest fetches the choices of the open query q of fd.
func (m *model) fetchSuggest(fd *field, q hinput.SuggestQuery, seq int) tea.Cmd {
	i := slices.IndexFunc(fd.in.Suggest, func(e baseline.Suggest) bool { return e.Trigger == q.Trigger })
	if i < 0 {
		return nil
	}
	path, ok := action.RelationPath(fd.in.Suggest[i].Source, q.Query)
	if !ok {
		return nil
	}
	return func() tea.Msg {
		p, err := m.c.Page(m.ctx, path)
		if err != nil {
			return suggestMsg{fd: fd, seq: seq, err: err}
		}
		cs := hinput.SuggestChoices(p)
		if len(cs) > maxRelationChoices {
			cs = cs[:maxRelationChoices]
		}
		return suggestMsg{fd: fd, seq: seq, choices: cs}
	}
}

// suggestDone shows fetched suggestions, when they are the latest for the
// input.
func (m *model) suggestDone(msg suggestMsg) {
	fd := msg.fd
	if msg.seq != fd.sugSeq || fd.sugQ == nil {
		return
	}
	fd.sug, fd.sugIns, fd.sugCur = nil, nil, 0
	if msg.err != nil {
		fd.err = T("The suggestions could not be loaded.")
		return
	}
	fd.err = ""
	for _, c := range msg.choices {
		// The label and the insert reach the terminal: both are cleaned,
		// the insert as the text area's own text is (spec 6.5.2).
		fd.sug = append(fd.sug, choice{Value: c.Value, Label: Line(clip(c.Label, 256))})
		fd.sugIns = append(fd.sugIns, Clean(c.Insert))
	}
}

// suggestKey handles a key while the list of suggestions of fd is open:
// up and down move, enter and tab pick, esc closes the list only. ok is
// false for other keys.
func (f *form) suggestKey(fd *field, k tea.KeyPressMsg) (done bool, cmd tea.Cmd, ok bool) {
	switch k.String() {
	case "up":
		fd.sugCur = max(0, fd.sugCur-1)
	case "down":
		fd.sugCur = min(max(0, len(fd.sug)-1), fd.sugCur+1)
	case "esc":
		fd.closeSuggest()
	case "enter", "tab":
		if len(fd.sug) == 0 {
			return false, nil, false
		}
		ins, q := fd.sugIns[min(fd.sugCur, len(fd.sug)-1)], *fd.sugQ
		fd.closeSuggest()
		// Replace the trigger and the query before the cursor with the insert.
		for range utf8.RuneCountInString(q.Trigger + q.Query) {
			fd.area, _ = fd.area.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
		}
		fd.area.InsertString(ins)
	default:
		return false, nil, false
	}
	return false, nil, true
}
