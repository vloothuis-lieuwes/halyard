package tui

import (
	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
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
	path, ok := halyard.RelationPath(fd.in.Source, q)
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
			// The id goes back as sent; the label is cleaned to be shown.
			cs = append(cs, choice{Value: b.ID, Label: Line(clip(b.Name(), 256))})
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
