package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// maxRelationChoices is the most choices a relation input shows.
const maxRelationChoices = 12

type relationMsg struct {
	fd      *field
	seq     int
	choices []halyard.Choice
	err     error
}

// relationPath builds the path that lists the choices of a relation input
// for the text q: the source with q as query `q`, as for a query form with
// one text input (spec 6.5.2). Empty text adds no query.
func relationPath(source, q string) (string, bool) {
	if q == "" {
		return source, true
	}
	sep := "?"
	if strings.Contains(source, "?") {
		sep = "&"
	}
	p := source + sep + "q=" + halyard.Escape(q)
	return p, len(p) <= halyard.MaxPath
}

// fetchRelation fetches the choices of relation input fd for the text q.
func (m *model) fetchRelation(fd *field, q string, seq int) tea.Cmd {
	path, ok := relationPath(fd.in.Source, q)
	if !ok {
		return nil
	}
	return func() tea.Msg {
		p, err := m.c.Page(m.ctx, path)
		if err != nil {
			return relationMsg{fd: fd, seq: seq, err: err}
		}
		var cs []halyard.Choice
		for i := range p.Blocks {
			if len(cs) == maxRelationChoices {
				break
			}
			b := &p.Blocks[i]
			// The id goes back as sent; the label is cleaned to be shown.
			cs = append(cs, halyard.Choice{Value: b.ID, Label: Line(clip(b.Name(), 256))})
		}
		return relationMsg{fd: fd, seq: seq, choices: cs}
	}
}

// relationDone shows fetched choices, when they are the latest for an
// input of the open form.
func (m *model) relationDone(msg relationMsg) {
	if m.form == nil || !slices.Contains(m.form.fields, msg.fd) || msg.seq != msg.fd.relSeq {
		return
	}
	if msg.err != nil {
		msg.fd.err = errText(msg.err)
		return
	}
	msg.fd.err = ""
	msg.fd.rel, msg.fd.relCur = msg.choices, 0
	if len(msg.choices) == 0 {
		msg.fd.err = "No matches."
	}
}

type uploadedMsg struct {
	form   *form
	values map[string]any
	name   string // the input that failed
	err    error
}

// uploadAll uploads the files of form f (spec 11.1), then submits it with
// each file input's value replaced by its upload id.
func (m *model) uploadAll(f *form, files map[string]string, values map[string]any) tea.Cmd {
	if m.xfer == nil {
		m.setError("This app cannot upload files.")
		return nil
	}
	m.setInfo("Uploading…")
	return func() tea.Msg {
		out := make(map[string]any, len(values))
		for k, v := range values {
			out[k] = v
		}
		for name, path := range files {
			id, err := m.xfer.upload(m.ctx, path)
			if err != nil {
				return uploadedMsg{form: f, name: name, err: err}
			}
			out[name] = id
		}
		return uploadedMsg{form: f, values: out}
	}
}

func (m *model) uploaded(msg uploadedMsg) tea.Cmd {
	if m.form != msg.form {
		return nil
	}
	if msg.err != nil {
		m.setError(transferText(msg.err))
		for i, fd := range msg.form.fields {
			if fd.in.Name == msg.name {
				fd.err = transferText(msg.err)
				msg.form.focus = i
			}
		}
		return msg.form.focusCmd()
	}
	m.setInfo("")
	m.form = nil
	return msg.form.submit(m, msg.values)
}
